package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/server"
)

// callStateless sends tools/call for tool over the SEP-2575 stateless wire,
// as conformance 0.2.0 does, and returns the HTTP status and every JSON-RPC
// frame in the response.
func callStateless(t *testing.T, url, tool string, meta map[string]any) (int, []map[string]any) {
	t.Helper()
	m := map[string]any{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "t", "version": "1"},
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
	for k, v := range meta {
		m[k] = v
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": tool, "arguments": map[string]any{}, "_meta": m}})
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", tool)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var frames []map[string]any
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(sc.Text()), "data:"))
		var f map[string]any
		if line != "" && json.Unmarshal([]byte(line), &f) == nil {
			frames = append(frames, f)
		}
	}
	return resp.StatusCode, frames
}

func statelessDiagnosticServer(t *testing.T) string {
	t.Helper()
	srv := server.NewServer(core.ServerInfo{Name: "diag", Version: "1"})
	registerStatelessDiagnosticTools(srv)
	ts := httptest.NewServer(srv.Handler(server.WithStreamableHTTP(true)))
	t.Cleanup(ts.Close)
	return ts.URL + "/mcp"
}

func errCode(f map[string]any) float64 {
	e, _ := f["error"].(map[string]any)
	c, _ := e["code"].(float64)
	return c
}

func TestStatelessDiagnostic_MissingCapability(t *testing.T) {
	url := statelessDiagnosticServer(t)
	status, frames := callStateless(t, url, "test_missing_capability", nil)
	if status != http.StatusBadRequest {
		t.Errorf("HTTP %d, want 400", status)
	}
	if len(frames) != 1 || errCode(frames[0]) != core.ErrCodeMissingRequiredClientCapability {
		t.Fatalf("frames = %v, want one -32021 error", frames)
	}
	data, _ := frames[0]["error"].(map[string]any)["data"].(map[string]any)
	req, _ := data["requiredCapabilities"].(map[string]any)
	if _, ok := req["sampling"]; !ok {
		t.Errorf("requiredCapabilities = %v, want it to name sampling", data["requiredCapabilities"])
	}

	_, frames = callStateless(t, url, "test_missing_capability",
		map[string]any{"io.modelcontextprotocol/clientCapabilities": map[string]any{"sampling": map[string]any{}}})
	if len(frames) != 1 || frames[0]["result"] == nil {
		t.Errorf("with sampling declared: frames = %v, want a result", frames)
	}
}

func TestStatelessDiagnostic_StreamingElicitation(t *testing.T) {
	url := statelessDiagnosticServer(t)
	_, frames := callStateless(t, url, "test_streaming_elicitation",
		map[string]any{"io.modelcontextprotocol/clientCapabilities": map[string]any{"elicitation": map[string]any{}}})
	if len(frames) == 0 {
		t.Fatal("no frames")
	}
	var sawResult bool
	for _, f := range frames {
		if m, _ := f["method"].(string); m != "" && !strings.HasPrefix(m, "notifications/") {
			t.Errorf("frame %v is a server-to-client request", f)
		}
		if f["error"] != nil {
			t.Errorf("frame %v is an error", f)
		}
		if r, _ := f["result"].(map[string]any); r != nil {
			sawResult = true
			if r["resultType"] != "input_required" {
				t.Errorf("resultType = %v, want input_required", r["resultType"])
			}
		}
	}
	if !sawResult {
		t.Errorf("frames = %v, want an InputRequiredResult", frames)
	}
}

func TestStatelessDiagnostic_LoggingTool(t *testing.T) {
	url := statelessDiagnosticServer(t)
	_, frames := callStateless(t, url, "test_logging_tool", nil)
	if len(frames) == 0 || frames[len(frames)-1]["result"] == nil {
		t.Fatalf("frames = %v, want a result", frames)
	}
	for _, f := range frames {
		if f["method"] == "notifications/message" {
			t.Errorf("got %v with no logLevel in _meta", f)
		}
	}

	for level, want := range map[string]int{"info": 1, "error": 0} {
		_, frames = callStateless(t, url, "test_logging_tool",
			map[string]any{"io.modelcontextprotocol/logLevel": level})
		got := 0
		for _, f := range frames {
			if f["method"] == "notifications/message" {
				got++
			}
		}
		if got != want {
			t.Errorf("logLevel %s: %d notifications/message, want %d; frames = %v", level, got, want, frames)
		}
	}
}

func resultText(f map[string]any) string {
	r, _ := f["result"].(map[string]any)
	c, _ := r["content"].([]any)
	if len(c) == 0 {
		return ""
	}
	first, _ := c[0].(map[string]any)
	s, _ := first["text"].(string)
	return s
}

// Each trigger toggles its scratch entry, so two calls add it and remove it.
func TestStatelessDiagnostic_TriggersToggle(t *testing.T) {
	url := statelessDiagnosticServer(t)
	for tool, scratch := range map[string]string{
		"test_trigger_tool_change":   "test_scratch_tool",
		"test_trigger_prompt_change": "test_scratch_prompt",
	} {
		for _, want := range []string{"added " + scratch, "removed " + scratch} {
			_, frames := callStateless(t, url, tool, nil)
			if len(frames) != 1 || resultText(frames[0]) != want {
				t.Errorf("%s: frames = %v, want text %q", tool, frames, want)
			}
		}
	}
}
