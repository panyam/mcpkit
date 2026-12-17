// Package events is EXPERIMENTAL and subject to breaking changes.
//
// It implements the MCP Events protocol extension (design sketch by Peter
// Alexander, triggers-events-wg) as a reusable library on top of mcpkit.
// Servers register typed event sources; the library handles protocol methods
// (events/list, events/poll, events/subscribe, events/unsubscribe), webhook
// delivery with HMAC signing, and push via Server.Broadcast.
//
// Stability: experimental. The wire format and Go API will change as the
// triggers-events-wg iterates on the spec.
//
// See: https://github.com/modelcontextprotocol/experimental-ext-triggers-events
package events

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/server"
)

// Event is the wire-format event envelope delivered via all three modes.
// The Data field is typed per-source via generics at construction time
// (see MakeEvent), but serialized as json.RawMessage on the wire.
//
// Cursor is a pointer so cursorless sources can emit `cursor: null` per
// upstream WG PR#1 line 392. Use HasCursor / CursorStr to access it without
// dealing with the pointer directly.
type Event struct {
	EventID   string          `json:"eventId"`
	Name      string          `json:"name"`
	Timestamp string          `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
	Cursor    *string         `json:"cursor"`
	// Meta is opaque per-occurrence metadata (spec follow-on commit
	// d4faef9 2026-05-01). Mirrors the `_meta` field on Tool / Resource
	// / Prompt in base MCP. Library threads it through; semantics are
	// app-defined (trace ids, source-system tags, etc.).
	Meta map[string]any `json:"_meta,omitempty"`
}

// HasCursor reports whether the event carries a cursor (cursored source) or
// is cursor-less (best-effort source). Wire shape is `cursor: <string>` vs
// `cursor: null`.
func (e Event) HasCursor() bool { return e.Cursor != nil }

// CursorStr returns the cursor string for cursored events, or "" when the
// event is cursorless. Convenience wrapper to avoid `*event.Cursor` at call
// sites that don't care about the cursored / cursorless distinction.
func (e Event) CursorStr() string {
	if e.Cursor == nil {
		return ""
	}
	return *e.Cursor
}

// EventDef describes an event type advertised via events/list.
//
// Cursorless declares a source that does not support cursor-based replay.
// The library still serves events/poll for it (always returning empty +
// `cursor: null`), and push/webhook delivery still works — events arrive
// with `cursor: null`. Use this for ephemeral-state sources (typing
// indicators, presence, current-readings) where replay carries no value.
type EventDef struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Delivery    []string `json:"delivery"`
	// InputSchema is a JSON Schema describing valid subscription
	// arguments, mirroring the inputSchema/arguments pairing on tools
	// (SEP-3415 §"Listing Available Events". Optional: a source that
	// takes no arguments leaves it nil and the key is omitted from
	// events/list.
	//
	// When set, the library compiles it once at Register time and
	// validates the `arguments` of every events/poll, events/subscribe
	// and events/stream request against it, rejecting mismatches with
	// -32602 InvalidParams (spec L115). Authors therefore do not need
	// to re-validate inside Match / Transform / OnSubscribe.
	InputSchema   any  `json:"inputSchema,omitempty"`
	PayloadSchema any  `json:"payloadSchema,omitempty"`
	Cursorless    bool `json:"cursorless,omitempty"`
	// Meta is opaque per-event-type metadata (spec follow-on commit
	// d4faef9 2026-05-01). Same `_meta` convention as Event /
	// Tool / Resource / Prompt. Sources set it once at construction
	// and the library surfaces it on events/list.
	Meta map[string]any `json:"_meta,omitempty"`

	// Per-subscription author hooks per SEP-3415 §"Server SDK guidance"
	// L623-705. All four are zero-value-friendly — nil means baseline
	// behavior (deliver to all, passthrough, no lifecycle work).
	// Tagged json:"-" because EventDef is JSON-serialized for
	// events/list and function fields neither serialize nor belong
	// on the wire. See hooks.go for the function types.
	Match         MatchFunc       `json:"-"`
	Transform     TransformFunc   `json:"-"`
	OnSubscribe   SubscribeFunc   `json:"-"`
	OnUnsubscribe UnsubscribeFunc `json:"-"`
}

// PollResult holds the result of a cursor-based poll from an event source.
//
// Cursor is the string a client should pass on its next poll. For cursored
// sources this is typically the cursor of the last delivered event (or
// Latest() when nothing was delivered). For cursorless sources Cursor is
// always "" and the wire layer translates it to `cursor: null`.
type PollResult struct {
	Events []Event
	Cursor string

	// Truncated is true when the server started delivery from a position later
	// than the cursor the client supplied — i.e., events were skipped. Causes
	// are not distinguished on the wire: the supplied cursor may have fallen
	// outside the upstream's retention window, the maxAge floor may have
	// advanced past it, or the server may have applied its own replay ceiling.
	// In all cases the server resets to a position it can serve from and
	// continues delivering.
	//
	// Clients SHOULD treat truncated as a possible gap (e.g., re-fetch
	// authoritative state via tools if it matters) and persist the fresh
	// cursor returned alongside it. The subscription stays valid.
	Truncated bool
}

// EventSource is the interface that event producers implement. The library
// calls these methods to serve events/list and events/poll requests.
//
// Cursors are opaque strings per the spec — the source defines their format.
// Latest() supports the `cursor: null` subscribe / poll semantic ("from now"):
// the library asks the source for its current head and returns it as the
// resume cursor. Cursorless sources should return "".
type EventSource interface {
	// Def returns the event definition for events/list.
	Def() EventDef

	// Poll returns events since the given cursor, up to limit.
	// An empty cursor means "start from now" (return empty + fresh cursor).
	Poll(cursor string, limit int) PollResult

	// Latest returns the cursor of the most recent event the source knows
	// about. Used to resolve `cursor: null` subscribe requests to a concrete
	// resume point. Cursorless sources should return "".
	Latest() string
}

// TypedSource creates an EventSource with auto-derived payloadSchema from the
// Data type parameter, matching the TypedTool ergonomic pattern. Pass `latest`
// returning the head cursor of your store; return "" if your source does not
// support cursor-based replay.
//
// Example:
//
//	source := events.TypedSource[TelegramEventData](events.EventDef{
//	    Name:        "telegram.message",
//	    Description: "Fires when a message is received",
//	    Delivery:    []string{"push", "poll", "webhook"},
//	},
//	    func(cursor string, limit int) events.PollResult { /* read store */ },
//	    func() string { return store.HeadCursor() },
//	)
func TypedSource[Data any](def EventDef, poll func(cursor string, limit int) PollResult, latest func() string) EventSource {
	if def.PayloadSchema == nil {
		def.PayloadSchema = core.GenerateSchema[Data]()
	}
	if latest == nil {
		latest = func() string { return "" }
	}
	return &typedSource{def: def, poll: poll, latest: latest}
}

type typedSource struct {
	def    EventDef
	poll   func(cursor string, limit int) PollResult
	latest func() string
}

func (s *typedSource) Def() EventDef                            { return s.def }
func (s *typedSource) Poll(cursor string, limit int) PollResult { return s.poll(cursor, limit) }
func (s *typedSource) Latest() string                           { return s.latest() }

// MakeEvent creates an Event envelope with typed data. The data is serialized
// to JSON for the wire format. An empty cursor maps to nil (wire `cursor: null`)
// — convenient for cursorless sources without forcing every caller to deal
// with `*string`.
func MakeEvent[Data any](name string, eventID string, cursor string, ts time.Time, data Data) Event {
	raw, _ := json.Marshal(data)
	e := Event{
		EventID:   eventID,
		Name:      name,
		Timestamp: ts.Format(time.RFC3339),
		Data:      raw,
	}
	if cursor != "" {
		e.Cursor = &cursor
	}
	return e
}

// Config holds the options for registering event sources on an MCP server.
type Config struct {
	Sources  []EventSource
	Webhooks *WebhookRegistry // nil disables webhook delivery
	Server   *server.Server

	// UnsafeAnonymousPrincipal stands in for claims.Subject when the
	// request has no authenticated principal — i.e. the server has no
	// auth middleware wired and ctx.AuthClaims() returns nil.
	//
	// This is a deliberate spec deviation. Per SEP-3415 §"Subscription identity" (authentication required), servers MUST reject
	// unauthenticated webhook subscribes with -32024 Forbidden. The
	// escape hatch exists so demos and unauthenticated mcpkit servers
	// can exercise webhook delivery end-to-end without standing up an
	// OAuth provider; it is named with the "Unsafe" prefix and produces
	// a startup warning log so deployments using it know they're
	// off-spec.
	//
	// Empty (default) keeps the spec-strict behavior. Production
	// deployments wire auth via server.WithAuth(...) and leave this
	// empty; ctx.AuthClaims().Subject becomes the principal in the
	// canonical tuple per SEP-3415 §"Subscription identity".
	UnsafeAnonymousPrincipal string

	// ChatGPTCompat also declares the capability as top-level
	// capabilities.events, alongside the SEP-3415 declaration under
	// capabilities.extensions["io.modelcontextprotocol/events"]. Off by
	// default.
	//
	// ChatGPT reads the top-level key, which is where the design sketch put
	// it before SEP-3415 moved it into Extension Negotiation, so without this
	// a ChatGPT client finds no events capability on the server at all. That
	// is the only ChatGPT divergence anyone has observed (sketch issue 8,
	// 2026-10-03), so it is the only one this covers: error codes and
	// unsubscribe behavior stay SEP-3415 for every client.
	//
	// Temporary. It goes once ChatGPT reads the extensions map (#1511).
	ChatGPTCompat bool

	// StreamHeartbeatInterval is the heartbeat interval events/stream grants
	// a client that suggests none (SEP-3415 § Push-Based Delivery →
	// Lifecycle → Heartbeat interval). Zero or negative defaults to the
	// recommended 30s. The grant goes out as heartbeatMs on every
	// notifications/events/active, and a heartbeat follows whenever the grant
	// passes with no other frame. Override to a smaller value in tests that
	// need to observe heartbeats quickly.
	StreamHeartbeatInterval time.Duration

	// StreamHeartbeatMin and StreamHeartbeatMax bound a client's suggested
	// heartbeatMs: a suggestion outside them is clamped, and the clamped
	// value is the grant. Zero means 1s and 60s. Keep the maximum below the
	// idle timeout of any load balancer in front of the server, which
	// commonly closes idle connections after 60 to 100 seconds. A default
	// outside the bounds widens them to include it.
	StreamHeartbeatMin time.Duration
	StreamHeartbeatMax time.Duration

	// PollLeases tracks poll-mode subscriptions as ephemeral leases
	// so on_subscribe / on_unsubscribe can fire consistently across
	// delivery modes per SEP-3415 §"Server SDK guidance" (unsubscribe
	// timing by mode).
	//
	// nil leaves Register to construct a default table (5 minute
	// TTL, no hooks) — equivalent to "infrastructure present, no
	// authors plugged in yet". Authors that want lifecycle hooks
	// or a different TTL construct one explicitly via
	// NewPollLeaseTable + WithPollLease* options and pass it here.
	PollLeases *PollLeaseTable

	// SubscriptionIndex maps server-derived sub ids to per-
	// subscription deliver closures so EmitToSubscription (spec
	// SEP-3415 §"Server SDK guidance" can route by id without scanning
	// every source / target. Populated by the lifecycle wiring
	// inside Register (registerStream Add/Remove on stream
	// open/close, webhook subscribe Add + onRemove Remove). Poll
	// subscriptions are not indexed (no sub id; lease tuple is the
	// routing identity).
	//
	// Authors that want to call EmitToSubscription should construct
	// one via NewSubscriptionIndex (or NewInMemorySubscriptionIndex
	// for the typed-as-interface form) and pass it here so they hold
	// a reference to the same instance the SDK populates. nil leaves
	// Register to construct an internal default — fine for servers
	// that only do broadcast emit.
	//
	// Field type is the SubscriptionIndexStore interface so multi-
	// replica implementations plug in directly. *SubscriptionIndex
	// (the default in-memory struct) satisfies the interface — no
	// caller-side change for single-process deployments.
	SubscriptionIndex SubscriptionIndexStore

	// Quota enforces per-principal-per-event-type subscription caps
	// per SEP-3415 §"Server SDK guidance" (subscription lifecycle
	// hooks) ("Servers SHOULD enforce TooManySubscriptions
	// before invoking on_subscribe"). If the principal is at cap,
	// the request is rejected with -32025 ResourceExhausted (data.
	// limit="subscriptions") and on_subscribe never runs (no upstream
	// resource provisioning for a rejected sub).
	//
	// Authors configure caps via NewQuota(WithMaxSubscriptionsPerPrincipal(name, n)...)
	// and pass the result here. nil leaves Register to construct an
	// internal no-caps Quota — every Reserve succeeds, no
	// enforcement.
	Quota *Quota

	// Emitter is the output seam: where yielded events are delivered.
	// The default (nil) constructs NewLocalEmitter(Server, Webhooks),
	// which broadcasts to local SSE listeners and POSTs to local
	// webhook targets — matching today's single-replica behavior
	// bit-for-bit.
	//
	// Multi-replica deployments wrap the default in a composite that
	// also fans to peer replicas (e.g., by POSTing to peers' HTTPSource
	// inject endpoints from PR 653, or by publishing to a Redis
	// pubsub channel — issue 634):
	//
	//	cfg.Emitter = events.NewCompositeEmitter(
	//	    events.NewLocalEmitter(srv, webhooks),
	//	    myPeerFanoutEmitter,  // your own Emitter impl
	//	)
	//
	// See emitter.go for the interface contract; the receive-side
	// design intentionally reuses HTTPSource (no new "Subscribe"
	// surface — the Source interface is sufficient).
	Emitter Emitter

	// TracerProvider opts the events surface into SEP-414 P6 fanout
	// instrumentation (issue 724). When set, Register installs it on
	// every Source that implements the TracerProviderInstaller
	// interface (notably YieldingSource), so each yield emits one
	// `events.fanout` span carrying the per-yield fanout shape
	// (subscriber count, dropped-by-match count, delivered count,
	// transforms-applied count) — one span per event, regardless of
	// subscriber count.
	//
	// The fanout span is parented by the yield ctx so it stitches into
	// the originating request trace (when yield runs inside a request
	// handler) or starts a fresh trace (when yield runs from a
	// background feeder with no inbound trace context). Sources that
	// don't implement TracerProviderInstaller are silently skipped —
	// TypedSource authors that want fanout spans should call
	// SetTracerProvider on their source directly.
	//
	// Nil or core.NoopTracerProvider{} (the default) skips the install
	// entirely — zero overhead, no spans emitted. ext/auth-style
	// composition pattern: events depends on `core.TracerProvider`
	// only, no compile-time dep on ext/otel.
	TracerProvider core.TracerProvider
}

// TracerProviderInstaller is implemented by EventSources that accept a
// post-construction TracerProvider injection from events.Register. The
// in-tree YieldingSource implements it; TypedSource authors that want
// fanout span emission can implement it identically. Sources that
// don't implement it are silently skipped during install — no error,
// no warning, the surface degrades to "no fanout spans for this
// source."
type TracerProviderInstaller interface {
	SetTracerProvider(tp core.TracerProvider)
}

// Register hooks up events/list, events/poll, events/subscribe, and
// events/unsubscribe as custom JSON-RPC methods on the server, and
// returns a *Registry that can be used to AddSource / RemoveSource at
// runtime.
//
// For sources that implement emitterAware (notably YieldingSource), Register
// installs a fanout hook so each yielded event is automatically broadcast
// via push and POSTed to webhook subscribers — the source author writes
// no fanout code. Sources that don't implement emitterAware (TypedSource)
// remain responsible for calling Emit / EmitToWebhooks themselves.
//
// Backward compatibility: the returned *Registry is purely additive.
// Callers that ignore the return value see no behavior change.
func Register(cfg Config) *Registry {
	srv := cfg.Server
	webhooks := cfg.Webhooks

	emitter := cfg.Emitter
	if emitter == nil {
		emitter = NewLocalEmitter(srv, webhooks)
	}

	reg := newRegistry(srv, webhooks, emitter, cfg.TracerProvider)
	for _, s := range cfg.Sources {
		// Register's initial set goes through AddSource so the per-
		// source wiring (emit hook + TracerProvider) is identical to
		// runtime adds. A duplicate name from cfg.Sources is an
		// author bug — log + drop the duplicate rather than silently
		// overwrite (which the pre-Registry code did).
		if err := reg.AddSource(s); err != nil {
			log.Printf("[events] Register: dropping source %q: %v", s.Def().Name, err)
		}
	}

	// Declare the extension so a client that reads capabilities before calling
	// can find the surface at all. Through the SEP-2133 extensions map, like
	// every other extension here; see EventsExtension for why this moved.
	//
	// listChanged is true unconditionally because AddSource and RemoveSource
	// broadcast notifications/events/list_changed whether or not any source is
	// registered yet, so a server that starts empty and grows still tells its
	// clients.
	srv.RegisterExtension(EventsExtension{ListChanged: true, DeclareTopLevel: cfg.ChatGPTCompat})

	// SEP-3415 § Custom headers from subscription arguments: on the four
	// named methods, an inputSchema property annotated with x-mcp-header must
	// be mirrored by its Mcp-Param-{Name} header. The server's transport
	// checks that before dispatch, against the descriptor events/list
	// advertises (schema overrides included).
	paramSchema := func(name string) (any, bool) {
		def, ok := reg.Def(name)
		return def.InputSchema, ok
	}
	for _, method := range []string{"events/poll", "events/stream", "events/subscribe", "events/unsubscribe"} {
		srv.SetParamSchemaResolver(method, paramSchema)
	}
	if cfg.Webhooks != nil {
		cfg.Webhooks.publishOnCard(srv)
	}
	// SEP-3415 delivers notifications/events/list_changed only on a
	// subscriptions/listen stream whose filter asked for eventsListChanged,
	// and the acknowledgement echoes the key when the server declared
	// listChanged: true, which the line above always does. The legacy session
	// wire has no listen and still gets the broadcast on its GET stream.
	// An error means the key is already taken, i.e. Register ran twice on
	// one server; the first registration is the one that matters.
	_ = srv.RegisterSubscriptionFilter(server.ListChangedFilterKey(ListChangedFilterKey, "notifications/events/list_changed"))

	leases := cfg.PollLeases
	if leases == nil {
		leases = NewPollLeaseTable()
	}
	idx := cfg.SubscriptionIndex
	if idx == nil {
		idx = NewSubscriptionIndex()
	}
	quota := cfg.Quota
	if quota == nil {
		quota = NewQuota() // no caps configured → every Reserve succeeds
	}

	// Lifecycle hook wiring per SEP-3415 §"Server SDK guidance" →
	// "Subscription lifecycle hooks" L691-705. The SDK installs
	// onRemove on the webhook registry (fires safeOnUnsubscribe
	// for explicit Unregister, TTL prune, PostTerminated) and
	// chains an onExpire hook on the poll-lease table (fires
	// safeOnUnsubscribe when a poll lease ages out). on_subscribe
	// firing happens inline at the per-mode call sites
	// (registerSubscribe for webhook, registerStream for push,
	// registerPoll for poll) — those have the live HookContext /
	// params at hand.
	if webhooks != nil {
		webhooks.AddOnRemoveHook(func(t WebhookTarget) {
			// Drop the index entry first so a racing
			// EmitToSubscription that hasn't yet reached its
			// Lookup will get the unknown-id branch (clean drop)
			// rather than calling DeliverToTarget on a registry
			// the target was just removed from.
			_, _ = idx.RemoveSubscription(context.Background(), RemoveSubscriptionRequest{SubscriptionID: t.ID})
			// Release the quota slot. Pairs with the Reserve in
			// registerSubscribe — fires once per actual removal
			// (Unregister, prune, PostTerminated; NOT suspend —
			// suspend ≠ unsubscribe per SEP-3415 §"Webhook delivery status". Safe for uncapped event-types
			// (no-op).
			quota.Release(t.Principal, t.EventName)
			source, ok := reg.Source(t.EventName)
			if !ok {
				return
			}
			hc := newHookContext(context.Background(), t.Principal, t.ID, DeliveryModeWebhook)
			safeOnUnsubscribe(source.Def().OnUnsubscribe, hc, t.Arguments)
		})
		// Let Deliver look up Match / Transform per event name
		// (SEP-3415 §"Server SDK guidance" without leaking the
		// source registry onto WebhookRegistry. Lookup is per-Deliver
		// so runtime-added sources are immediately discoverable.
		webhooks.SetDefResolver(func(eventName string) EventDef {
			source, ok := reg.Source(eventName)
			if !ok {
				return EventDef{}
			}
			return source.Def()
		})
	}
	// Chain the SDK's onExpire onto whatever the user already
	// configured (via WithPollLeaseOnExpire on the table they passed).
	// Both fire — user diagnostic stays observable while the SDK
	// dispatches to safeOnUnsubscribe. Mutating onExpire under
	// PollLeaseTable.mu so it's safe even if the sweeper has already
	// started reading it.
	sdkOnExpire := func(principal, eventName string, params map[string]any) {
		// Release the quota slot. Pairs with the Reserve in
		// registerPoll on isNew. Fires once per actual lease
		// expiry (the sweeper drives this).
		quota.Release(principal, eventName)
		source, ok := reg.Source(eventName)
		if !ok {
			return
		}
		// Poll has no subscription id — the lease tuple IS the
		// routing identity per SEP-3415 §"Server SDK guidance" →
		// "Unsubscribe timing by mode" L707. SubscriptionID()
		// returns empty.
		hc := newHookContext(context.Background(), principal, "", DeliveryModePoll)
		safeOnUnsubscribe(source.Def().OnUnsubscribe, hc, params)
	}
	leases.mu.Lock()
	if prev := leases.onExpire; prev != nil {
		leases.onExpire = func(p, n string, params map[string]any) {
			prev(p, n, params)
			sdkOnExpire(p, n, params)
		}
	} else {
		leases.onExpire = sdkOnExpire
	}
	leases.mu.Unlock()

	registerList(srv, reg)
	registerPoll(srv, reg, cfg.UnsafeAnonymousPrincipal, leases, quota)
	registerStream(srv, reg, cfg.UnsafeAnonymousPrincipal, newHeartbeatPolicy(cfg), idx, quota)
	if webhooks != nil {
		registerSubscribe(srv, reg, webhooks, cfg.UnsafeAnonymousPrincipal, idx, quota)
		registerUnsubscribe(srv, webhooks, cfg.UnsafeAnonymousPrincipal)
	}
	if cfg.UnsafeAnonymousPrincipal != "" {
		log.Printf("[events] WARNING: UnsafeAnonymousPrincipal=%q — unauthenticated webhook subscribes "+
			"will be accepted under this principal. DEVIATES from spec §\"Subscription Identity\" L361 "+
			"(MUST reject unauthenticated). Use only for demos / development.",
			cfg.UnsafeAnonymousPrincipal)
	}
	return reg
}

// Emit broadcasts an event to all connected SSE clients via Server.Broadcast.
// This is the push delivery path.
//
// ctx threads through to Server.Broadcast for SEP-414 trace
// propagation. The notification payload itself is the Event envelope;
// session-side outbound _meta.traceparent injection happens via the
// existing SEP-414 P2 NotifyInterceptor wraps the server installs
// when WithTracerProvider is configured.
func Emit(ctx context.Context, srv *server.Server, event Event) {
	srv.Broadcast(ctx, "notifications/events/event", event)
}

// EmitToWebhooks delivers an event to all registered webhooks. ctx is
// threaded through to WebhookRegistry.Deliver so the outbound HTTP
// POST carries the W3C traceparent header (SEP-414 P6, issue 683).
func EmitToWebhooks(ctx context.Context, webhooks *WebhookRegistry, event Event) {
	webhooks.Deliver(ctx, event)
}

// --- Protocol method implementations ---

// pollResultWire is the events/poll response shape per the spec — flat
// top-level fields, no `results[]` wrapper. The wrapper was leftover
// from the batching era; with single-subscription enforcement the
// wrapper carried exactly one entry, so we hoist its contents.
//
// Cursor is a pointer so cursorless sources serialize as `cursor: null`.
// Note: there is intentionally no `omitempty` — cursored sources with empty
// cursor still emit `cursor: ""`, only nil maps to JSON null.
//
// Events carries no `omitempty` for the same reason. The spec's response shape
// has `events` always present, and an empty array is the common case rather
// than an edge one: a client looping over the field breaks on the quiet poll,
// which is most of them. A nil slice still marshals to `null`, so the handler
// has to hand this an allocated empty slice, not just drop the tag.
//
// Per-result errors used to live inside this struct (legacy partial-
// success model). They now surface as top-level JSON-RPC errors per
// the spec — single-sub call, single-sub response, single-sub error
// path. See the NotFound branch in registerPoll.
type pollResultWire struct {
	Events     []Event `json:"events"`
	Cursor     *string `json:"cursor"`
	HasMore    bool    `json:"hasMore"`
	Truncated  bool    `json:"truncated,omitempty"`
	NextPollMs int     `json:"nextPollMs,omitempty"`
}

// MarshalJSON emits `events` as an array even when the slice is nil.
//
// Dropping `omitempty` is not enough on its own: a nil slice marshals to
// `null`, which fails the same client loop that an absent key fails. Putting
// the guarantee here rather than at the one call site means a future producer
// of this struct cannot reintroduce the bug by forgetting to allocate.
func (p pollResultWire) MarshalJSON() ([]byte, error) {
	type wire pollResultWire // strip the method to avoid recursing
	if p.Events == nil {
		p.Events = []Event{}
	}
	return json.Marshal(wire(p))
}

// listResultWire is the events/list response shape (spec follow-on
// commit d4faef9 2026-05-01). Optional `nextCursor` matches the
// tools/list / resources/list pagination convention. The library does
// not paginate today (event-type lists are small in practice); the
// field is plumbed for forward compatibility — servers that DO have a
// large advertised set can wrap or replace this handler and emit
// nextCursor without changing the wire shape.
type listResultWire struct {
	Events     []EventDef `json:"events"`
	NextCursor string     `json:"nextCursor,omitempty"`
}

func registerList(srv *server.Server, reg *Registry) {
	srv.HandleMethod("events/list", func(ctx core.MethodContext, id json.RawMessage, params json.RawMessage) *core.Response {
		// Snapshot the registry on every call so runtime-added sources
		// appear on the next events/list without re-registering the
		// handler.
		current := reg.snapshot()
		defs := make([]EventDef, 0, len(current))
		for _, s := range current {
			// Publish the registry's resolved descriptor, not the
			// source's raw one: a source that declared no delivery
			// modes has a derived set that only the registry holds.
			if def, ok := reg.Def(s.Def().Name); ok {
				defs = append(defs, def)
				continue
			}
			defs = append(defs, s.Def())
		}
		return core.NewResponse(id, listResultWire{Events: defs})
	})
}

func registerPoll(srv *server.Server, reg *Registry, unsafeAnon string, leases *PollLeaseTable, quota *Quota) {
	srv.HandleMethod("events/poll", func(ctx core.MethodContext, id json.RawMessage, params json.RawMessage) *core.Response {
		// SEP-3415 §"Request: events/poll"
		// L139-149: flat top-level shape — no subscriptions[]
		// wrapper. MaxAgeMs per SEP-3415 §"Cursor Lifecycle" →
		// "Bounding replay with maxAgeMs" L580.
		var req struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments,omitempty"` // spec PR1 commit 082166f0: renamed from params to match tools/call
			Cursor    *string        `json:"cursor"`
			MaxEvents int            `json:"maxEvents,omitempty"`
			MaxAgeMs  int            `json:"maxAgeMs,omitempty"` // milliseconds; 0 = no floor
		}
		if err := json.Unmarshal(params, &req); err != nil {
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams, err.Error())
		}
		// Helpful diagnostic for clients still sending the legacy wrapper.
		// A flat-shape request with name omitted is indistinguishable from
		// a wrapper-shape request at the struct level (both leave req.Name
		// empty); probe for the wrapper specifically.
		if req.Name == "" {
			var legacyProbe struct {
				Subscriptions []json.RawMessage `json:"subscriptions"`
			}
			if err := json.Unmarshal(params, &legacyProbe); err == nil && legacyProbe.Subscriptions != nil {
				return core.NewErrorResponse(id, core.ErrCodeInvalidParams,
					`events/poll: legacy {subscriptions: [...]} wrapper rejected — send top-level {name, cursor, maxEvents} per SEP-3415 §"Poll-Based Delivery"`)
			}
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams,
				"events/poll: name is required")
		}
		if req.MaxEvents <= 0 {
			req.MaxEvents = 50
		}

		source, ok := reg.Source(req.Name)
		if !ok {
			return newNotFoundError(id, "event", "NotFound")
		}

		// The `delivery` array is a contract, not a description. Answering a
		// poll for a type that advertises push and webhook only would make it
		// unreliable in the direction that matters, since a client reads it to
		// decide what to call. registerStream and subscribe apply the same
		// gate to their own modes.
		if def, ok := reg.Def(req.Name); ok && !supportsDeliveryMode(def.Delivery, DeliveryModePoll) {
			return newUnsupportedError(id, "deliveryMode", DeliveryModePoll.String(),
				"Unsupported: event type "+req.Name+" does not offer poll delivery")
		}

		if errResp := validateArguments(id, reg, req.Name, req.Arguments); errResp != nil {
			return errResp
		}

		// Poll-lease bookkeeping per SEP-3415 §"Server SDK guidance" →
		// "Unsubscribe timing by mode" L707. The lease keys on
		// (principal-or-anon, name, paramsHash). resolvePrincipal
		// returns "" when there's no auth claim AND no
		// UnsafeAnonymousPrincipal fallback — that empty string IS
		// the shared-anon slot the spec describes for unauthenticated
		// servers ("on unauthenticated servers all callers share one
		// lease per (name, params)"). The ok flag is intentionally
		// ignored here: poll has no spec-mandated reject rule, unlike
		// subscribe / stream.
		//
		// Touch fires OnCreate the first time a (principal, name,
		// params) tuple is seen and renews the lease on subsequent
		// polls. We fire safeOnSubscribe inline when Touch reports
		// "newly created" — the lease's onExpire (chained by
		// Register) handles the unsubscribe side from the background
		// sweep goroutine.
		principal, _ := resolvePrincipal(ctx, unsafeAnon)
		if leases.Touch(principal, req.Name, req.Arguments) {
			// Enforce quota BEFORE on_subscribe per SEP-3415 §"Server SDK guidance" (subscription lifecycle hooks).
			// Touch already created the lease; if Reserve fails,
			// roll back the lease so a rejected subscription
			// doesn't sit in the table holding a slot it never
			// got. PollLeaseTable.Remove deletes without firing
			// OnExpire (no on_unsubscribe — the sub never crossed
			// the live line).
			if err := quota.Reserve(principal, req.Name); err != nil {
				leases.Remove(principal, req.Name, req.Arguments)
				return newResourceExhaustedError(id, "subscriptions", int64(quota.Cap(req.Name)), err.Error())
			}
			hc := newHookContext(ctx, principal, "", DeliveryModePoll)
			if err := safeOnSubscribe(source.Def().OnSubscribe, hc, req.Arguments); err != nil {
				// on_subscribe rejected: roll back both the lease
				// and the quota slot — the subscription never
				// became live, so neither side should retain
				// state.
				leases.Remove(principal, req.Name, req.Arguments)
				quota.Release(principal, req.Name)
				return newSubscribeRefusedError(id, err)
			}
		}

		cursorless := source.Def().Cursorless

		// Resolve `cursor: null` to the source's current head ("from now").
		// Cursored sources return Latest(); cursorless sources return "" and
		// the wire layer below translates that to JSON null.
		cursor := ""
		if req.Cursor != nil {
			cursor = *req.Cursor
		} else if !cursorless {
			cursor = source.Latest()
		}

		pr := source.Poll(cursor, req.MaxEvents+1)
		hasMore := len(pr.Events) > req.MaxEvents
		events := pr.Events
		resultCursor := pr.Cursor
		if hasMore {
			events = events[:req.MaxEvents]
			resultCursor = events[len(events)-1].CursorStr()
		}

		// Per-call match/transform on the events the source returned.
		// Match drops events the caller's params don't want; Transform
		// shapes the event for this caller. SEP-3415 §"Server SDK guidance": "Poll subscribers see the same filtering and
		// shaping as push/webhook subscribers." Applied BEFORE the
		// maxAge floor so authors who use Transform to backdate
		// timestamps still get a consistent floor.
		def := source.Def()
		if def.Match != nil || def.Transform != nil {
			hc := newHookContext(ctx, principal, "", DeliveryModePoll)
			kept := make([]Event, 0, len(events))
			for _, e := range events {
				if !safeMatch(def.Match, hc, e, req.Arguments) {
					continue
				}
				delivered, _ := safeTransform(def.Transform, hc, e, req.Arguments)
				kept = append(kept, delivered)
			}
			events = kept
		}

		// maxAgeMs replay floor per SEP-3415 §"Cursor Lifecycle" →
		// "Bounding replay with maxAgeMs" L580. Drop events whose
		// timestamp predates now - maxAgeMs. If filtering removes any,
		// set Truncated=true (signals the gap to the client). When
		// req.MaxAgeMs is 0 (default), no filtering applies.
		if req.MaxAgeMs > 0 && len(events) > 0 {
			floor := time.Now().Add(-time.Duration(req.MaxAgeMs) * time.Millisecond)
			kept := make([]Event, 0, len(events))
			for _, e := range events {
				ts, err := time.Parse(time.RFC3339, e.Timestamp)
				if err != nil || !ts.Before(floor) {
					kept = append(kept, e)
				}
			}
			if len(kept) < len(events) {
				pr.Truncated = true
				// Per spec L529: when filtering removes everything,
				// reset cursor to source head ("now") so the client
				// doesn't re-poll for the dropped events. When some
				// events survived, the resultCursor (last delivered)
				// is already past the floor.
				if len(kept) == 0 && !cursorless {
					resultCursor = source.Latest()
				}
			}
			events = kept
		}

		// For cursorless sources, the wire `cursor` is null regardless of
		// what the source returned. For cursored sources, marshal the
		// resolved string into a *string so it serializes as a JSON string.
		var wireCursor *string
		if !cursorless {
			c := resultCursor
			wireCursor = &c
		}

		// `events` is always an array on the wire, and a nil slice marshals
		// to null, so an empty result has to be allocated rather than left
		// zero. Source.Poll may legitimately return nil on a quiet source.
		if events == nil {
			events = []Event{}
		}

		return core.NewResponse(id, pollResultWire{
			Events:     events,
			Cursor:     wireCursor,
			HasMore:    hasMore,
			Truncated:  pr.Truncated,
			NextPollMs: 5000,
		})
	})
}

// supportsDeliveryMode reports whether an advertised delivery array offers a
// mode. An empty array is treated as offering nothing, which is only reachable
// for a source the registry never normalized.
func supportsDeliveryMode(advertised []string, mode DeliveryMode) bool {
	want := mode.String()
	for _, m := range advertised {
		if m == want {
			return true
		}
	}
	return false
}

// resolvePrincipal returns the principal to use for the canonical
// subscription key, applying the spec's auth-required rule
// (SEP-3415 §"Subscription identity" (authentication required) with the
// UnsafeAnonymousPrincipal escape hatch (events.Config field).
//
// Returns: (principal, ok). When ok is false, the handler MUST reject
// the request with -32024 Forbidden — there is neither real auth
// nor a configured anonymous fallback.
//
// Path-1 (real auth): claims != nil → core.PrincipalFor(claims), which
// builds "<tenant>/<subject>" when the validator populated Tenant, or
// just Subject when single-tenant. Encoding the tenant into the
// canonical-key keeps cross-tenant isolation intact even when two
// realms host the same OAuth subject.
// Path-2 (demo escape): claims == nil and unsafeAnon != "" → unsafeAnon.
//
//	Deliberately deviates from the spec; gated by Unsafe-prefix + startup
//	warning in Register.
//
// Path-3 (strict): claims == nil and unsafeAnon == "" → reject. Spec-correct.
func resolvePrincipal(ctx core.MethodContext, unsafeAnon string) (string, bool) {
	if claims := ctx.AuthClaims(); claims != nil {
		return core.PrincipalFor(claims), true
	}
	if unsafeAnon != "" {
		return unsafeAnon, true
	}
	return "", false
}

func registerSubscribe(srv *server.Server, reg *Registry, webhooks *WebhookRegistry, unsafeAnon string, idx SubscriptionIndexStore, quota *Quota) {
	srv.HandleMethod("events/subscribe", func(ctx core.MethodContext, id json.RawMessage, params json.RawMessage) *core.Response {
		var req struct {
			// ID is parsed only to surface a helpful error if a client
			// sends the legacy field. Per SEP-3415 §"Subscription identity"
			// → "Key composition" L363: "There is no client-generated id
			// — a subscription is fully determined by what it listens
			// for, where it delivers, and who asked." Rejecting a
			// client-supplied id at the wire level makes old SDKs
			// fail loudly instead of silently mis-keying.
			ID        string         `json:"id"`
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments,omitempty"` // spec PR1 commit 082166f0: renamed from params to match tools/call
			Delivery  struct {
				Mode   string `json:"mode"`
				URL    string `json:"url"`
				Secret string `json:"secret,omitempty"`
			} `json:"delivery"`
			Cursor   *string `json:"cursor"`
			MaxAgeMs int     `json:"maxAgeMs,omitempty"` // SEP-3415 §"Cursor Lifecycle"; milliseconds, 0 = no floor
			// TTLMs is the client's suggested subscription lifetime
			// (spec PR1 commit 99f3589c SEP-3415 §"Subscription TTL"). Tristate:
			// absent (server default), `null` (request no-expiry), or
			// a non-negative integer (suggest N ms). Decoded as
			// json.RawMessage because Go's *int64 collapses absent
			// and null both to nil; the handler passes it through to
			// WebhookRegistry.NegotiateExpiry which preserves the
			// distinction. Recommended grant range is minutes up to
			// ~1 day (spec PR1 commit 6967f2ba) — beyond that, prefer
			// an explicit `ttlMs: null` no-expiry over a long finite
			// TTL.
			TTLMs json.RawMessage `json:"ttlMs"`
		}
		if err := json.Unmarshal(params, &req); err != nil {
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams, err.Error())
		}
		if req.ID != "" {
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams,
				"client-supplied id is not accepted; server derives id over (principal, name, params, url) per spec — drop the id field from your subscribe request")
		}
		if _, ok := reg.Source(req.Name); !ok {
			return newNotFoundError(id, "event", "NotFound")
		}

		// The webhook half of the same contract registerPoll enforces. An event
		// type advertising push only should not accept a webhook subscription:
		// a client reads `delivery` to decide what to call, and a server that
		// answers for a mode it never offered makes the array decoration.
		// Found by conformance rather than reasoning, once a fixture finally
		// offered a type that declines webhook (#1417).
		if def, ok := reg.Def(req.Name); ok && !supportsDeliveryMode(def.Delivery, DeliveryModeWebhook) {
			return newUnsupportedError(id, "deliveryMode", DeliveryModeWebhook.String(),
				"Unsupported: event type "+req.Name+" does not offer webhook delivery")
		}
		if errResp := validateArguments(id, reg, req.Name, req.Arguments); errResp != nil {
			return errResp
		}
		if req.Delivery.Mode != "webhook" {
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams, "only webhook delivery mode is supported")
		}
		if req.Delivery.URL == "" {
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams, "delivery.url is required")
		}
		if err := webhooks.ValidateWebhookURL(req.Delivery.URL); err != nil {
			// -32602, not the callback-endpoint error this used to return.
			// The spec names InvalidParams for a rejected delivery.url, and
			// it is the right shape besides: the caller sent a parameter the
			// server will not accept, which is a different thing from a
			// callback that exists and cannot be reached. Delivery-time
			// failures still carry the finer-grained DeliveryErrorBucket via
			// the DeliveryStatus path.
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams,
				"delivery.url rejected: "+err.Error())
		}

		// Spec: delivery.secret is REQUIRED, client-supplied, and MUST
		// match whsec_ + base64 of 24-64 random bytes. Reject malformed
		// values at subscribe time rather than creating a subscription
		// that produces unverifiable deliveries.
		if req.Delivery.Secret == "" {
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams,
				"delivery.secret is required (must be whsec_<base64 of 24-64 random bytes>)")
		}
		if err := validateClientSecret(req.Delivery.Secret); err != nil {
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams,
				"delivery.secret invalid: "+err.Error())
		}

		// SEP-3415 §"Subscription identity" (authentication required):
		// events/subscribe MUST be called with an authenticated principal;
		// servers MUST reject unauthenticated calls with -32024 Forbidden. The
		// UnsafeAnonymousPrincipal escape hatch (Config field) lets demos
		// run anonymously — see resolvePrincipal docs.
		principal, ok := resolvePrincipal(ctx, unsafeAnon)
		if !ok {
			return newForbiddenError(id, "Forbidden")
		}

		// Capture raw subject + session-id off the claims so the BCL
		// fan-out (issue 709) can match a revoked session against this
		// subscription later. Principal stays the canonical-key input
		// (it's "<tenant>/<subject>"); Subject/SessionID are the AS-
		// derived metadata, stored separately.
		var subSubject, subSessionID string
		if claims := ctx.AuthClaims(); claims != nil {
			subSubject = claims.Subject
			subSessionID = claims.SessionID
		}

		// SEP-3415 §"Subscription identity" (key composition): the
		// subscription is identified by (principal, delivery.url, name,
		// params). Two subscribes producing identical canonical bytes
		// refer to the same subscription (idempotent refresh). Different
		// principals → distinct subscriptions (cross-tenant isolation
		// L378).
		canonical := canonicalKey(principal, req.Delivery.URL, req.Name, req.Arguments)
		derivedID := deriveSubscriptionID(canonical)

		// SEP-3415 §"Webhook security" (endpoint verification): no delivery until the endpoint
		// confirms it wants them. Runs synchronously so a failure comes
		// back from this call as -32027 carrying only the category.
		if bucket := webhooks.verifyEndpoint(ctx, verifyEndpointParams{
			Principal:    principal,
			URL:          req.Delivery.URL,
			Secret:       req.Delivery.Secret,
			DerivedID:    derivedID,
			CanonicalKey: canonical,
		}); bucket == verificationThrottled {
			return newResourceExhaustedError(id, "verifications_per_host", int64(webhooks.verifyLimit.max),
				"too many endpoint verifications to this host; retry later")
		} else if bucket != DeliveryErrorNone {
			return newCallbackEndpointError(id, string(bucket), "endpoint verification failed")
		}
		var verifiedAt *time.Time
		if !webhooks.skipEndpointVerification {
			now := time.Now()
			verifiedAt = &now
		}

		noExpiry, expiresOverride := webhooks.NegotiateExpiry(req.TTLMs)
		expiresAt, isNew := webhooks.Register(RegisterParams{
			CanonicalKey:      canonical,
			DerivedID:         derivedID,
			URL:               req.Delivery.URL,
			Secret:            req.Delivery.Secret,
			MaxAgeMs:          req.MaxAgeMs,
			EventName:         req.Name,
			Principal:         principal,
			Subject:           subSubject,
			SessionID:         subSessionID,
			Arguments:         req.Arguments,
			NoExpiry:          noExpiry,
			ExpiresAtOverride: expiresOverride,
			VerifiedAt:        verifiedAt,
		})

		// On first registration only, enforce the quota then fire
		// on_subscribe. Refresh of an existing subscription is
		// renewal, not subscribe — neither hook re-fires (per spec
		// SEP-3415 §"Webhook delivery status" + SEP-3415 §"Server SDK guidance"
		// L691). The webhook on_unsubscribe path + the quota Release
		// run from the registry's onRemove hook (installed in
		// Register above).
		if isNew {
			// Enforce cap BEFORE on_subscribe per SEP-3415 §"Server SDK guidance" (subscription lifecycle hooks). If
			// Reserve fails, roll back the registration so a
			// rejected sub doesn't sit in the registry holding a
			// slot it never got. Unregister fires onRemove →
			// quota.Release (a no-op here because we never
			// successfully Reserved) and idx.Remove (also no-op).
			if err := quota.Reserve(principal, req.Name); err != nil {
				webhooks.Unregister(canonical)
				return newResourceExhaustedError(id, "subscriptions", int64(quota.Cap(req.Name)), err.Error())
			}
			source, _ := reg.Source(req.Name)
			def := source.Def()
			hc := newHookContext(ctx, principal, derivedID, DeliveryModeWebhook)
			if err := safeOnSubscribe(def.OnSubscribe, hc, req.Arguments); err != nil {
				// on_subscribe rejected: roll back the registration.
				// Unregister fires onRemove → quota.Release pairs
				// with the Reserve above (one Release per Reserve).
				webhooks.Unregister(canonical)
				return newSubscribeRefusedError(id, err)
			}
			// Register this webhook target in the SubscriptionIndex
			// AFTER on_subscribe succeeded — no half-provisioned
			// entries. Refresh-of-existing skips the Add entirely
			// (entry from the original subscribe still routes
			// correctly; the canonical key didn't change).
			canonicalCopy := append([]byte(nil), canonical...)
			_, _ = idx.AddSubscription(context.Background(), AddSubscriptionRequest{
				SubscriptionID: derivedID,
				Mode:           DeliveryModeWebhook,
				Deliver: func(event Event) {
					webhooks.DeliverToTarget(ctx, canonicalCopy, event)
				},
			})
		}

		// Resolve `cursor: null` to the source's current head ("from now")
		// for cursored sources. Cursorless sources always serialize as null.
		// An explicit non-null client cursor passes through unchanged.
		source, _ := reg.Source(req.Name) // already validated above
		cursorless := source.Def().Cursorless
		var wireCursor *string
		if cursorless {
			wireCursor = nil
		} else if req.Cursor != nil {
			c := *req.Cursor
			wireCursor = &c
		} else {
			c := source.Latest()
			wireCursor = &c
		}

		// Per spec, the response does NOT echo back the secret. The
		// client supplied it, so the client already knows it.
		//
		// The id field is the SERVER-DERIVED routing handle per spec
		// SEP-3415 §"Subscription identity" (derived id) —
		// non-load-bearing for security, used only as the
		// X-MCP-Subscription-Id header value on delivery POSTs (per
		// SEP-3415 §"Webhook event delivery". Knowing the id grants no
		// operations on the subscription (L378).
		// refreshBefore is always present per spec PR1 commit 99f3589c
		// SEP-3415 §"Subscription TTL". Nullable: a finite grant serializes as
		// an RFC3339 string; a no-expiry grant (nil expiresAt) serializes
		// as JSON null. The map[string]any entry MUST stay present in
		// the no-expiry case — omitting the field would falsely look
		// like an absent grant to a strict client.
		var refreshBefore any
		if expiresAt != nil {
			refreshBefore = expiresAt.Format(time.RFC3339)
		}
		respBody := map[string]any{
			"id":            derivedID,
			"cursor":        wireCursor,
			"refreshBefore": refreshBefore,
		}
		// Include deliveryStatus on refresh response when the target
		// has prior delivery attempts (SEP-3415 §"Webhook delivery status". Omitted on first subscribe — there's
		// nothing to report and an empty object would just be wire
		// bloat.
		if status, ok := deliveryStatusForResponse(webhooks.DeliveryStatus(canonical)); ok {
			respBody["deliveryStatus"] = status
		}
		return core.NewResponse(id, respBody)
	})
}

// deliveryStatusForResponse projects an internal DeliveryStatus into
// the spec wire shape (SEP-3415 §"Webhook delivery status". Returns
// (nil, false) when there's nothing to report (no prior attempts).
//
// Wire shape:
//
//	{
//	  "active":                    bool,
//	  "lastDeliveryAt":            "RFC3339" (omitted if nil),
//	  "lastError":                 "categorical" (omitted if empty),
//	  "failedSince":               "RFC3339" (omitted if nil),
//	  "throttled":                 bool       (omitted if false — spec PR1 commit 21be9c31),
//	  "retryAfterMs":              int        (omitted if nil — spec PR1 commit 21be9c31),
//	  "failingContinuouslySince":  "RFC3339" (omitted if nil — diagnostic, drives
//	                                          no-expiry failure-GC per spec PR1
//	                                          commit 99f3589c SEP-3415 §"Subscription TTL")
//	}
func deliveryStatusForResponse(s DeliveryStatus) (map[string]any, bool) {
	// "Nothing to report" = no successes AND no failures AND not throttled.
	// Throttled is a valid signal even when no delivery has happened yet
	// (e.g., the server rate-limits before the first attempt lands).
	if s.LastDeliveryAt == nil && s.LastError == DeliveryErrorNone && s.FailedSince == nil && !s.Throttled {
		return nil, false
	}
	out := map[string]any{
		"active": s.Active,
	}
	if s.LastDeliveryAt != nil {
		out["lastDeliveryAt"] = s.LastDeliveryAt.Format(time.RFC3339)
	}
	if s.LastError != DeliveryErrorNone {
		out["lastError"] = string(s.LastError)
	}
	if s.FailedSince != nil {
		out["failedSince"] = s.FailedSince.Format(time.RFC3339)
	}
	if s.Throttled {
		out["throttled"] = true
	}
	if s.RetryAfterMs != nil {
		out["retryAfterMs"] = *s.RetryAfterMs
	}
	if s.FailingContinuouslySince != nil {
		out["failingContinuouslySince"] = s.FailingContinuouslySince.Format(time.RFC3339)
	}
	return out, true
}

func registerUnsubscribe(srv *server.Server, webhooks *WebhookRegistry, unsafeAnon string) {
	srv.HandleMethod("events/unsubscribe", func(ctx core.MethodContext, id json.RawMessage, params json.RawMessage) *core.Response {
		// SEP-3415 §"Unsubscribing: events/unsubscribe": resolves on the
		// same canonical tuple as subscribe — (principal, name, params,
		// delivery.url). The derived id is NOT accepted as input.
		var req struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments,omitempty"` // spec PR1 commit 082166f0: renamed from params to match tools/call
			Delivery  *struct {
				URL string `json:"url"`
			} `json:"delivery,omitempty"`
		}
		if err := json.Unmarshal(params, &req); err != nil {
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams, err.Error())
		}
		if req.Name == "" {
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams, "name is required")
		}
		if req.Delivery == nil || req.Delivery.URL == "" {
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams, "delivery.url is required")
		}

		principal, ok := resolvePrincipal(ctx, unsafeAnon)
		if !ok {
			return newForbiddenError(id, "Forbidden")
		}

		canonical := canonicalKey(principal, req.Delivery.URL, req.Name, req.Arguments)
		if !webhooks.Unregister(canonical) {
			// A tuple that never named a subscription is NotFound, not a
			// silent success. wire_shape_test.go described this as future
			// work; the registry has always computed it and the handler
			// threw it away, so a typo in name, arguments or delivery.url
			// read back as a completed teardown.
			return newNotFoundError(id, "subscription", "NotFound")
		}
		return core.NewResponse(id, map[string]any{})
	})
}
