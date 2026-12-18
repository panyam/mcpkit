package main

import (
	"encoding/json"

	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/server"
)

// registerStatelessDiagnosticTools adds the tools conformance 0.2.0's
// server-stateless scenario calls to exercise SEP-2575 rules (#1797). Without
// them it grades those checks "not testable", which counts as a failure.
func registerStatelessDiagnosticTools(srv *server.Server) {
	// Needs sampling. A request that doesn't declare it gets -32021 and HTTP
	// 400 on the stateless wire, naming sampling in requiredCapabilities.
	srv.Register(core.TextTool[emptyInput]("test_missing_capability",
		"Requires the sampling client capability (SEP-2575 diagnostic)",
		func(ctx core.ToolContext, _ emptyInput) (string, error) {
			if caps := ctx.ClientCaps(); caps == nil || caps.Sampling == nil {
				return "", &core.MissingCapabilityError{
					Required: core.ClientCapabilities{Sampling: &struct{}{}},
					Message:  "test_missing_capability needs the sampling capability",
				}
			}
			return "sampling declared", nil
		},
	))

	// Asks for input over MRTR. The response stream may carry the
	// InputRequiredResult and notifications, never a server-to-client request.
	srv.Register(core.TypedTool[emptyInput, core.ToolResponse]("test_streaming_elicitation",
		"Asks for the user's name through an InputRequiredResult (SEP-2575 diagnostic)",
		func(ctx core.ToolContext, _ emptyInput) (core.ToolResponse, error) {
			if ctx.HasInputResponses() {
				return core.TextResult("elicitation answered"), nil
			}
			return ctx.RequestInput(core.InputRequests{
				"user_name": core.NewElicitationInputRequest(core.ElicitationRequest{
					Message:         "What is your name?",
					RequestedSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}`),
				}),
			})
		},
	))

	// Logs at info. A request with logLevel info or lower in its _meta gets one
	// notifications/message, and a request with none gets nothing (#1799).
	srv.Register(core.TextTool[emptyInput]("test_logging_tool",
		"Emits an info log (SEP-2575 diagnostic)",
		func(ctx core.ToolContext, _ emptyInput) (string, error) {
			ctx.EmitLog(core.LogInfo, "test", "test_logging_tool ran")
			return "logged", nil
		},
	))

	// Each call adds a scratch tool, or removes it if present, so the tool
	// list changes and the Registry broadcasts tools/list_changed to every
	// listen stream that asked for it.
	srv.Register(core.TextTool[emptyInput]("test_trigger_tool_change",
		"Adds or removes a scratch tool to fire tools/list_changed (SEP-2575 diagnostic)",
		func(ctx core.ToolContext, _ emptyInput) (string, error) {
			const name = "test_scratch_tool"
			if srv.Registry().RemoveTool(name) {
				return "removed " + name, nil
			}
			err := srv.Registry().AddTool(core.ToolDef{Name: name, Description: "Scratch tool for list_changed tests",
				InputSchema: map[string]any{"type": "object"}},
				func(core.ToolContext, core.ToolRequest) (core.ToolResponse, error) {
					return core.TextResult("scratch"), nil
				})
			return "added " + name, err
		},
	))

	// The same for prompts and prompts/list_changed.
	srv.Register(core.TextTool[emptyInput]("test_trigger_prompt_change",
		"Adds or removes a scratch prompt to fire prompts/list_changed (SEP-2575 diagnostic)",
		func(ctx core.ToolContext, _ emptyInput) (string, error) {
			const name = "test_scratch_prompt"
			if srv.Registry().RemovePrompt(name) {
				return "removed " + name, nil
			}
			err := srv.Registry().AddPrompt(core.PromptDef{Name: name, Description: "Scratch prompt for list_changed tests"},
				func(core.PromptContext, core.PromptRequest) (core.PromptResponse, error) {
					return core.PromptResult{Messages: []core.PromptMessage{{Role: "user", Content: core.Content{Type: "text", Text: "scratch"}}}}, nil
				})
			return "added " + name, err
		},
	))
}
