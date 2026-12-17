package main

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/experimental/ext/events"
	"github.com/panyam/mcpkit/server"
)

// retryControl backs events_conformance_webhook_retry. The SEP says servers
// SHOULD cap both the attempt count and the elapsed retry window. With the
// library defaults a capped run takes seconds, and the cap itself is never
// visible on the wire. So the harness sets small limits for one callback URL,
// answers 503 every time, and watches the retries stop.
//
// Both halves go through public library API. WithWebhookRetryPolicyFunc reads
// the per-URL policy, and WithWebhookOnDeliveryAbandoned records which cap
// ended each message. A URL with no override gets the registry's own policy.
type retryControl struct {
	mu       sync.Mutex
	policies map[string]events.WebhookRetryPolicy
	// terminal is keyed by callback URL, then by webhook-id. Only the status
	// op reads it.
	terminal map[string]map[string]events.DeliveryAbandoned
}

func newRetryControl() *retryControl {
	return &retryControl{
		policies: map[string]events.WebhookRetryPolicy{},
		terminal: map[string]map[string]events.DeliveryAbandoned{},
	}
}

func (c *retryControl) webhookOptions() []events.WebhookOption {
	return []events.WebhookOption{
		events.WithWebhookRetryPolicyFunc(c.policyFor),
		events.WithWebhookOnDeliveryAbandoned(c.record),
	}
}

// policyFor answers the zero policy for a URL with no override, and the
// registry then applies its own.
func (c *retryControl) policyFor(t events.WebhookTarget) events.WebhookRetryPolicy {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.policies[t.URL]
}

func (c *retryControl) record(a events.DeliveryAbandoned) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.policies[a.Target.URL]; !ok {
		return
	}
	byID := c.terminal[a.Target.URL]
	if byID == nil {
		byID = map[string]events.DeliveryAbandoned{}
		c.terminal[a.Target.URL] = byID
	}
	byID[a.WebhookID] = a
}

type retryArgs struct {
	Op           string   `json:"op"`
	URL          string   `json:"url"`
	MaxAttempts  *int     `json:"maxAttempts"`
	MaxElapsedMs *float64 `json:"maxElapsedMs"`
	RetryGapMs   *float64 `json:"retryGapMs"`
	WebhookID    string   `json:"webhookId"`
}

func registerRetryControl(srv *server.Server, c *retryControl) {
	srv.RegisterTool(core.ToolDef{
		Name: "events_conformance_webhook_retry",
		Description: "Conformance control: set accelerated retry caps for one callback URL (op configure: maxAttempts, maxElapsedMs, retryGapMs), " +
			"read whether one message has been abandoned (op status: webhookId), or drop the override (op clear).",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"op":           map[string]any{"type": "string", "enum": []any{"configure", "status", "clear"}},
				"url":          map[string]any{"type": "string", "description": "Callback URL the override applies to."},
				"maxAttempts":  map[string]any{"type": "integer", "minimum": 1, "description": "Attempts per message, the first one included."},
				"maxElapsedMs": map[string]any{"type": "number", "exclusiveMinimum": 0, "description": "Retry window from the first attempt."},
				"retryGapMs":   map[string]any{"type": "number", "exclusiveMinimum": 0, "description": "Fixed wait between attempts."},
				"webhookId":    map[string]any{"type": "string", "description": "The message's webhook-id header, for op status."},
			},
			"required":             []any{"op", "url"},
			"additionalProperties": false,
		},
	}, func(ctx core.ToolContext, req core.ToolRequest) (core.ToolResponse, error) {
		var a retryArgs
		if err := json.Unmarshal(req.Arguments, &a); err != nil {
			return core.ErrorResult("arguments: " + err.Error()), nil
		}
		if a.URL == "" {
			return core.ErrorResult("url is required"), nil
		}
		switch a.Op {
		case "configure":
			if a.MaxAttempts == nil || *a.MaxAttempts < 1 ||
				a.MaxElapsedMs == nil || *a.MaxElapsedMs <= 0 ||
				a.RetryGapMs == nil || *a.RetryGapMs <= 0 {
				return core.ErrorResult("configure needs maxAttempts >= 1, and maxElapsedMs and retryGapMs > 0"), nil
			}
			gap := msDuration(*a.RetryGapMs)
			c.mu.Lock()
			c.policies[a.URL] = events.WebhookRetryPolicy{
				MaxAttempts:    *a.MaxAttempts,
				MaxElapsed:     msDuration(*a.MaxElapsedMs),
				InitialBackoff: gap,
				MaxBackoff:     gap,
			}
			delete(c.terminal, a.URL)
			c.mu.Unlock()
			return core.TextResult("ok"), nil
		case "status":
			return c.status(a)
		case "clear":
			c.mu.Lock()
			delete(c.policies, a.URL)
			delete(c.terminal, a.URL)
			c.mu.Unlock()
			return core.TextResult("ok"), nil
		}
		return core.ErrorResult("op must be configure, status or clear"), nil
	})
}

// status answers {state:"pending"} until the hook has recorded the message.
// It is the only reader of terminal, so dropping the op later drops the map.
func (c *retryControl) status(a retryArgs) (core.ToolResponse, error) {
	if a.WebhookID == "" {
		return core.ErrorResult("status needs webhookId"), nil
	}
	c.mu.Lock()
	got, ok := c.terminal[a.URL][a.WebhookID]
	c.mu.Unlock()
	out := map[string]any{"state": "pending"}
	if ok {
		out = map[string]any{"state": "exhausted", "reason": string(got.Reason), "attempts": got.Attempts}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return core.ErrorResult(err.Error()), nil
	}
	return core.TextResult(string(b)), nil
}

func msDuration(ms float64) time.Duration {
	return time.Duration(ms * float64(time.Millisecond))
}
