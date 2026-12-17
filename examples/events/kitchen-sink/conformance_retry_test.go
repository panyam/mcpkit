package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/panyam/mcpkit/experimental/ext/events"
	"github.com/panyam/mcpkit/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// events-webhook-delivery grades retries-bounded by setting small caps for one
// callback, answering 503 every time, and reading the status op once the
// retries stop. Each cap is exercised alone.
func TestConformanceEvents_WebhookRetryControlCapsOneCallback(t *testing.T) {
	// One channel per callback path. Both subscriptions stay live, so the
	// second case's event also reaches the first callback.
	type attempt struct {
		id string
		at time.Time
	}
	paths := map[string]chan attempt{"/retry-attempts": make(chan attempt, 64), "/retry-elapsed": make(chan attempt, 64)}
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		if events.AnswerVerificationChallenge(w, body) {
			return
		}
		var e struct {
			EventID string `json:"eventId"`
		}
		if ch, ok := paths[req.URL.Path]; ok && json.Unmarshal(body, &e) == nil && e.EventID != "" {
			ch <- attempt{id: req.Header.Get("webhook-id"), at: time.Now()}
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(receiver.Close)

	w := buildServer(":0", nil, true)
	ts := httptest.NewServer(w.srv.Handler(server.WithStreamableHTTP(true)))
	t.Cleanup(ts.Close)
	c := newTestClient(t, ts)
	_, err := c.ToolCall(t.Context(), "events_conformance_allow_callback_origin", map[string]any{"origin": receiver.URL})
	require.NoError(t, err)

	cases := []struct {
		reason              string
		maxAttempts         int
		maxElapsedMs, gapMs float64
		wantAttempts        int
	}{
		{"attempts", 3, 5000, 100, 3},
		// Attempts at about 0, 100, 200 and 300ms. A fifth would start at 400.
		{"elapsed", 20, 350, 100, 4},
	}
	for _, tc := range cases {
		url := receiver.URL + "/retry-" + tc.reason
		got := paths["/retry-"+tc.reason]
		text, err := c.ToolCall(t.Context(), "events_conformance_webhook_retry", map[string]any{
			"op": "configure", "url": url,
			"maxAttempts": tc.maxAttempts, "maxElapsedMs": tc.maxElapsedMs, "retryGapMs": tc.gapMs,
		})
		require.NoError(t, err)
		require.Equal(t, "ok", text)
		subscribeForID(t, c, url, 60_000)
		require.NoError(t, w.alertYield(t.Context(), AlertData{Severity: "P3", Service: "conformance", Message: tc.reason}))

		var first attempt
		select {
		case first = <-got:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: no delivery arrived", tc.reason)
		}
		var status map[string]any
		require.Eventually(t, func() bool {
			text, err := c.ToolCall(t.Context(), "events_conformance_webhook_retry", map[string]any{
				"op": "status", "url": url, "webhookId": first.id,
			})
			if err != nil || json.Unmarshal([]byte(text), &status) != nil {
				return false
			}
			return status["state"] == "exhausted"
		}, 5*time.Second, 20*time.Millisecond, "%s: never exhausted", tc.reason)
		assert.Equal(t, tc.reason, status["reason"])
		assert.EqualValues(t, tc.wantAttempts, status["attempts"])

		// Nothing more arrives after exhaustion.
		time.Sleep(3 * time.Duration(tc.gapMs) * time.Millisecond)
		n := 1
		for drained := false; !drained; {
			select {
			case a := <-got:
				assert.Equal(t, first.id, a.id, "%s: one message only", tc.reason)
				n++
			default:
				drained = true
			}
		}
		assert.Equal(t, tc.wantAttempts, n, tc.reason)

		text, err = c.ToolCall(t.Context(), "events_conformance_webhook_retry", map[string]any{"op": "clear", "url": url})
		require.NoError(t, err)
		require.Equal(t, "ok", text)
		text, err = c.ToolCall(t.Context(), "events_conformance_webhook_retry", map[string]any{
			"op": "status", "url": url, "webhookId": first.id,
		})
		require.NoError(t, err)
		assert.JSONEq(t, `{"state":"pending"}`, text)
	}
}

func TestConformanceEvents_WebhookRetryControlRejectsBadArgs(t *testing.T) {
	c := newConformanceTestClient(t)
	for name, args := range map[string]map[string]any{
		"no url":        {"op": "clear"},
		"unknown op":    {"op": "nope", "url": "https://x.invalid/a"},
		"zero attempts": {"op": "configure", "url": "https://x.invalid/a", "maxAttempts": 0, "maxElapsedMs": 10, "retryGapMs": 1},
		"missing gap":   {"op": "configure", "url": "https://x.invalid/a", "maxAttempts": 2, "maxElapsedMs": 10},
		"status no id":  {"op": "status", "url": "https://x.invalid/a"},
	} {
		res, err := c.ToolCallFull(t.Context(), "events_conformance_webhook_retry", args)
		if err != nil {
			continue // input-schema validation refused it before the handler
		}
		assert.True(t, res.IsError, name)
	}
}
