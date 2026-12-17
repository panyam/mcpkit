package eventsclient_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/panyam/mcpkit/client"
	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/experimental/ext/events"
	eventsclient "github.com/panyam/mcpkit/experimental/ext/events/clients/go"
	"github.com/panyam/mcpkit/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// regionDef mirrors its region argument into Mcp-Param-Region.
var regionDef = events.EventDef{
	Name:        "region.event",
	Description: "test",
	Delivery:    []string{"poll", "push", "webhook"},
	InputSchema: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"region": map[string]any{"type": "string", "x-mcp-header": "Region"},
		},
	},
}

// headerRecorder serves srv and records, per JSON-RPC method, the
// Mcp-Param-Region header of each request and how many requests came in.
type headerRecorder struct {
	mu     sync.Mutex
	region map[string][]string
	count  map[string]int
}

func (h *headerRecorder) record(r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := r.Header.Get(core.McpMethodHeader)
	h.count[m]++
	h.region[m] = append(h.region[m], r.Header.Get("Mcp-Param-Region"))
}

func (h *headerRecorder) regions(method string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.region[method]...)
}

func (h *headerRecorder) calls(method string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.count[method]
}

// paramStack serves regionDef over the stateless wire, where the server
// validates Mcp-Param headers, and returns a connected client.
func paramStack(t *testing.T) (*client.Client, *headerRecorder) {
	t.Helper()
	src, _ := events.NewYieldingSource[fakePayload](regionDef)
	srv := server.NewServer(core.ServerInfo{Name: "mcp-param", Version: "0.1.0"})
	events.Register(events.Config{
		Sources:                  []events.EventSource{src},
		Webhooks:                 events.NewWebhookRegistry(events.WithUnsafeSkipEndpointVerification()),
		Server:                   srv,
		UnsafeAnonymousPrincipal: "test-anon",
	})
	rec := &headerRecorder{region: map[string][]string{}, count: map[string]int{}}
	inner := srv.Handler(server.WithStreamableHTTP(true))
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		inner.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	c := client.NewClient(ts.URL+"/mcp", core.ClientInfo{Name: "t", Version: "1"}, client.WithClientMode(client.ClientModeStateless))
	require.NoError(t, c.Connect(t.Context()))
	t.Cleanup(func() { c.Close() })
	return c, rec
}

// TestMcpParam_ClientSendsHeadersOnEveryNamedMethod pins SEP-3415's client
// MUST (#1734): after events/list, poll, stream, subscribe and unsubscribe
// all carry Mcp-Param-Region, and the validating server accepts them.
func TestMcpParam_ClientSendsHeadersOnEveryNamedMethod(t *testing.T) {
	c, rec := paramStack(t)
	_, err := eventsclient.List(t.Context(), c)
	require.NoError(t, err)
	args := map[string]any{"region": "us-east"}

	p, err := eventsclient.Poll(t.Context(), c, eventsclient.PollOptions{EventName: "region.event", Arguments: args})
	require.NoError(t, err)
	p.Stop()
	<-p.Done()

	s, err := eventsclient.Stream(t.Context(), c, eventsclient.StreamOptions{EventName: "region.event", Arguments: args, DisableReconnect: true})
	require.NoError(t, err)
	s.Stop()
	<-s.Done()

	const hook = "https://receiver.example.com/hook"
	sub, err := eventsclient.Subscribe(t.Context(), c, eventsclient.SubscribeOptions{EventName: "region.event", CallbackURL: hook, Arguments: args})
	require.NoError(t, err)
	sub.Stop()
	require.NoError(t, eventsclient.Unsubscribe(t.Context(), c, "region.event", hook, args))

	for _, m := range []string{"events/poll", "events/stream", "events/subscribe", "events/unsubscribe"} {
		got := rec.regions(m)
		require.NotEmpty(t, got, "%s never reached the server", m)
		assert.Equal(t, "us-east", got[0], "%s without Mcp-Param-Region", m)
	}
}

// TestMcpParam_ClientRelistsAfterHeaderMismatch pins the SHOULD: a client
// that never listed sends no header, gets HeaderMismatch, calls events/list
// again and retries with the header. The caller sees one successful poll.
func TestMcpParam_ClientRelistsAfterHeaderMismatch(t *testing.T) {
	c, rec := paramStack(t)
	p, err := eventsclient.Poll(t.Context(), c, eventsclient.PollOptions{EventName: "region.event", Arguments: map[string]any{"region": "us-east"}})
	require.NoError(t, err)
	p.Stop()
	<-p.Done()

	assert.Equal(t, 1, rec.calls("events/list"), "one re-list after the mismatch")
	got := rec.regions("events/poll")
	require.GreaterOrEqual(t, len(got), 2)
	assert.Equal(t, []string{"", "us-east"}, got[:2], "first try without the header, retry with it")
}

// TestMcpParam_ClientDropsInvalidAnnotations pins the MUST: an event type
// whose annotations break SEP-2243's rules is left out of List's result.
// The events server refuses such a source, so a hand-written events/list
// serves it here.
func TestMcpParam_ClientDropsInvalidAnnotations(t *testing.T) {
	srv := server.NewServer(core.ServerInfo{Name: "bad-annotations", Version: "0.1.0"})
	srv.HandleMethod("events/list", func(_ core.MethodContext, id json.RawMessage, _ json.RawMessage) *core.Response {
		return core.NewResponse(id, map[string]any{"events": []any{
			map[string]any{"name": "good.event", "description": "ok", "delivery": []string{"poll"},
				"inputSchema": regionDef.InputSchema, "payloadSchema": map[string]any{"type": "object"}},
			map[string]any{"name": "bad.event", "description": "object-typed header", "delivery": []string{"poll"},
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
					"filter": map[string]any{"type": "object", "x-mcp-header": "Filter"},
				}},
				"payloadSchema": map[string]any{"type": "object"}},
		}})
	})
	ts := httptest.NewServer(srv.Handler(server.WithStreamableHTTP(true)))
	t.Cleanup(ts.Close)
	c := client.NewClient(ts.URL+"/mcp", core.ClientInfo{Name: "t", Version: "1"})
	require.NoError(t, c.Connect(t.Context()))
	t.Cleanup(func() { c.Close() })

	defs, err := eventsclient.List(t.Context(), c)
	require.NoError(t, err)
	var names []string
	for _, d := range defs {
		names = append(names, d.Name)
	}
	assert.Equal(t, []string{"good.event"}, names)
}

// TestMcpParam_NoHeaderForUnannotatedType pins that a type with no
// annotations gets no Mcp-Param header and keeps the plain call path.
func TestMcpParam_NoHeaderForUnannotatedType(t *testing.T) {
	c, rec := paramStack(t)
	_, err := eventsclient.List(t.Context(), c)
	require.NoError(t, err)
	_, err = eventsclient.Poll(t.Context(), c, eventsclient.PollOptions{EventName: "missing.event"})
	require.Error(t, err)
	for _, v := range rec.regions("events/poll") {
		assert.Empty(t, v)
	}
}
