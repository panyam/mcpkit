package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/panyam/mcpkit/client"
	core "github.com/panyam/mcpkit/core"
)

// TestMRTR_BasicElicitationRoundTrip exercises the SEP-2322 ephemeral flow
// end-to-end through the live HTTP transport: round 1 returns
// InputRequiredResult{inputRequests, requestState}; round 2 (same tool, same
// arguments, but with the echoed inputResponses + requestState) returns a
// complete ToolResult. Mirrors the upstream conformance scenario A1.
func TestMRTR_BasicElicitationRoundTrip(t *testing.T) {
	srv := NewServer(core.ServerInfo{Name: "mrtr-test", Version: "0.0.1"})

	srv.RegisterTool(
		core.ToolDef{
			Name:        "test_tool_with_elicitation",
			Description: "Asks for user name then greets them",
			InputSchema: map[string]any{"type": "object"},
		},
		func(ctx core.ToolContext, req core.ToolRequest) (core.ToolResponse, error) {
			if !ctx.HasInputResponses() {
				return ctx.RequestInput(core.InputRequests{
					"user_name": core.InputRequest{
						Method: "elicitation/create",
						Params: json.RawMessage(`{"message":"What is your name?","requestedSchema":{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}}`),
					},
				})
			}
			raw := ctx.InputResponse("user_name")
			var er struct {
				Action  string `json:"action"`
				Content struct {
					Name string `json:"name"`
				} `json:"content"`
			}
			if err := json.Unmarshal(raw, &er); err != nil {
				return core.ErrorResult("malformed elicitation response"), nil
			}
			return core.TextResult("Hello, " + er.Content.Name + "!"), nil
		},
	)

	c := connectMRTRClient(t, srv)

	// Round 1: no inputResponses → expect InputRequiredResult
	r1, err := c.Call(t.Context(), "tools/call", map[string]any{
		"name":      "test_tool_with_elicitation",
		"arguments": map[string]any{},
	})
	if err != nil {
		t.Fatalf("round 1: %v", err)
	}
	var m1 map[string]any
	if err := json.Unmarshal(r1.Raw, &m1); err != nil {
		t.Fatalf("unmarshal r1: %v", err)
	}
	if m1["resultType"] != "input_required" {
		t.Fatalf("round 1 resultType = %v, want \"incomplete\"; raw=%s", m1["resultType"], r1.Raw)
	}
	reqs, ok := m1["inputRequests"].(map[string]any)
	if !ok {
		t.Fatalf("round 1 inputRequests missing; raw=%s", r1.Raw)
	}
	entry, ok := reqs["user_name"].(map[string]any)
	if !ok {
		t.Fatalf("round 1 inputRequests[user_name] missing; raw=%s", r1.Raw)
	}
	if entry["method"] != "elicitation/create" {
		t.Errorf("round 1 method = %v, want elicitation/create", entry["method"])
	}
	state1, _ := m1["requestState"].(string)
	if state1 == "" {
		t.Fatalf("round 1 requestState missing; raw=%s", r1.Raw)
	}

	// Round 2: echo back inputResponses + requestState → expect complete
	r2, err := c.Call(t.Context(), "tools/call", map[string]any{
		"name":      "test_tool_with_elicitation",
		"arguments": map[string]any{},
		"inputResponses": map[string]any{
			"user_name": map[string]any{
				"action":  "accept",
				"content": map[string]any{"name": "Alice"},
			},
		},
		"requestState": state1,
	})
	if err != nil {
		t.Fatalf("round 2: %v", err)
	}
	var m2 map[string]any
	if err := json.Unmarshal(r2.Raw, &m2); err != nil {
		t.Fatalf("unmarshal r2: %v", err)
	}
	if rt := m2["resultType"]; rt != "complete" && rt != nil {
		t.Errorf("round 2 resultType = %v, want \"complete\" (or absent)", rt)
	}
	content, ok := m2["content"].([]any)
	if !ok || len(content) == 0 {
		t.Fatalf("round 2 missing content array; raw=%s", r2.Raw)
	}
	first := content[0].(map[string]any)
	if !strings.Contains(first["text"].(string), "Hello, Alice") {
		t.Errorf("round 2 text = %v, want greeting with Alice", first["text"])
	}
}

// TestMRTR_RequestStateSigned verifies that with WithRequestStateSigning, the
// requestState minted by the server is HMAC-signed (decodes via the same
// VerifyRequestState helper used internally) and that the signed token
// round-trips intact through the dispatch verifier on retry.
func TestMRTR_RequestStateSigned(t *testing.T) {
	signingKey := []byte("test-signing-key-do-not-use-in-prod")

	srv := NewServer(
		core.ServerInfo{Name: "mrtr-signed-test", Version: "0.0.1"},
		WithRequestStateSigning(signingKey, time.Hour),
	)

	srv.RegisterTool(
		core.ToolDef{
			Name:        "stateful",
			Description: "Confirms requestState validation",
			InputSchema: map[string]any{"type": "object"},
		},
		func(ctx core.ToolContext, req core.ToolRequest) (core.ToolResponse, error) {
			if ctx.RequestState() == "" {
				return ctx.RequestInput(core.InputRequests{
					"confirm": core.InputRequest{
						Method: "elicitation/create",
						Params: json.RawMessage(`{"message":"Confirm?"}`),
					},
				})
			}
			// Dispatch already verified the token by the time we get here.
			return core.TextResult("state-ok"), nil
		},
	)

	c := connectMRTRClient(t, srv)

	r1, err := c.Call(t.Context(), "tools/call", map[string]any{
		"name":      "stateful",
		"arguments": map[string]any{},
	})
	if err != nil {
		t.Fatalf("round 1: %v", err)
	}
	var m1 map[string]any
	json.Unmarshal(r1.Raw, &m1)
	state1 := m1["requestState"].(string)
	if state1 == "" {
		t.Fatalf("expected non-empty requestState; raw=%s", r1.Raw)
	}
	// Signed tokens are "<sig>.<payload>" base64url; non-signed nonces have no '.'.
	if !strings.Contains(state1, ".") {
		t.Errorf("expected signed requestState (sig.payload form); got %q", state1)
	}

	// Verify the embedded payload with the same key/helper the server uses.
	embedded, err := core.VerifyMRTRState(signingKey, state1)
	if err != nil {
		t.Fatalf("VerifyMRTRState: %v (token=%q)", err, state1)
	}
	if embedded.Tool != "stateful" {
		t.Errorf("embedded.Tool = %q, want stateful", embedded.Tool)
	}

	// Round 2: echo signed state back — should be accepted.
	r2, err := c.Call(t.Context(), "tools/call", map[string]any{
		"name":      "stateful",
		"arguments": map[string]any{},
		"inputResponses": map[string]any{
			"confirm": map[string]any{"action": "accept", "content": map[string]any{"ok": true}},
		},
		"requestState": state1,
	})
	if err != nil {
		t.Fatalf("round 2: %v", err)
	}
	var m2 map[string]any
	json.Unmarshal(r2.Raw, &m2)
	content, _ := m2["content"].([]any)
	if len(content) == 0 || !strings.Contains(content[0].(map[string]any)["text"].(string), "state-ok") {
		t.Errorf("round 2 should confirm state-ok; raw=%s", r2.Raw)
	}
}

// TestMRTR_TamperedRequestStateRejected verifies that a signed-mode server
// rejects a forged requestState with -32602. Without this, an attacker could
// drive the MRTR loop with arbitrary state.
func TestMRTR_TamperedRequestStateRejected(t *testing.T) {
	srv := NewServer(
		core.ServerInfo{Name: "mrtr-tamper-test", Version: "0.0.1"},
		WithRequestStateSigning([]byte("real-key"), time.Hour),
	)
	srv.RegisterTool(
		core.ToolDef{
			Name:        "stateful",
			Description: "",
			InputSchema: map[string]any{"type": "object"},
		},
		func(ctx core.ToolContext, req core.ToolRequest) (core.ToolResponse, error) {
			return core.TextResult("ok"), nil
		},
	)

	c := connectMRTRClient(t, srv)

	// Forged token: well-formed MRTR shape but signed with a different key.
	forged, err := core.SignMRTRState([]byte("attacker-key"), core.MRTRRoundState{Tool: "stateful"}, time.Hour)
	if err != nil {
		t.Fatalf("SignMRTRState: %v", err)
	}

	_, callErr := c.Call(t.Context(), "tools/call", map[string]any{
		"name":         "stateful",
		"arguments":    map[string]any{},
		"requestState": forged,
	})
	if callErr == nil {
		t.Fatal("expected tampered requestState to be rejected")
	}
	rpcErr, ok := callErr.(*client.RPCError)
	if !ok {
		t.Fatalf("expected *client.RPCError, got %T: %v", callErr, callErr)
	}
	if rpcErr.Code != core.ErrCodeInvalidParams {
		t.Errorf("code = %d, want %d (invalid params)", rpcErr.Code, core.ErrCodeInvalidParams)
	}
}

// TestMRTR_MultiRoundAccumulatesAnswers verifies the SEP-2322 multi-round
// flow: round 1 asks for step1, round 2 asks for step2 (with step1 carried
// over via requestState), round 3 returns complete with both answers
// available to the handler. The wire payload only ships the CURRENT round's
// inputResponses; dispatch carries the rest forward inside requestState.
// Mirrors the upstream conformance scenario A6.
func TestMRTR_MultiRoundAccumulatesAnswers(t *testing.T) {
	srv := NewServer(
		core.ServerInfo{Name: "mrtr-multi-round", Version: "0.0.1"},
		WithRequestStateSigning([]byte("multi-round-key"), time.Hour),
	)
	srv.RegisterTool(
		core.ToolDef{
			Name:        "test_incomplete_result_multi_round",
			Description: "Two-step elicitation",
			InputSchema: map[string]any{"type": "object"},
		},
		func(ctx core.ToolContext, req core.ToolRequest) (core.ToolResponse, error) {
			if ctx.InputResponse("step1") == nil {
				return ctx.RequestInput(core.InputRequests{
					"step1": core.InputRequest{
						Method: "elicitation/create",
						Params: json.RawMessage(`{"message":"Step 1: name?"}`),
					},
				})
			}
			if ctx.InputResponse("step2") == nil {
				return ctx.RequestInput(core.InputRequests{
					"step2": core.InputRequest{
						Method: "elicitation/create",
						Params: json.RawMessage(`{"message":"Step 2: color?"}`),
					},
				})
			}
			// Both answered — handler can see step1 even though the
			// client only sent step2 in the latest round.
			var s1, s2 struct {
				Action  string         `json:"action"`
				Content map[string]any `json:"content"`
			}
			json.Unmarshal(ctx.InputResponse("step1"), &s1)
			json.Unmarshal(ctx.InputResponse("step2"), &s2)
			return core.TextResult(s1.Content["name"].(string) + " likes " + s2.Content["color"].(string)), nil
		},
	)

	c := connectMRTRClient(t, srv)

	// Round 1
	r1, err := c.Call(t.Context(), "tools/call", map[string]any{
		"name":      "test_incomplete_result_multi_round",
		"arguments": map[string]any{},
	})
	if err != nil {
		t.Fatalf("round 1: %v", err)
	}
	var m1 map[string]any
	json.Unmarshal(r1.Raw, &m1)
	if m1["resultType"] != "input_required" {
		t.Fatalf("round 1 not incomplete; raw=%s", r1.Raw)
	}
	state1 := m1["requestState"].(string)

	// Round 2: send step1 only — server must forward it into next requestState
	r2, err := c.Call(t.Context(), "tools/call", map[string]any{
		"name":      "test_incomplete_result_multi_round",
		"arguments": map[string]any{},
		"inputResponses": map[string]any{
			"step1": map[string]any{
				"action":  "accept",
				"content": map[string]any{"name": "Alice"},
			},
		},
		"requestState": state1,
	})
	if err != nil {
		t.Fatalf("round 2: %v", err)
	}
	var m2 map[string]any
	json.Unmarshal(r2.Raw, &m2)
	if m2["resultType"] != "input_required" {
		t.Fatalf("round 2 not incomplete; raw=%s", r2.Raw)
	}
	state2 := m2["requestState"].(string)
	if state2 == state1 {
		t.Errorf("round 2 requestState should differ from round 1 (carries step1 answer)")
	}

	// Round 3: send step2 only — server must combine with carried-over step1
	r3, err := c.Call(t.Context(), "tools/call", map[string]any{
		"name":      "test_incomplete_result_multi_round",
		"arguments": map[string]any{},
		"inputResponses": map[string]any{
			"step2": map[string]any{
				"action":  "accept",
				"content": map[string]any{"color": "blue"},
			},
		},
		"requestState": state2,
	})
	if err != nil {
		t.Fatalf("round 3: %v", err)
	}
	var m3 map[string]any
	json.Unmarshal(r3.Raw, &m3)
	if rt := m3["resultType"]; rt != "complete" && rt != nil {
		t.Errorf("round 3 resultType = %v, want \"complete\" (or absent); raw=%s", rt, r3.Raw)
	}
	content, ok := m3["content"].([]any)
	if !ok || len(content) == 0 {
		t.Fatalf("round 3 missing content; raw=%s", r3.Raw)
	}
	text := content[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "Alice") || !strings.Contains(text, "blue") {
		t.Errorf("round 3 text = %q, want both \"Alice\" and \"blue\"", text)
	}
}

// connectMRTRClient is a one-off helper for MRTR tests — most existing v2
// fixtures register a full tasks setup we don't need here.
func connectMRTRClient(t *testing.T, srv *Server, opts ...client.ClientOption) *client.Client {
	t.Helper()
	handler := srv.Handler(WithStreamableHTTP(true))
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)

	c := client.NewClient(ts.URL+"/mcp", core.ClientInfo{Name: "mrtr-test", Version: "0.0.1"}, opts...)
	if err := c.Connect(t.Context()); err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// Each inputResponses value answers one inputRequest with a result object
// (SEP-2322). A number, string, array or null is malformed, so tools/call
// and prompts/get reject it with -32602 before the handler runs (#1797).
func TestMRTR_NonObjectInputResponseRejected(t *testing.T) {
	srv := NewServer(core.ServerInfo{Name: "mrtr-validate-test", Version: "0.0.1"})
	var ran bool
	srv.RegisterTool(core.ToolDef{Name: "asks", InputSchema: map[string]any{"type": "object"}},
		func(ctx core.ToolContext, req core.ToolRequest) (core.ToolResponse, error) {
			ran = true
			return core.TextResult("ok"), nil
		})
	srv.RegisterPrompt(core.PromptDef{Name: "asks"},
		func(core.PromptContext, core.PromptRequest) (core.PromptResponse, error) {
			ran = true
			return core.PromptResult{}, nil
		})
	c := connectMRTRClient(t, srv)

	for _, bad := range []any{12345, "Alice", []any{1}, nil} {
		for _, method := range []string{"tools/call", "prompts/get"} {
			ran = false
			params := map[string]any{"name": "asks", "inputResponses": map[string]any{"user_name": bad}}
			if method == "tools/call" {
				params["arguments"] = map[string]any{}
			}
			_, err := c.Call(t.Context(), method, params)
			rpcErr, ok := err.(*client.RPCError)
			if !ok || rpcErr.Code != core.ErrCodeInvalidParams {
				t.Errorf("%s with user_name=%v: err = %v, want -32602", method, bad, err)
			}
			if ran {
				t.Errorf("%s with user_name=%v: handler ran", method, bad)
			}
		}
	}

	if _, err := c.Call(t.Context(), "tools/call", map[string]any{"name": "asks", "arguments": map[string]any{},
		"inputResponses": map[string]any{"user_name": map[string]any{"action": "accept"}}}); err != nil {
		t.Errorf("object inputResponse: %v", err)
	}
}
