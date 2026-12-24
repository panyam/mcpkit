// memorystore — in-memory Pattern B transport for the events SDK.
//
// memorystore.Bus implements events.Emitter + the Subscribe / Run /
// Close lifecycle exactly like redisstore.Bus, but uses a shared
// in-process Hub instead of Redis pubsub. Used for multi-replica
// tests of mcpkit's events surface without standing up Redis. The Bus
// and Hub wrap eventkit's MemoryBus and Hub (issue 1821).
//
// Typical test wiring:
//
//	hub := memorystore.NewHub()
//	busA, _ := memorystore.NewBus(hub, receiverA)
//	busB, _ := memorystore.NewBus(hub, receiverB)
//	busA.Subscribe(ctx, "chat.message")
//	busB.Subscribe(ctx, "chat.message")
//	go busA.Run(ctx)
//	go busB.Run(ctx)
//	busA.Emit(ctx, events.Event{Name: "chat.message", ...})
//	// busB's receiver fires; busA's does not (self-publish dedup)
//
// Production code does not depend on this package — the canonical
// transport is redisstore. This package exists so multi-replica
// behavior can be exercised in fast in-process tests covering tenant
// scoping, per-slot Match cross-replica, and N×T×M fanout.

package memorystore

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync/atomic"

	"github.com/panyam/eventkit"
	mcpcore "github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/experimental/ext/events"
	"github.com/panyam/mcpkit/server"
)

// EventMethodName mirrors redisstore.EventMethodName — the JSON-RPC
// method the in-memory Bus uses when invoking the receiver on every
// cross-replica event delivery.
const EventMethodName = "notifications/events/event"

// Hub connects the Buses of one simulated cluster. Each Bus on a Hub
// receives what the others emit, and never its own events.
//
// Hubs are safe for concurrent use. Bus.Close detaches a Bus.
type Hub struct {
	hub    *eventkit.Hub[events.Event]
	closed atomic.Bool
}

// NewHub constructs an empty Hub. Hubs are cheap; create one per
// test cluster.
func NewHub() *Hub {
	return &Hub{hub: eventkit.NewHub[events.Event]()}
}

// Close stops delivery between the Hub's Buses. An Emit after Close
// reaches nobody and returns nil. Events already queued on a Bus are
// still delivered. Each Bus's Run keeps going until its own ctx ends or
// its Close is called. Idempotent.
func (h *Hub) Close() {
	h.closed.Store(true)
}

// Bus is the per-replica adapter. Implements events.Emitter so it
// can be wired directly as cfg.Emitter, and provides Subscribe / Run
// / Close lifecycle methods mirroring redisstore.Bus.
//
// Each Bus queues up to 1024 events. Past that, events to it are
// dropped, so a slow receiver never blocks an emitter. The origin
// marker travels beside the event rather than in its Meta, because
// nothing here is serialized.
type Bus struct {
	hub *Hub
	bus *eventkit.MemoryBus[events.Event]
}

// NewBus attaches a new Bus to the Hub. The receiver is invoked once
// per event from another Bus, with method = EventMethodName and params
// = the events.Event. When the event's Meta has a W3C traceparent, the
// ctx passed to Receive has that trace context (SEP-414), as with
// redisstore.Bus. Returns an error when hub or receiver is nil.
func NewBus(hub *Hub, receiver server.NotificationRelayReceiver) (*Bus, error) {
	if hub == nil {
		return nil, errors.New("memorystore.NewBus: hub is required")
	}
	if receiver == nil {
		return nil, errors.New("memorystore.NewBus: receiver is required")
	}
	handler := func(ctx context.Context, _ string, event events.Event) error {
		if tc := mcpcore.ExtractTraceContext(event.Meta); !tc.IsZero() {
			ctx = mcpcore.WithTraceContext(ctx, tc)
		}
		receiver.Receive(ctx, EventMethodName, event)
		return nil
	}
	bus, err := eventkit.NewMemoryBus(hub.hub, handler)
	if err != nil {
		return nil, fmt.Errorf("memorystore.NewBus: %w", err)
	}
	return &Bus{hub: hub, bus: bus}, nil
}

// Emit implements events.Emitter. It queues the event on every other
// Bus attached to the Hub and never waits for a receiver. It stamps the
// ctx's trace context on event.Meta unless the caller set a traceparent.
func (b *Bus) Emit(ctx context.Context, event events.Event) error {
	if b.hub.closed.Load() {
		return nil
	}
	event.Meta = injectTraceContext(ctx, event.Meta)
	return b.bus.Publish(ctx, event.Name, event)
}

// injectTraceContext returns meta with ctx's trace context added. It
// copies meta first, because the caller still holds the original map.
// redisstore has the same function, unexported, in its own module.
func injectTraceContext(ctx context.Context, meta map[string]any) map[string]any {
	tc := mcpcore.TraceContextFromContext(ctx)
	if tc.IsZero() {
		return meta
	}
	if _, callerSet := meta[mcpcore.MetaKeyTraceparent]; callerSet {
		return meta
	}
	cp := make(map[string]any, len(meta)+2)
	maps.Copy(cp, meta)
	mcpcore.InjectTraceContext(cp, tc)
	return cp
}

// Subscribe declares the event names this Bus listens to. Repeating a
// name does nothing. Add names at any time before or after Run. On a
// closed Bus it returns eventkit.ErrBusClosed.
func (b *Bus) Subscribe(ctx context.Context, eventNames ...string) error {
	return b.bus.Subscribe(ctx, eventNames...)
}

// Run starts the receive loop. Blocks until ctx is cancelled or
// Close is called. Returns nil on clean shutdown.
func (b *Bus) Run(ctx context.Context) error {
	return b.bus.Run(ctx)
}

// Close detaches the Bus from its Hub and signals the receive loop
// to exit. Idempotent.
func (b *Bus) Close() error {
	return b.bus.Close()
}

// Compile-time check: Bus satisfies events.Emitter.
var _ events.Emitter = (*Bus)(nil)
