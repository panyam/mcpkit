package events

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/server"
	"github.com/panyam/mcpkit/server/stateless"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// regionSchema mirrors its region argument into Mcp-Param-Region.
var regionSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"region": map[string]any{"type": "string", "x-mcp-header": "Region"},
	},
}

// TestMcpParam_EventsMethodsValidateHeaders pins SEP-3415's custom headers
// from subscription arguments (#1734): on all four named events methods, an
// annotated argument's Mcp-Param header must mirror the body, or the server
// answers HTTP 400 with HeaderMismatch before the handler runs.
func TestMcpParam_EventsMethodsValidateHeaders(t *testing.T) {
	src, _ := NewYieldingSource[fakePayload](EventDef{
		Name:        "region.event",
		Description: "test",
		Delivery:    []string{"poll", "push", "webhook"},
		InputSchema: regionSchema,
	})
	srv := server.NewServer(core.ServerInfo{Name: "mcp-param-test", Version: "0.0.1"})
	Register(Config{
		Sources:                  []EventSource{src},
		Webhooks:                 NewWebhookRegistry(WithUnsafeSkipEndpointVerification()),
		Server:                   srv,
		UnsafeAnonymousPrincipal: "test-anon",
	})
	ts := httptest.NewServer(srv.Handler(server.WithStreamableHTTP(true), server.WithStatelessMode(stateless.ModeStateless)))
	defer ts.Close()

	// send POSTs method with the standard routing headers plus extra, and
	// returns the HTTP status and the JSON-RPC error code (0 for none). A
	// stream that opens counts as accepted.
	send := func(method string, params map[string]any, extra map[string]string) (int, int) {
		t.Helper()
		params["_meta"] = map[string]any{
			"io.modelcontextprotocol/protocolVersion":    core.DraftProtocolVersion2026V1,
			"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "t", "version": "1"},
			"io.modelcontextprotocol/clientCapabilities": map[string]any{},
		}
		raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "POST", ts.URL+"/mcp", bytes.NewReader(raw))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", core.StreamableHTTPAccept)
		req.Header.Set(core.McpMethodHeader, method)
		req.Header.Set(core.HTTPProtocolVersionHeader, core.DraftProtocolVersion2026V1)
		req.Header.Set(core.McpNameHeader, "region.event")
		for k, v := range extra {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		if resp.Header.Get("Content-Type") == "text/event-stream" {
			return resp.StatusCode, 0
		}
		payload, _ := io.ReadAll(resp.Body)
		var rpc struct {
			Error *struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(payload, &rpc)
		if rpc.Error != nil {
			return resp.StatusCode, rpc.Error.Code
		}
		return resp.StatusCode, 0
	}

	args := map[string]any{"region": "us-east"}
	delivery := map[string]any{"mode": "webhook", "url": "https://receiver.example.com/hook"}
	paramsFor := map[string]func() map[string]any{
		"events/poll": func() map[string]any {
			return map[string]any{"name": "region.event", "arguments": args, "cursor": nil}
		},
		"events/stream": func() map[string]any {
			return map[string]any{"name": "region.event", "arguments": args, "cursor": nil}
		},
		"events/subscribe": func() map[string]any {
			return map[string]any{"name": "region.event", "arguments": args, "delivery": map[string]any{
				"mode": "webhook", "url": delivery["url"],
				"secret": "whsec_" + "dGVzdC1zZWNyZXQtMzItYnl0ZXMtbG9uZy4uLi4uLg==",
			}}
		},
		"events/unsubscribe": func() map[string]any {
			return map[string]any{"name": "region.event", "arguments": args, "delivery": delivery}
		},
	}

	for _, method := range []string{"events/poll", "events/stream", "events/subscribe", "events/unsubscribe"} {
		t.Run(method, func(t *testing.T) {
			status, code := send(method, paramsFor[method](), map[string]string{"Mcp-Param-Region": "us-east"})
			assert.NotEqual(t, core.ErrCodeHeaderMismatch, code, "matching header refused (HTTP %d)", status)

			status, code = send(method, paramsFor[method](), map[string]string{"Mcp-Param-Region": "eu-west"})
			assert.Equal(t, http.StatusBadRequest, status, "mismatched header")
			assert.Equal(t, core.ErrCodeHeaderMismatch, code, "mismatched header")

			status, code = send(method, paramsFor[method](), nil)
			assert.Equal(t, http.StatusBadRequest, status, "missing header")
			assert.Equal(t, core.ErrCodeHeaderMismatch, code, "missing header")
		})
	}
}

// TestMcpParam_InvalidAnnotationRefusesSource pins that a source whose
// inputSchema breaks the x-mcp-header rules fails registration, the same way
// an inputSchema that does not compile does, instead of failing every
// request for its type at dispatch time.
func TestMcpParam_InvalidAnnotationRefusesSource(t *testing.T) {
	src, _ := NewYieldingSource[fakePayload](EventDef{
		Name:        "bad.event",
		Description: "test",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"filter": map[string]any{"type": "object", "x-mcp-header": "Filter"},
			},
		},
	})
	srv := server.NewServer(core.ServerInfo{Name: "mcp-param-test", Version: "0.0.1"})
	reg := Register(Config{Server: srv, UnsafeAnonymousPrincipal: "test-anon"})
	err := reg.AddSource(src)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "x-mcp-header")
}
