package memorystore_test

import (
	"context"
	"sync"
	"testing"
	"time"

	mcpcore "github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/experimental/ext/events"
	memorystore "github.com/panyam/mcpkit/experimental/ext/events/stores/memory"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureReceiver records what a Bus hands to its receiver, in order.
type captureReceiver struct {
	mu      sync.Mutex
	methods []string
	got     []events.Event
	traces  []mcpcore.TraceContext
}

func (c *captureReceiver) Receive(ctx context.Context, method string, params any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.methods = append(c.methods, method)
	c.got = append(c.got, params.(events.Event))
	c.traces = append(c.traces, mcpcore.TraceContextFromContext(ctx))
}

func (c *captureReceiver) ids() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, 0, len(c.got))
	for _, e := range c.got {
		out = append(out, e.EventID)
	}
	return out
}

func newTestBus(t *testing.T, hub *memorystore.Hub, names ...string) (*memorystore.Bus, *captureReceiver) {
	t.Helper()
	rec := &captureReceiver{}
	bus, err := memorystore.NewBus(hub, rec)
	require.NoError(t, err)
	t.Cleanup(func() { _ = bus.Close() })
	require.NoError(t, bus.Subscribe(t.Context(), names...))
	return bus, rec
}

func sample(name, id string) events.Event {
	return events.Event{EventID: id, Name: name}
}

func waitForIDs(t *testing.T, rec *captureReceiver, want ...string) {
	t.Helper()
	require.Eventually(t, func() bool { return len(rec.ids()) >= len(want) }, 2*time.Second, time.Millisecond)
	assert.Equal(t, want, rec.ids())
}

func TestNewBus_RequiresHubAndReceiver(t *testing.T) {
	_, err := memorystore.NewBus(nil, &captureReceiver{})
	assert.Error(t, err)
	_, err = memorystore.NewBus(memorystore.NewHub(), nil)
	assert.Error(t, err)
}

// A queue is first in, first out. So once the peer's event reaches a,
// a's own earlier event would have too, if the Bus delivered it.
func TestBus_DeliversToPeersNotToSelf(t *testing.T) {
	hub := memorystore.NewHub()
	a, ra := newTestBus(t, hub, "chat.message")
	b, rb := newTestBus(t, hub, "chat.message")
	go a.Run(t.Context())
	go b.Run(t.Context())

	require.NoError(t, a.Emit(t.Context(), sample("chat.message", "from-a")))
	waitForIDs(t, rb, "from-a")
	require.NoError(t, b.Emit(t.Context(), sample("chat.message", "from-b")))
	waitForIDs(t, ra, "from-b")

	assert.Equal(t, []string{memorystore.EventMethodName}, rb.methods)
}

func TestBus_IgnoresUnsubscribedNamesUntilSubscribed(t *testing.T) {
	hub := memorystore.NewHub()
	a, _ := newTestBus(t, hub)
	b, rb := newTestBus(t, hub, "chat.message")
	go b.Run(t.Context())

	require.NoError(t, a.Emit(t.Context(), sample("other", "skipped")))
	require.NoError(t, a.Emit(t.Context(), sample("chat.message", "1")))
	waitForIDs(t, rb, "1")

	require.NoError(t, b.Subscribe(t.Context(), "other", "chat.message"))
	require.NoError(t, a.Emit(t.Context(), sample("other", "2")))
	waitForIDs(t, rb, "1", "2")
}

func TestBus_Close(t *testing.T) {
	bus, _ := newTestBus(t, memorystore.NewHub(), "chat.message")
	done := make(chan error, 1)
	go func() { done <- bus.Run(t.Context()) }()

	require.NoError(t, bus.Close())
	require.NoError(t, bus.Close(), "Close is idempotent")
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after Close")
	}
	assert.Error(t, bus.Subscribe(t.Context(), "chat.message"))
}

func TestBus_RunReturnsWhenContextEnds(t *testing.T) {
	bus, _ := newTestBus(t, memorystore.NewHub(), "chat.message")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	assert.NoError(t, bus.Run(ctx))
}

// b's queue holds "before" when the Hub closes. b still gets it, and
// gets nothing emitted later.
func TestHub_CloseStopsDelivery(t *testing.T) {
	hub := memorystore.NewHub()
	a, _ := newTestBus(t, hub, "chat.message")
	b, rb := newTestBus(t, hub, "chat.message")

	require.NoError(t, a.Emit(t.Context(), sample("chat.message", "before")))
	hub.Close()
	hub.Close()
	require.NoError(t, a.Emit(t.Context(), sample("chat.message", "after")))
	late, _ := newTestBus(t, hub, "chat.message")
	require.NoError(t, late.Emit(t.Context(), sample("chat.message", "late")))

	go b.Run(t.Context())
	waitForIDs(t, rb, "before")
	assert.Never(t, func() bool { return len(rb.ids()) > 1 }, 50*time.Millisecond, 5*time.Millisecond)
}

const (
	ctxTraceparent    = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	callerTraceparent = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
)

func TestBus_TraceContext(t *testing.T) {
	traced := mcpcore.WithTraceContext(t.Context(), mcpcore.TraceContext{Traceparent: ctxTraceparent, Tracestate: "v=1"})
	for _, tc := range []struct {
		name      string
		ctx       context.Context
		meta      map[string]any
		wantMeta  map[string]any
		wantTrace mcpcore.TraceContext
	}{
		{
			name: "from the emitter's ctx",
			ctx:  traced,
			meta: map[string]any{"k": "v"},
			wantMeta: map[string]any{
				"k":                        "v",
				mcpcore.MetaKeyTraceparent: ctxTraceparent,
				mcpcore.MetaKeyTracestate:  "v=1",
			},
			wantTrace: mcpcore.TraceContext{Traceparent: ctxTraceparent, Tracestate: "v=1"},
		},
		{
			name:      "a traceparent already in Meta wins",
			ctx:       traced,
			meta:      map[string]any{mcpcore.MetaKeyTraceparent: callerTraceparent},
			wantMeta:  map[string]any{mcpcore.MetaKeyTraceparent: callerTraceparent},
			wantTrace: mcpcore.TraceContext{Traceparent: callerTraceparent},
		},
		{name: "no trace leaves Meta nil", ctx: t.Context()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub := memorystore.NewHub()
			a, _ := newTestBus(t, hub)
			b, rb := newTestBus(t, hub, "chat.message")
			go b.Run(t.Context())

			before := len(tc.meta)
			ev := sample("chat.message", "1")
			ev.Meta = tc.meta
			require.NoError(t, a.Emit(tc.ctx, ev))
			waitForIDs(t, rb, "1")

			assert.Equal(t, tc.wantMeta, rb.got[0].Meta)
			assert.Equal(t, tc.wantTrace, rb.traces[0])
			assert.Len(t, tc.meta, before, "Emit must not write to the caller's Meta")
		})
	}
}
