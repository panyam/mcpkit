// bus.go — bundled Pattern B Publisher + Subscriber.
//
// Bus is the recommended adopter entry point for redisstore. It owns a
// per-instance origin marker, wires its Publisher and Subscriber
// against that marker (so self-publishes are dropped before they
// re-fire local handlers), and exposes a small surface:
//
//   bus, err := redisstore.NewBus(opts, receiver)   // construct
//   bus.Emit(ctx, event)                            // implements events.Emitter
//   bus.Subscribe(ctx, "chat.message", ...)         // declare channels
//   bus.Run(ctx)                                    // start receive loop
//   bus.Close()                                     // tear down
//
// receiver is a server.NotificationRelayReceiver — the routing
// abstraction mcpkit exposes for cross-replica notification delivery.
// For events specifically, pass an events.LocalDeliverer-shaped
// receiver that knows how to look up the source by event.Name and call
// LocalDeliver. For capability-shaped notifications (tools/list_changed
// etc.), pass server.NewCapabilityBroadcastReceiver.
//
// Bus runs on eventkit's Redis Bus (issue 1817), with the origin marker
// in event.Meta so the wire shape matches Publisher and Subscriber.
// Those two remain exported for adopters who need lower-level control,
// but the standard adoption path is Bus.

package redisstore

import (
	"context"
	"errors"
	"fmt"

	mcpcore "github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/experimental/ext/events"
	"github.com/panyam/mcpkit/server"

	ekredis "github.com/panyam/eventkit/redis"
)

// EventMethodName is the JSON-RPC method name redisstore.Bus uses when
// invoking server.NotificationRelayReceiver.Receive for events
// delivered via this transport. Exposed so adopters writing custom
// receivers can switch on it without hard-coding the string.
const EventMethodName = "notifications/events/event"

// Bus bundles publish and receive against a per-instance origin marker,
// so a replica never hands its own events back to itself. Implements
// events.Emitter so it can be wired into events.Config.Emitter directly.
//
// Concurrency: Emit is safe for concurrent calls. Subscribe / Run /
// Close should be called from a single goroutine after construction
// (typical pattern: Subscribe once, Run in a goroutine, Close on
// shutdown).
type Bus struct {
	bus *ekredis.Bus[events.Event]
}

// NewBus constructs a Bus. The receiver is invoked once per event from
// another replica. Returns an error when opts.Client or receiver is nil.
//
// The receiver's Receive is called with method = EventMethodName and
// params = the decoded events.Event, with the origin marker removed
// from Meta. When the event's Meta has a W3C traceparent, the ctx
// passed to Receive carries that trace context (SEP-414).
func NewBus(opts Options, receiver server.NotificationRelayReceiver) (*Bus, error) {
	if opts.Client == nil {
		return nil, errors.New("redisstore.NewBus: Options.Client is required")
	}
	if receiver == nil {
		return nil, errors.New("redisstore.NewBus: receiver is required")
	}
	opts = eventsDefaults(opts)
	handler := func(ctx context.Context, _ string, event events.Event) error {
		if tc := mcpcore.ExtractTraceContext(event.Meta); !tc.IsZero() {
			ctx = mcpcore.WithTraceContext(ctx, tc)
		}
		receiver.Receive(ctx, EventMethodName, event)
		return nil
	}
	bus, err := ekredis.NewBus(ekredis.Options{
		Client: opts.Client,
		Prefix: opts.ChannelPrefix,
		Logger: opts.Logger,
	}, ekredis.BusOptions[events.Event]{
		Codec:  JSONCodec{},
		Marker: metaOriginMarker{},
	}, handler)
	if err != nil {
		return nil, fmt.Errorf("redisstore.NewBus: %w", err)
	}
	return &Bus{bus: bus}, nil
}

// Emit implements events.Emitter. It stamps the ctx's trace context on
// event.Meta unless the caller set a traceparent, then publishes on the
// event name's channel.
func (b *Bus) Emit(ctx context.Context, event events.Event) error {
	event.Meta = injectTraceContext(ctx, event.Meta)
	return b.bus.Publish(ctx, event.Name, event)
}

// Subscribe declares the event names the Bus listens on. Repeating a
// name does nothing. Add names at any time before or after Run.
func (b *Bus) Subscribe(ctx context.Context, eventNames ...string) error {
	return b.bus.Subscribe(ctx, eventNames...)
}

// Run starts the receive loop. Blocks until ctx is cancelled or Close
// is called, and returns nil then. Typical use:
//
//	go bus.Run(ctx)
func (b *Bus) Run(ctx context.Context) error {
	return b.bus.Run(ctx)
}

// Close tears down the pubsub connection. Idempotent. Does NOT close
// the underlying *redis.Client; the adopter closes it.
func (b *Bus) Close() error {
	return b.bus.Close()
}

// metaOriginMarker keeps the Bus's origin marker in event.Meta under
// originMetaKey, the same place Publisher puts it.
type metaOriginMarker struct{}

func (metaOriginMarker) Stamp(e events.Event, origin string) events.Event {
	e.Meta = stampOriginIDOnMeta(e.Meta, origin)
	return e
}

func (metaOriginMarker) Origin(e events.Event) string { return originIDFromMeta(e.Meta) }

func (metaOriginMarker) Strip(e events.Event) events.Event {
	e.Meta = stripOriginIDFromMeta(e.Meta)
	return e
}

// Compile-time checks.
var (
	_ events.Emitter                     = (*Bus)(nil)
	_ ekredis.OriginMarker[events.Event] = metaOriginMarker{}
)
