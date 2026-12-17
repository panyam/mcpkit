package eventsclient

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/panyam/mcpkit/client"
	"github.com/panyam/mcpkit/experimental/ext/events"
)

// SubscribeOptions configures a Subscription at startup.
type SubscribeOptions struct {
	// EventName is the source name on the server (e.g., "discord.message").
	EventName string

	// CallbackURL is the publicly-reachable URL the server will POST to.
	CallbackURL string

	// Secret is the client-supplied HMAC signing secret. Per spec, must
	// be whsec_ + base64 of 24-64 random bytes. If empty, the SDK
	// auto-generates a spec-conformant value via events.GenerateSecret().
	// Subscription.Secret() returns the value the SDK ended up using
	// (supplied or generated) — the receiver verifies signatures
	// against this same value.
	Secret string

	// Cursor controls the resume point. nil = "from now" (server returns
	// its current head). Non-nil = explicit resume cursor.
	Cursor *string

	// RefreshFactor schedules the auto-refresh at RefreshFactor * TTL.
	// Defaults to 0.5. Lower values refresh more aggressively (more spec-
	// compliant but more network traffic); higher values conserve calls
	// but risk crossing the TTL boundary.
	RefreshFactor float64

	// OnRefresh fires after each successful subscribe call (the initial
	// one and every refresh, including post-recovery resubscribes).
	OnRefresh func()

	// OnRecover fires when a refresh failed (the registry had already
	// expired the subscription) and a fresh subscribe succeeded.
	OnRecover func()

	// Arguments is the per-subscription parameter bag the server's EventDef
	// hooks (Match / Transform / OnSubscribe / OnUnsubscribe) consume.
	// Nil or empty means "default match all, no transform, no per-sub
	// provisioning." See experimental/ext/events/hooks.go for the
	// HookContext shape.
	//
	// Renamed from Params to track spec PR1 commit 082166f0 (inner
	// subscription field → tools/call shape).
	Arguments map[string]any

	// MaxAge is the per-subscription replay floor sent on every subscribe
	// per SEP-3415 §"Cursor Lifecycle" (bounding replay with maxAgeMs).
	// Zero means no floor (server defaults to no floor). Sent as the
	// `maxAgeMs` integer; resolution is milliseconds, and sub-millisecond
	// precision is dropped on the wire.
	MaxAge time.Duration

	// TTLMs is the client's suggested subscription lifetime in
	// milliseconds (spec PR1 commit 99f3589c SEP-3415 §"Subscription TTL").
	// - nil: omit from the wire — server picks its default
	// - non-nil: emit on the wire as a JSON number — server SHOULD
	//   grant ≤ this value (with one exception: clamp UP to server min)
	//
	// To request a no-expiry subscription, leave TTLMs nil and set
	// NoExpiry=true instead. The SDK emits `ttlMs: null` and reads
	// `refreshBefore: null` from the response.
	TTLMs *int64

	// NoExpiry, when true, asks the server for a subscription that
	// never expires (spec PR1 commit 99f3589c). The SDK emits
	// `ttlMs: null` on the wire. If the server grants it
	// (refreshBefore: null), the auto-refresh loop drops to an
	// occasional health-check cadence rather than the
	// refresh-before-expiry rhythm. If the server is unwilling to
	// grant no-expiry (operator did not set WithAllowInfiniteWebhookTTL),
	// the response carries a finite refreshBefore and the SDK
	// transparently falls back to normal refresh behavior — no client
	// re-work needed.
	//
	// Takes precedence over TTLMs: if both are set, TTLMs is ignored.
	NoExpiry bool
}

// Subscription manages an events/subscribe lifecycle with automatic TTL
// refresh. Construct via Subscribe; stop via Stop or by cancelling the
// parent context.
type Subscription struct {
	mu     sync.RWMutex
	sess   *client.Client
	opts   SubscribeOptions
	id     string
	secret string
	cursor *string
	// refreshBefore is nil when the server granted a no-expiry
	// subscription (spec PR1 commit 99f3589c — response carries
	// `refreshBefore: null`). The refresh loop drops to an occasional
	// health-check cadence in that case rather than the
	// refresh-before-expiry rhythm.
	refreshBefore *time.Time
	stop          chan struct{}
	stopped       chan struct{}
}

// Subscribe sends events/subscribe and starts the background refresh loop.
// Returns once the initial subscribe has succeeded, so callers can read
// Secret / ID / RefreshBefore synchronously after.
func Subscribe(parent context.Context, sess *client.Client, opts SubscribeOptions) (*Subscription, error) {
	if opts.RefreshFactor <= 0 {
		opts.RefreshFactor = 0.5
	}
	if opts.RefreshFactor >= 1 {
		return nil, fmt.Errorf("eventsclient: RefreshFactor must be < 1 (got %g) — refreshing at TTL or later races the boundary", opts.RefreshFactor)
	}
	// Spec mandates client-supplied delivery.secret (whsec_ + base64 of
	// 24-64 random bytes). Auto-generate on the application's behalf
	// when the caller didn't supply one — Standard Webhooks profile
	// recommends generating from a CSPRNG by default.
	if opts.Secret == "" {
		opts.Secret = events.GenerateSecret()
	}

	s := &Subscription{
		sess:    sess,
		opts:    opts,
		stop:    make(chan struct{}),
		stopped: make(chan struct{}),
	}

	if err := s.subscribe(); err != nil {
		return nil, fmt.Errorf("eventsclient: initial subscribe failed: %w", err)
	}
	if opts.OnRefresh != nil {
		opts.OnRefresh()
	}

	safeGo("eventsclient.refresh", func() { s.refreshLoop(parent) })
	return s, nil
}

// ID returns the subscription id the SDK supplied (echoed by the
// server). The spec replaces id-keyed subscription identity with the
// (principal, name, params, url) tuple per SEP-3415 §"Subscription identity"
// → "Key composition" L363; this id is the server-derived routing
// handle, not the canonical key.
func (s *Subscription) ID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.id
}

// Secret returns the secret the SDK is using to sign deliveries —
// either the value the caller passed in SubscribeOptions.Secret, or
// the auto-generated whsec_ value the SDK produced when Secret was
// empty. The receiver verifies signatures with this same value.
func (s *Subscription) Secret() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.secret
}

// Cursor returns the resume cursor the server stamped onto the most recent
// subscribe response. Nil for cursorless sources.
func (s *Subscription) Cursor() *string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.cursor == nil {
		return nil
	}
	c := *s.cursor
	return &c
}

// RefreshBefore returns the timestamp by which the next refresh must
// land. Refreshes are scheduled at RefreshFactor * (RefreshBefore - now).
// Returns nil when the server granted a no-expiry subscription (spec PR1
// commit 99f3589c) — there is no per-refresh deadline; the SDK refreshes
// at the configured no-expiry cadence for cursor advancement +
// deliveryStatus observation.
func (s *Subscription) RefreshBefore() *time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.refreshBefore == nil {
		return nil
	}
	t := *s.refreshBefore
	return &t
}

// Stop ends the refresh loop. Does not unsubscribe, so the server keeps
// delivering until the soft-state TTL evicts the entry; StopAndUnsubscribe
// removes it at once.
func (s *Subscription) Stop() {
	select {
	case <-s.stop:
		// already closed
	default:
		close(s.stop)
	}
	<-s.stopped
}

// StopAndUnsubscribe ends the refresh loop and then sends events/unsubscribe
// for this subscription, so the server stops delivering now rather than when
// the TTL runs out. The loop stops first so a refresh cannot recreate the
// subscription after it is removed.
//
// The subscription is stopped whatever happens upstream. A failed unsubscribe
// (the server unreachable, or NotFound because the TTL already evicted it) is
// returned, and the server's TTL is then what removes the entry. Safe to call
// after Stop, and more than once; a repeat returns the server's NotFound.
func (s *Subscription) StopAndUnsubscribe(ctx context.Context) error {
	s.Stop()
	return Unsubscribe(ctx, s.sess, s.opts.EventName, s.opts.CallbackURL, s.opts.Arguments)
}

// Unsubscribe sends events/unsubscribe for the webhook subscription keyed by
// name, callback URL and arguments, without a Subscription in hand. A process
// that persisted its subscriptions uses it on restart: refreshing a
// subscription the server still holds is a no-op that replays nothing, so
// dropping it first makes the next Subscribe with the saved cursor a fresh
// one, which replays from that cursor (#1671). A NotFound error means the
// server had already dropped it.
func Unsubscribe(ctx context.Context, sess *client.Client, name, callbackURL string, arguments map[string]any) error {
	params := map[string]any{
		"name":     name,
		"delivery": map[string]any{"url": callbackURL},
	}
	if len(arguments) > 0 {
		params["arguments"] = arguments
	}
	_, err := callNamed(ctx, sess, nil, "events/unsubscribe", params)
	return err
}

// subscribe performs one events/subscribe round-trip and updates state.
// Caller is responsible for firing OnRefresh / OnRecover; this method
// only handles the network call and state update.
//
// Per SEP-3415 §"Subscription identity" (derived id), the server
// derives the subscription id from (principal, name, params, url) — the
// SDK does not send an id; it reads the derived id back from the
// response (Subscription.ID()).
func (s *Subscription) subscribe() error {
	params := map[string]any{
		"name": s.opts.EventName,
		"delivery": map[string]any{
			"mode":   "webhook",
			"url":    s.opts.CallbackURL,
			"secret": s.opts.Secret,
		},
	}
	if s.opts.Cursor != nil {
		params["cursor"] = *s.opts.Cursor
	} else {
		// Explicit JSON null so the server resolves to "from now".
		params["cursor"] = nil
	}
	if s.opts.MaxAge > 0 {
		params["maxAgeMs"] = s.opts.MaxAge.Milliseconds()
	}
	if len(s.opts.Arguments) > 0 {
		params["arguments"] = s.opts.Arguments
	}
	// ttlMs wire emission (spec PR1 commit 99f3589c). NoExpiry wins
	// over a numeric TTLMs because the spec's null path is more
	// specific than any finite suggestion.
	switch {
	case s.opts.NoExpiry:
		params["ttlMs"] = nil // explicit JSON null
	case s.opts.TTLMs != nil:
		params["ttlMs"] = *s.opts.TTLMs
	}

	resp, err := callNamed(context.Background(), s.sess, nil, "events/subscribe", params)
	if err != nil {
		return err
	}

	// Per spec the response no longer carries `secret` — the SDK
	// already knows the value it supplied (s.opts.Secret). RefreshBefore
	// is *string because JSON `null` is the server's "no expiry" signal.
	var result struct {
		ID            string  `json:"id"`
		Cursor        *string `json:"cursor"`
		RefreshBefore *string `json:"refreshBefore"`
	}
	if err := unmarshalResult(resp.Raw, &result); err != nil {
		return fmt.Errorf("decode subscribe response: %w", err)
	}

	var rb *time.Time
	if result.RefreshBefore != nil {
		parsed, err := time.Parse(time.RFC3339, *result.RefreshBefore)
		if err != nil {
			return fmt.Errorf("parse refreshBefore %q: %w", *result.RefreshBefore, err)
		}
		rb = &parsed
	}

	s.mu.Lock()
	s.id = result.ID
	s.secret = s.opts.Secret
	s.cursor = result.Cursor
	s.refreshBefore = rb
	s.mu.Unlock()
	return nil
}

// refreshLoop runs in the background until Stop or context cancel. On a
// failed refresh (subscription expired in the registry) it immediately
// resubscribes and fires OnRecover.
func (s *Subscription) refreshLoop(parent context.Context) {
	defer close(s.stopped)
	for {
		wait := s.nextRefreshDelay()
		timer := time.NewTimer(wait)
		select {
		case <-parent.Done():
			timer.Stop()
			return
		case <-s.stop:
			timer.Stop()
			return
		case <-timer.C:
		}

		if err := s.subscribe(); err != nil {
			// Treat any error as "subscription likely expired" and try a
			// fresh subscribe. Per upstream WG line 623 (comment
			// r3140476053), the boundary race is expected and the
			// recovery action is the same call.
			if errors.Is(err, context.Canceled) {
				return
			}
			if recoverErr := s.subscribe(); recoverErr != nil {
				// Bubble up via the next iteration's wait. No log here —
				// we don't want the SDK to spam stderr in user processes.
				continue
			}
			if s.opts.OnRefresh != nil {
				s.opts.OnRefresh()
			}
			if s.opts.OnRecover != nil {
				s.opts.OnRecover()
			}
			continue
		}
		if s.opts.OnRefresh != nil {
			s.opts.OnRefresh()
		}
	}
}

// noExpiryRefreshCadence is the SDK's default re-subscribe interval
// when the server granted a no-expiry subscription. The spec (PR1
// commit 99f3589c) says: "Even with no expiry, clients SHOULD still
// re-call events/subscribe occasionally" for cursor advancement,
// deliveryStatus observation, and reactivation. One hour matches the
// finite default TTL ceiling, so a noop-refresh of a no-expiry sub
// does not stand out from a finite-TTL refresh in operator metrics.
const noExpiryRefreshCadence = 1 * time.Hour

// nextRefreshDelay returns how long to wait before the next refresh.
// For finite grants: bounded by [1s, RefreshFactor * (RefreshBefore - now)].
// For no-expiry grants (refreshBefore nil): fixed at noExpiryRefreshCadence.
func (s *Subscription) nextRefreshDelay() time.Duration {
	s.mu.RLock()
	rb := s.refreshBefore
	s.mu.RUnlock()
	if rb == nil {
		return noExpiryRefreshCadence
	}
	remaining := time.Until(*rb)
	if remaining <= 0 {
		return 1 * time.Second
	}
	wait := time.Duration(float64(remaining) * s.opts.RefreshFactor)
	if wait < 1*time.Second {
		wait = 1 * time.Second
	}
	return wait
}
