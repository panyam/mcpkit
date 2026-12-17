package events

// events/stream — push delivery for the MCP Events extension. Spec
// SEP-3415 §"Request: events/stream".
//
// One open events/stream call holds a single subscription's per-stream
// goroutine. The handler:
//
//  1. Validates the subscription (event name exists, principal authorized,
//     source supports push).
//  2. Sends notifications/events/active with the resolved cursor and the
//     granted heartbeatMs: the client's suggestion clamped to the configured
//     bounds, or the default (SEP-3415 §"Request: events/stream", § Lifecycle
//     → Heartbeat interval).
//  3. Subscribes to the source's live channel.
//  4. Loops on (event arrival, a granted interval of silence, ctx.Done):
//     - Event arrival → notifications/events/event (L243-271). If the source
//       signals Truncated=true, prepends a fresh notifications/events/active
//       per spec L285, unless the source has no position to give (cursorless,
//       or nothing yielded yet), where truncated SHOULD be false.
//     - A granted interval with no other frame → notifications/events/heartbeat
//       with the source's current cursor. Every frame restarts that clock.
//       Cursor is JSON null for cursorless sources.
//     - Ctx done (HTTP abort or notifications/cancelled on stdio) → return
//       the empty StreamEventsResult per spec L293.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/server"
)

const defaultStreamHeartbeatInterval = 30 * time.Second

// Default bounds on a client's suggested heartbeatMs.
const (
	defaultStreamHeartbeatMin = time.Second
	defaultStreamHeartbeatMax = 60 * time.Second
)

// heartbeatPolicy decides the heartbeat interval each events/stream grants.
type heartbeatPolicy struct {
	def, min, max time.Duration
}

func newHeartbeatPolicy(cfg Config) heartbeatPolicy {
	p := heartbeatPolicy{def: cfg.StreamHeartbeatInterval, min: cfg.StreamHeartbeatMin, max: cfg.StreamHeartbeatMax}
	if p.def <= 0 {
		p.def = defaultStreamHeartbeatInterval
	}
	if p.min <= 0 {
		p.min = defaultStreamHeartbeatMin
	}
	if p.max <= 0 {
		p.max = defaultStreamHeartbeatMax
	}
	p.min = min(p.min, p.def)
	p.max = max(p.max, p.def)
	return p
}

// grant returns the interval for a stream whose client suggested
// suggestedMs: the suggestion clamped to the bounds, or the default when
// the client suggested nothing usable.
func (p heartbeatPolicy) grant(suggestedMs *int64) time.Duration {
	if suggestedMs == nil || *suggestedMs <= 0 {
		return p.def
	}
	return min(max(time.Duration(*suggestedMs)*time.Millisecond, p.min), p.max)
}

// StreamEventsResult is the typed final frame of an events/stream call. Per
// SEP-3415 it "carries only resultType and the subscription ID in _meta":
// the meaningful content was in the notifications before it, and it exists so
// the request still gets a response. The design sketch had it as an empty
// {"_meta": {}}.
//
// Meta is always emitted (no omitempty), and finalStreamResult fills it with
// the same subscription ID the stream's notifications carried.
type StreamEventsResult struct {
	Meta map[string]any `json:"_meta"`
}

// streamSubscribable is the optional interface a source implements to support
// events/stream push delivery. YieldingSource satisfies this; TypedSource
// does not (it has no internal buffer to fan out from). registerStream
// rejects events/stream for sources lacking this capability with -32026
// Unsupported (data.feature="deliveryMode", data.value="push") per spec.
//
// SubscribeOpts: the SDK passes the resolved subscriber identity
// (Principal / SubscriptionID / Params) at Subscribe time so the
// source can stash it on its subscriberSlot and apply the EventDef's
// Match / Transform (SEP-3415 §"Server SDK guidance" on fanout.
// Implementations that don't care can ignore the opts.
//
// Returns (chan, sender). The sender delivers a single event to THIS
// specific subscription, bypassing Match / Transform — used by
// EmitToSubscription (SEP-3415 §"Server SDK guidance" to route by
// sub id. Sources that don't support targeted delivery can return a
// no-op sender.
type streamSubscribable interface {
	Subscribe(ctx context.Context, opts SubscribeOpts) (<-chan SubscriberEvent, func(Event))
}

// streamMeta carries the parent events/stream request id under the SEP-2575
// key, on every notifications/events/* frame the stream sends.
//
// The id is already on each frame as a top-level `requestId`, which is what the
// design sketch's own examples show, and mcpkit shipped only that for months.
// A client running two concurrent streams has no way to route from it, because
// `requestId` is this extension's own spelling and nothing else in MCP reads
// it; the `_meta` key is the one the rest of the protocol uses for exactly this
// (core.MetaKeySubscriptionID, SEP-2575). Both are sent: the sketch shows
// `requestId` and the rule names `_meta`.
//
// The id is passed through as a JSON value rather than a string, since JSON-RPC
// permits a number or a string and re-encoding would change it.
// finalStreamResult is the events/stream response once the subscription
// ends. SEP-3415: it "carries only resultType and the subscription ID in
// _meta". resultType is stamped by the dispatcher on the 2026-07-28 wire, so
// only the ID is set here. An undecodable id still gets the empty object
// rather than a null _meta.
func finalStreamResult(id json.RawMessage) StreamEventsResult {
	meta := streamMeta(id)
	if meta == nil {
		meta = map[string]any{}
	}
	return StreamEventsResult{Meta: meta}
}

func streamMeta(id json.RawMessage) map[string]any {
	if len(id) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(id, &v); err != nil {
		return nil
	}
	return map[string]any{core.MetaKeySubscriptionID: v}
}

// mergeStreamMeta adds the subscription id to an event's own `_meta` without
// mutating it. The event's map belongs to the source and may be shared across
// subscribers, so writing the per-stream id into it would leak one subscriber's
// request id to every other one.
func mergeStreamMeta(eventMeta map[string]any, id json.RawMessage) map[string]any {
	sub := streamMeta(id)
	if len(eventMeta) == 0 {
		return sub
	}
	merged := make(map[string]any, len(eventMeta)+1)
	for k, v := range eventMeta {
		merged[k] = v
	}
	for k, v := range sub {
		merged[k] = v
	}
	return merged
}

// activeNotifParams is the wire shape of notifications/events/active per
// spec L240. Cursor is *string so cursorless sources serialize as null.
// Truncated is omitted when false to match the spec example payload.
type activeNotifParams struct {
	RequestID json.RawMessage `json:"requestId"`
	Cursor    *string         `json:"cursor"`
	Truncated bool            `json:"truncated,omitempty"`
	// HeartbeatMs is the granted heartbeat interval, sent on every active,
	// the truncation active included. The grant is authoritative.
	HeartbeatMs int64          `json:"heartbeatMs"`
	Meta        map[string]any `json:"_meta,omitempty"`
}

// eventNotifParams is the wire shape of notifications/events/event per
// spec L243-271 + L276 example. The Event fields are inlined alongside
// requestId — clients deserialize the params as a flat object.
type eventNotifParams struct {
	RequestID json.RawMessage `json:"requestId"`
	EventID   string          `json:"eventId"`
	Name      string          `json:"name"`
	Timestamp string          `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
	Cursor    *string         `json:"cursor"`
	Meta      map[string]any  `json:"_meta,omitempty"`
}

// heartbeatNotifParams is the wire shape of notifications/events/heartbeat
// per spec L294. Cursor is *string with NO omitempty — the spec mandates
// the field be present even when null.
type heartbeatNotifParams struct {
	RequestID json.RawMessage `json:"requestId"`
	Cursor    *string         `json:"cursor"`
	Meta      map[string]any  `json:"_meta,omitempty"`
}

// errorNotifParams is the shared wire shape of notifications/events/error
// (spec L255+L261, transient — stream stays open) and
// notifications/events/terminated (spec L783-795, terminal — stream
// closes). Both carry the same {requestId, error{code,message}} envelope
// per the spec's JSON-RPC-error-shaped error payload.
type errorNotifParams struct {
	RequestID json.RawMessage `json:"requestId"`
	Error     errPayload      `json:"error"`
	Meta      map[string]any  `json:"_meta,omitempty"`
}

// errPayload mirrors the JSON-RPC error object shape used in the
// error / terminated notification params. Distinct from ControlError
// (control envelopes) only in serialization site — same fields.
type errPayload struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func registerStream(srv *server.Server, reg *Registry, unsafeAnon string, heartbeats heartbeatPolicy, idx SubscriptionIndexStore, quota *Quota) {
	srv.HandleMethod("events/stream", func(ctx core.MethodContext, id json.RawMessage, params json.RawMessage) *core.Response {
		// Spec L249-267: validate before opening the stream. Errors here
		// produce an immediate JSON-RPC error response and no stream.
		var req struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments,omitempty"` // spec PR1 commit 082166f0: renamed from params to match tools/call
			Cursor    *string        `json:"cursor"`
			MaxAgeMs  int            `json:"maxAgeMs,omitempty"`
			// HeartbeatMs is the client's suggested heartbeat interval.
			HeartbeatMs *int64 `json:"heartbeatMs,omitempty"`
		}
		if err := json.Unmarshal(params, &req); err != nil {
			return core.NewErrorResponse(id, core.ErrCodeInvalidParams, err.Error())
		}
		heartbeat := heartbeats.grant(req.HeartbeatMs)
		grantMs := heartbeat.Milliseconds()
		source, ok := reg.Source(req.Name)
		if !ok {
			return newNotFoundError(id, "event", "NotFound")
		}
		if errResp := validateArguments(id, reg, req.Name, req.Arguments); errResp != nil {
			return errResp
		}

		// SEP-3415 §"Subscription identity" (authentication required):
		// events/stream MUST be called with an authenticated principal —
		// the spec lists -32024 Forbidden among events/stream's immediate
		// errors at L267. Same auth gate as events/subscribe.
		principal, ok := resolvePrincipal(ctx, unsafeAnon)
		if !ok {
			return newForbiddenError(id, "Forbidden")
		}

		// SEP-2575 stateless wire admission: events/stream emits active /
		// event / heartbeat frames via ctx.Notify, so the request needs
		// a live push channel for its lifetime. PR 754 enabled
		// response-as-SSE for the stateless wire — a POST that carries
		// Accept: text/event-stream gets a NotifyFunc threaded onto ctx
		// via WithStatelessNotifyFunc and CanNotify returns true; a POST
		// with plain JSON Accept does not, so ctx.Notify would silently
		// no-op.
		//
		// Fail fast with the same -32026 shape the source-lacks-push
		// branch uses below so clients pick events/poll via one
		// decision rule.
		//
		// Scoped to the stateless wire specifically — legacy callers
		// without an attached notify (e.g., a session whose GET SSE has
		// not opened yet, or test fixtures that call srv.Dispatch
		// directly) keep the historical silent-drop behavior.
		if core.IsStatelessWire(ctx.Context) && !ctx.CanNotify() {
			return newUnsupportedError(id, "deliveryMode", "push",
				"Unsupported: stateless wire does not support push delivery without text/event-stream Accept")
		}

		// The `delivery` array is a contract, the same gate poll and
		// subscribe apply: a source that can stream but declares no push is
		// not served one (#1417). Then the capability check, since an author
		// cannot declare push into existence either.
		if def, ok := reg.Def(req.Name); ok && !supportsDeliveryMode(def.Delivery, DeliveryModePush) {
			return newUnsupportedError(id, "deliveryMode", DeliveryModePush.String(),
				"Unsupported: event type "+req.Name+" does not offer push delivery")
		}
		// Sources that don't expose a Subscribe channel (TypedSource today)
		// can't be served via push either.
		sub, ok := source.(streamSubscribable)
		if !ok {
			return newUnsupportedError(id, "deliveryMode", "push",
				"Unsupported: source does not support push delivery")
		}

		// Enforce quota BEFORE Subscribe + on_subscribe per spec
		// SEP-3415 §"Server SDK guidance" (subscription lifecycle hooks)
		// L705. Done early so a rejected stream never registers a
		// slot or fires any author hooks. Defer the Release on every
		// return path below — pairs 1:1 with this Reserve regardless
		// of how the stream ends (ctx cancel, evCh close, terminated
		// frame, panic).
		if err := quota.Reserve(principal, req.Name); err != nil {
			return newResourceExhaustedError(id, "subscriptions", int64(quota.Cap(req.Name)), err.Error())
		}
		defer quota.Release(principal, req.Name)

		def := source.Def()
		cursorless := def.Cursorless

		// Resolve the initial cursor. Mirrors registerSubscribe:
		//   - cursorless sources always emit `cursor: null`
		//   - non-null client cursor passes through
		//   - null client cursor resolves to source.Latest() ("from now")
		var initialCursor *string
		if !cursorless {
			if req.Cursor != nil {
				c := *req.Cursor
				initialCursor = &c
			} else {
				c := source.Latest()
				initialCursor = &c
			}
		}

		// Derive the per-stream sub id BEFORE subscribing so it can
		// ride on the subscriberSlot for fanout-time HookContext
		// construction. Each stream open gets a fresh random sub id —
		// push doesn't share canonical-tuple identity across
		// concurrent streams from the same principal/name/params, so
		// unlike webhook (where deriveSubscriptionID collapses
		// duplicate subscribes), every open IS a new subscription.
		var subIDBuf [16]byte
		_, _ = rand.Read(subIDBuf[:])
		streamSubID := "sub_" + base64.RawURLEncoding.EncodeToString(subIDBuf[:])

		// Subscribe BEFORE sending the active notification. Per spec
		// L240 active MUST arrive before any event delivery, but
		// "delivery" here means the handler's select loop reading
		// from evCh — that loop doesn't start until below. Doing
		// Subscribe first eliminates a race where a client that
		// observes active and immediately triggers a yield could see
		// the yield miss this stream because the slot wasn't yet
		// registered.
		// The slot lives until the handler returns, which for a stream
		// on_subscribe refuses is right away.
		subCtx, cancelSub := context.WithCancel(ctx)
		defer cancelSub()
		evCh, sender := sub.Subscribe(subCtx, SubscribeOpts{
			Principal:      principal,
			SubscriptionID: streamSubID,
			Arguments:      req.Arguments,
		})

		// Register this stream's sender in the SubscriptionIndex so
		// EmitToSubscription(idx, event, streamSubID) routes here
		// (SEP-3415 §"Server SDK guidance". Removed on every
		// return path so a closed stream's id can't match a stale
		// entry.
		_, _ = idx.AddSubscription(ctx, AddSubscriptionRequest{
			SubscriptionID: streamSubID,
			Mode:           DeliveryModePush,
			Deliver:        sender,
		})
		defer func() {
			_, _ = idx.RemoveSubscription(context.Background(), RemoveSubscriptionRequest{SubscriptionID: streamSubID})
		}()

		// Cross-replica delivery for this stream subscriber happens via
		// the source's subscriber-slot system, NOT via Server.Broadcast.
		// Pattern B Subscribers (e.g. the redisstore Subscriber wired
		// up in the whole-enchilada demo) call source.LocalDeliver on
		// receive, which runs the same per-slot Match / Transform
		// fanout this slot's local yields go through. The slot we
		// registered above (via sub.Subscribe) is what fires for both
		// origin-replica yields and cross-replica relays.

		// Lifecycle hooks for push (SEP-3415 §"Server SDK guidance" →
		// "Subscription lifecycle hooks" L691). on_subscribe fires
		// after the channel is acquired, so a hook can already
		// EmitToSubscription, and before active: a refusal is one of
		// "events/stream's immediate errors" (L267), answered with no
		// stream opened (#1603). on_unsubscribe fires on every return
		// path via defer.
		hc := newHookContext(ctx, principal, streamSubID, DeliveryModePush)
		if err := safeOnSubscribe(def.OnSubscribe, hc, req.Arguments); err != nil {
			return newSubscribeRefusedError(id, err)
		}
		defer safeOnUnsubscribe(def.OnUnsubscribe, hc, req.Arguments)

		// Send the confirmation notification. The loop below reads
		// from evCh; active goes out via ctx.Notify before the loop
		// starts, so any events queued on evCh between Subscribe and
		// Notify still arrive AFTER the active frame on the wire.
		ctx.Notify("notifications/events/active", activeNotifParams{
			RequestID:   id,
			Cursor:      initialCursor,
			HeartbeatMs: grantMs,
			Meta:        streamMeta(id),
		})

		// A heartbeat is owed only after a granted interval with no other
		// frame, so every frame resets the timer.
		quiet := time.NewTimer(heartbeat)
		defer quiet.Stop()
		sent := func() {
			if !quiet.Stop() {
				select {
				case <-quiet.C:
				default:
				}
			}
			quiet.Reset(heartbeat)
		}

		for {
			select {
			case <-ctx.Done():
				// Cancellation: HTTP abort (Streamable HTTP) or
				// notifications/cancelled (stdio, dispatched via the
				// inflight cancel map at server/dispatch.go).
				return core.NewResponse(id, finalStreamResult(id))

			case se, ok := <-evCh:
				if !ok {
					// Subscriber chan closed — source removed our slot.
					// Treat as ctx done.
					return core.NewResponse(id, finalStreamResult(id))
				}

				// Terminal source signal. Emit notifications/events/
				// terminated per spec L783-795 and return —
				// subscription has ended; SDK callback fires + stream
				// closes.
				if se.Terminated != nil {
					ctx.Notify("notifications/events/terminated", errorNotifParams{
						RequestID: id,
						Error:     errPayload{Code: se.Terminated.Code, Message: se.Terminated.Message, Data: se.Terminated.Data},
						Meta:      streamMeta(id),
					})
					return core.NewResponse(id, finalStreamResult(id))
				}

				// Transient source signal. Emit notifications/events/
				// error per spec L255+L261 and stay open —
				// subscription remains active; the next event
				// continues normally.
				if se.Error != nil {
					ctx.Notify("notifications/events/error", errorNotifParams{
						RequestID: id,
						Error:     errPayload{Code: se.Error.Code, Message: se.Error.Message, Data: se.Error.Data},
						Meta:      streamMeta(id),
					})
					sent()
					continue
				}

				if se.Truncated {
					// Spec L285: "the server sends a fresh
					// notifications/events/active {requestId, cursor:<fresh>,
					// truncated:true} and continues delivering." Only when
					// there is a fresh position to send: for a type without
					// replay truncated SHOULD be false (SEP-3415 §"Cursor Lifecycle" (gaps and truncated)), and a source with cursors that has yielded
					// nothing has no position either. Webhook skips the same
					// cases in PostGap.
					latest := ""
					if !cursorless {
						latest = source.Latest()
					}
					if latest != "" {
						ctx.Notify("notifications/events/active", activeNotifParams{
							RequestID:   id,
							Cursor:      &latest,
							Truncated:   true,
							HeartbeatMs: grantMs,
							Meta:        streamMeta(id),
						})
						sent()
					}
					// Truncation usually rides a real delivery, and then the
					// event frame below follows it. YieldGap sends the marker
					// alone, for a source that learns of a loss while it has
					// nothing to deliver; emitting the zero-value Event as an
					// occurrence would put an empty eventId and name on the
					// wire.
					if se.Event.EventID == "" && se.Event.Name == "" {
						continue
					}
				}
				ctx.Notify("notifications/events/event", eventNotifParams{
					RequestID: id,
					EventID:   se.Event.EventID,
					Name:      se.Event.Name,
					Timestamp: se.Event.Timestamp,
					Data:      se.Event.Data,
					Cursor:    se.Event.Cursor,
					Meta:      mergeStreamMeta(se.Event.Meta, id),
				})
				sent()

			case <-quiet.C:
				var c *string
				if !cursorless {
					latest := source.Latest()
					c = &latest
				}
				ctx.Notify("notifications/events/heartbeat", heartbeatNotifParams{
					RequestID: id,
					Cursor:    c,
					Meta:      streamMeta(id),
				})
				quiet.Reset(heartbeat)
			}
		}
	})
}
