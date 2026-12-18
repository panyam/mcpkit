package protomcp_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/panyam/mcpkit/client"
	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/ext/protomcp"
	"github.com/panyam/mcpkit/server"
	"github.com/panyam/protokit/mcp/runtime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newPair registers defs through the adapter, serves the server over streamable HTTP, and
// connects a client with sampling and elicitation handlers.
func newPair(t *testing.T, register func(*protomcp.Server)) *client.Client {
	t.Helper()
	srv := server.NewServer(core.ServerInfo{Name: "protomcp-test", Version: "0.1.0"})
	register(protomcp.New(srv))
	ts := httptest.NewServer(srv.Handler(server.WithStreamableHTTP(true)))
	t.Cleanup(ts.Close)
	c := client.NewClient(ts.URL+"/mcp", core.ClientInfo{Name: "test", Version: "1.0"},
		client.WithSamplingHandler(func(_ context.Context, req core.CreateMessageRequest) (core.CreateMessageResult, error) {
			return core.CreateMessageResult{Role: "assistant", Model: "m", Content: core.Content{Type: "text", Text: "sampled: " + req.SystemPrompt}}, nil
		}),
		client.WithElicitationHandler(func(_ context.Context, req core.ElicitationRequest) (core.ElicitationResult, error) {
			return core.ElicitationResult{Action: "accept", Content: map[string]any{"ok": req.Message}}, nil
		}),
	)
	require.NoError(t, c.Connect(t.Context()))
	t.Cleanup(func() { c.Close() })
	return c
}

func TestToolListsAndCalls(t *testing.T) {
	c := newPair(t, func(s *protomcp.Server) {
		require.NoError(t, runtime.AddTools(s, runtime.Tool{
			Name:         "echo",
			Description:  "Echo the arguments",
			InputSchema:  json.RawMessage(`{"type":"object","properties":{"x":{"type":"string"}}}`),
			OutputSchema: json.RawMessage(`{"type":"object","properties":{"x":{"type":"string"}}}`),
			Handler: func(_ context.Context, args json.RawMessage) (runtime.ToolResult, error) {
				var v map[string]any
				_ = json.Unmarshal(args, &v)
				return runtime.ToolResult{Content: []runtime.Content{{Type: "text", Text: string(args)}}, StructuredContent: v}, nil
			},
		}, runtime.Tool{
			Name:        "fail",
			InputSchema: json.RawMessage(`{"type":"object"}`),
			Handler: func(context.Context, json.RawMessage) (runtime.ToolResult, error) {
				return runtime.ErrorResult("nope"), nil
			},
		}))
	})

	tools, err := c.ListTools(t.Context())
	require.NoError(t, err)
	require.Len(t, tools, 2)
	assert.Equal(t, "echo", tools[0].Name)
	assert.Equal(t, "Echo the arguments", tools[0].Description)
	assert.NotNil(t, tools[0].OutputSchema)
	assert.Nil(t, tools[1].OutputSchema)

	res, err := c.ToolCallFull(t.Context(), "echo", map[string]any{"x": "hi"})
	require.NoError(t, err)
	assert.False(t, res.IsError)
	assert.JSONEq(t, `{"x":"hi"}`, res.Content[0].Text)
	assert.Equal(t, map[string]any{"x": "hi"}, res.StructuredContent)

	res, err = c.ToolCallFull(t.Context(), "fail", map[string]any{})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.Equal(t, "nope", res.Content[0].Text)
}

// TestToolSession checks that a tool handler reaches sampling, elicitation and progress
// through the runtime, and the mcpkit context through ToolContext.
func TestToolSession(t *testing.T) {
	c := newPair(t, func(s *protomcp.Server) {
		require.NoError(t, s.AddTool(runtime.Tool{
			Name:        "session",
			InputSchema: json.RawMessage(`{"type":"object"}`),
			Handler: func(ctx context.Context, _ json.RawMessage) (runtime.ToolResult, error) {
				if _, ok := protomcp.ToolContext(ctx); !ok {
					return runtime.ErrorResult("no ToolContext"), nil
				}
				if err := runtime.ReportProgress(ctx, 1, 2, "half"); err != nil {
					return runtime.ErrorResult(err.Error()), nil
				}
				sampled, err := runtime.Sample(ctx, runtime.SamplingRequest{
					SystemPrompt:     "critic",
					MaxTokens:        10,
					Messages:         []runtime.SamplingMessage{{Role: "user", Content: runtime.Content{Type: "text", Text: "hi"}}},
					ModelPreferences: &runtime.ModelPreferences{SpeedPriority: runtime.Float64(0.5)},
				})
				if err != nil {
					return runtime.ErrorResult(err.Error()), nil
				}
				elicited, err := runtime.Elicit(ctx, runtime.ElicitRequest{Message: "sure?", RequestedSchema: json.RawMessage(`{"type":"object","properties":{"ok":{"type":"string"}}}`)})
				if err != nil {
					return runtime.ErrorResult(err.Error()), nil
				}
				return runtime.TextResult(sampled.Content.Text + " / " + elicited.Action + " " + elicited.Content["ok"].(string)), nil
			},
		}))
	})

	var mu sync.Mutex
	var progress []float64
	res, err := c.ToolCallWith(t.Context(), "session", map[string]any{}, client.WithProgress(func(n core.ProgressNotification) {
		mu.Lock()
		defer mu.Unlock()
		progress = append(progress, n.Progress)
	}))
	require.NoError(t, err)
	require.False(t, res.IsError, res.Content)
	assert.Equal(t, "sampled: critic / accept sure?", res.Content[0].Text)
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []float64{1}, progress)
}

func TestResourcesPromptsAndCompletion(t *testing.T) {
	c := newPair(t, func(s *protomcp.Server) {
		require.NoError(t, s.AddResource(runtime.Resource{
			URI: "config://app", Name: "App", Description: "settings", MimeType: "text/plain",
			Handler: func(ctx context.Context, uri string) (runtime.ResourceResult, error) {
				_, ok := protomcp.BaseContext(ctx)
				return runtime.ResourceResult{Contents: []runtime.ResourceContent{{URI: uri, MimeType: "text/plain", Text: map[bool]string{true: "base", false: "none"}[ok]}}}, nil
			},
		}))
		require.NoError(t, s.AddResourceTemplate(runtime.ResourceTemplate{
			URITemplate: "book://{id}", Name: "Book", Description: "a book", MimeType: "text/plain",
			Handler: func(_ context.Context, uri string, params map[string]string) (runtime.ResourceResult, error) {
				return runtime.ResourceResult{Contents: []runtime.ResourceContent{{URI: uri, Text: "book " + params["id"]}}}, nil
			},
		}))
		require.NoError(t, runtime.AddPrompts(s, runtime.Prompt{
			Name: "greet", Description: "Greet someone",
			Arguments: []runtime.PromptArgument{{Name: "who", Description: "the name", Required: true}},
			Handler: func(_ context.Context, args map[string]any) (runtime.PromptResult, error) {
				return runtime.PromptResult{Messages: []runtime.PromptMessage{{Role: "user", Content: runtime.Content{Type: "text", Text: "hello " + args["who"].(string)}}}}, nil
			},
		}))
		require.NoError(t, runtime.AddCompletions(s, "test", runtime.Completion{
			RefType: "ref/prompt", RefName: "greet",
			Handler: func(_ context.Context, ref runtime.CompletionRef, arg runtime.CompletionArgument) (runtime.CompletionResult, error) {
				return runtime.CompletionResult{Values: []string{ref.Name + ":" + arg.Name + ":" + arg.Value}, Total: 1}, nil
			},
		}))
	})

	text, err := c.ReadResource(t.Context(), "config://app")
	require.NoError(t, err)
	assert.Equal(t, "base", text)

	text, err = c.ReadResource(t.Context(), "book://7")
	require.NoError(t, err)
	assert.Equal(t, "book 7", text)

	templates, err := c.ListResourceTemplates(t.Context())
	require.NoError(t, err)
	require.Len(t, templates, 1)
	assert.Equal(t, "a book", templates[0].Description)

	prompts, err := c.ListPrompts(t.Context())
	require.NoError(t, err)
	require.Len(t, prompts, 1)
	assert.Equal(t, []core.PromptArgument{{Name: "who", Description: "the name", Required: true}}, prompts[0].Arguments)

	got, err := c.GetPromptWith(t.Context(), "greet", map[string]any{"who": "ada"})
	require.NoError(t, err)
	assert.Equal(t, "hello ada", got.Messages[0].Content.Text)

	raw, err := c.Call(t.Context(), "completion/complete", map[string]any{
		"ref":      map[string]any{"type": "ref/prompt", "name": "greet"},
		"argument": map[string]any{"name": "who", "value": "a"},
	})
	require.NoError(t, err)
	var completion struct {
		Completion core.CompletionResult `json:"completion"`
	}
	require.NoError(t, json.Unmarshal(raw.Raw, &completion))
	assert.Equal(t, []string{"greet:who:a"}, completion.Completion.Values)
}

// TestToolHintsReachTheClient checks that runtime.ToolAnnotations reach tools/list as the
// spec's hint keys, and that an unset hint stays absent.
func TestToolHintsReachTheClient(t *testing.T) {
	yes, no := true, false
	c := newPair(t, func(s *protomcp.Server) {
		require.NoError(t, runtime.AddTools(s, runtime.Tool{
			Name:        "lookup",
			InputSchema: json.RawMessage(`{"type":"object"}`),
			Annotations: &runtime.ToolAnnotations{ReadOnlyHint: &yes, OpenWorldHint: &no},
			Handler: func(context.Context, json.RawMessage) (runtime.ToolResult, error) {
				return runtime.TextResult("ok"), nil
			},
		}, runtime.Tool{
			Name:        "plain",
			InputSchema: json.RawMessage(`{"type":"object"}`),
			Handler: func(context.Context, json.RawMessage) (runtime.ToolResult, error) {
				return runtime.TextResult("ok"), nil
			},
		}))
	})
	tools, err := c.ListTools(t.Context())
	require.NoError(t, err)
	require.Len(t, tools, 2)
	assert.Equal(t, map[string]any{"readOnlyHint": true, "openWorldHint": false}, tools[0].Annotations)
	assert.Empty(t, tools[1].Annotations)
}

// TestStrictProfileReachesTheClient registers a generated-style tool with a strict profile and
// checks the profile's _meta key on tools/list.
func TestStrictProfileReachesTheClient(t *testing.T) {
	c := newPair(t, func(s *protomcp.Server) {
		require.NoError(t, s.AddTool(runtime.Tool{
			Name:        "tagged",
			InputSchema: json.RawMessage(`{"type":"object"}`),
			Meta:        map[string]any{runtime.ProfileMetaKey: runtime.Anthropic.Name},
			Handler: func(context.Context, json.RawMessage) (runtime.ToolResult, error) {
				return runtime.TextResult("ok"), nil
			},
		}))
	})
	tools, err := c.ListTools(t.Context())
	require.NoError(t, err)
	require.Len(t, tools, 1)
	require.NotNil(t, tools[0].Meta)
	assert.Equal(t, "anthropic-strict", tools[0].Meta.Extra[runtime.ProfileMetaKey])
}

// TestToolsNeedingSessionFeaturesRegister checks that protokit's registration check accepts
// this adapter for tools that elicit or sample, and refuses a feature it doesn't know.
func TestToolsNeedingSessionFeaturesRegister(t *testing.T) {
	adapter := protomcp.New(server.NewServer(core.ServerInfo{Name: "t", Version: "1"}))
	require.NoError(t, runtime.AddTools(adapter, runtime.Tool{
		Name:        "review",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Needs:       []runtime.Feature{runtime.FeatureElicitation, runtime.FeatureSampling},
		Handler: func(context.Context, json.RawMessage) (runtime.ToolResult, error) {
			return runtime.ToolResult{}, nil
		},
	}))
	assert.False(t, adapter.Supports(runtime.Feature("telepathy")))
}
