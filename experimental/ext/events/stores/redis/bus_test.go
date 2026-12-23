package redisstore

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	mcpcore "github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/experimental/ext/events"
)

// captureReceiver records what a Bus hands its receiver, with the ctx's
// trace context.
type captureReceiver struct {
	mu     sync.Mutex
	got    []events.Event
	traces []mcpcore.TraceContext
	method string
}

func (c *captureReceiver) Receive(ctx context.Context, method string, params any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.method = method
	c.got = append(c.got, params.(events.Event))
	c.traces = append(c.traces, mcpcore.TraceContextFromContext(ctx))
}

func (c *captureReceiver) snapshot() []events.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]events.Event(nil), c.got...)
}

// startBus builds a Bus subscribed to names and runs it until the test
// ends.
func startBus(t *testing.T, opts Options, recv *captureReceiver, names ...string) *Bus {
	t.Helper()
	bus, err := NewBus(opts, recv)
	require.NoError(t, err)
	require.NoError(t, bus.Subscribe(t.Context(), names...))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = bus.Run(ctx) }()
	t.Cleanup(func() { cancel(); _ = bus.Close(); <-done })
	return bus
}

// emitUntil publishes ev from bus until recv has n events. Redis applies
// a SUBSCRIBE a moment after it returns, so the first publishes can miss.
func emitUntil(t *testing.T, bus *Bus, ctx context.Context, ev events.Event, recv *captureReceiver, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		require.NoError(t, bus.Emit(ctx, ev))
		return len(recv.snapshot()) >= n
	}, 3*time.Second, 25*time.Millisecond)
}

func TestBus_PeerReceivesAndPublisherDoesNot(t *testing.T) {
	opts := Options{Client: newTestClient(t)}
	ra, rb := &captureReceiver{}, &captureReceiver{}
	a := startBus(t, opts, ra, "chat.message")
	startBus(t, opts, rb, "chat.message")

	ev := sample("chat.message", "hi")
	ev.Meta = map[string]any{"k": "v"}
	emitUntil(t, a, t.Context(), ev, rb, 1)

	got := rb.snapshot()[0]
	rb.mu.Lock()
	assert.Equal(t, EventMethodName, rb.method)
	rb.mu.Unlock()
	assert.Equal(t, ev.EventID, got.EventID)
	assert.JSONEq(t, string(ev.Data), string(got.Data))
	assert.Equal(t, "v", got.Meta["k"])
	assert.NotContains(t, got.Meta, originMetaKey, "the receiver must never see the origin marker")
	assert.NotContains(t, ev.Meta, originMetaKey, "Emit must not write the marker into the caller's Meta")
	assert.Empty(t, ra.snapshot(), "a Bus must drop its own publishes")
}

func TestBus_PropagatesTraceContext(t *testing.T) {
	opts := Options{Client: newTestClient(t)}
	ra, rb := &captureReceiver{}, &captureReceiver{}
	a := startBus(t, opts, ra, "chat.message")
	startBus(t, opts, rb, "chat.message")

	ctx := mcpcore.WithTraceContext(t.Context(), mcpcore.TraceContext{Traceparent: testTraceparent})
	emitUntil(t, a, ctx, sample("chat.message", "traced"), rb, 1)

	rb.mu.Lock()
	defer rb.mu.Unlock()
	assert.Equal(t, testTraceparent, rb.got[0].Meta[mcpcore.MetaKeyTraceparent])
	assert.Equal(t, testTraceparent, rb.traces[0].Traceparent, "the receiver's ctx must carry the publisher's trace")
}

// TestBus_WireShape pins what goes over Redis, so replicas on two
// versions of this package still understand each other: the JSON
// event on "mcpkit.events.<name>", with the origin marker inside _meta.
func TestBus_WireShape(t *testing.T) {
	cli := newTestClient(t)
	bus := startBus(t, Options{Client: cli}, &captureReceiver{}, "chat.message")

	raw := cli.Subscribe(t.Context(), EventsChannelPrefix+".chat.message")
	defer raw.Close()
	_, err := raw.Receive(t.Context()) // subscription confirmation
	require.NoError(t, err)

	require.NoError(t, bus.Emit(t.Context(), sample("chat.message", "wire")))
	msg, err := raw.ReceiveMessage(t.Context())
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(msg.Payload), &got))
	assert.Equal(t, "chat.message", got["name"])
	meta, _ := got["_meta"].(map[string]any)
	require.NotNil(t, meta, "the marker travels in _meta")
	assert.NotEmpty(t, meta[originMetaKey])
}

func TestBus_IgnoresUnsubscribedNames(t *testing.T) {
	opts := Options{Client: newTestClient(t)}
	ra, rb := &captureReceiver{}, &captureReceiver{}
	a := startBus(t, opts, ra, "chat.message")
	startBus(t, opts, rb, "chat.message")

	emitUntil(t, a, t.Context(), sample("chat.message", "warm"), rb, 1)
	require.NoError(t, a.Emit(t.Context(), sample("other.event", "x")))
	require.NoError(t, a.Emit(t.Context(), sample("chat.message", "marker")))
	require.Eventually(t, func() bool {
		evs := rb.snapshot()
		return evs[len(evs)-1].Data != nil && string(evs[len(evs)-1].Data) == `{"text":"marker"}`
	}, 3*time.Second, 10*time.Millisecond)
	for _, e := range rb.snapshot() {
		assert.NotEqual(t, "other.event", e.Name)
	}
}

func TestNewBus_RequiresClientAndReceiver(t *testing.T) {
	_, err := NewBus(Options{}, &captureReceiver{})
	assert.Error(t, err)
	_, err = NewBus(Options{Client: newTestClient(t)}, nil)
	assert.Error(t, err)
}
