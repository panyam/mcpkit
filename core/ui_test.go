package core

import (
	"context"
	"encoding/json"
	"testing"
)

// TestToolDefMetaSerialization verifies that ToolDef serializes the _meta field
// correctly: present when Meta is set (with nested ui object), absent when Meta
// is nil. This ensures tools/list responses carry UI metadata only when configured.
func TestToolDefMetaSerialization(t *testing.T) {
	t.Run("with meta", func(t *testing.T) {
		td := ToolDef{
			Name:        "build_deck",
			Description: "Build a slide deck",
			InputSchema: map[string]any{"type": "object"},
			Meta: &ToolMeta{
				UI: &UIMetadata{
					ResourceUri: "ui://decks/demo/view",
				},
			},
		}

		data, err := json.Marshal(td)
		if err != nil {
			t.Fatal(err)
		}

		// Verify _meta.ui.resourceUri is present in JSON
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		if _, ok := raw["_meta"]; !ok {
			t.Fatal("expected _meta key in JSON output")
		}

		// Round-trip
		var got ToolDef
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got.Meta == nil || got.Meta.UI == nil {
			t.Fatal("Meta or Meta.UI is nil after round-trip")
		}
		if got.Meta.UI.ResourceUri != "ui://decks/demo/view" {
			t.Errorf("ResourceUri = %q, want %q", got.Meta.UI.ResourceUri, "ui://decks/demo/view")
		}
	})

	t.Run("nil meta omitted", func(t *testing.T) {
		td := ToolDef{
			Name:        "simple_tool",
			Description: "No UI",
			InputSchema: map[string]any{"type": "object"},
		}

		data, err := json.Marshal(td)
		if err != nil {
			t.Fatal(err)
		}

		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		if _, ok := raw["_meta"]; ok {
			t.Errorf("_meta key should be absent when Meta is nil, got %s", raw["_meta"])
		}
	})
}

// TestToolMetaDualResourceURI verifies the spec/SDK compat behavior added
// for ext-apps parity (issue 538): when UI.ResourceUri is set, the wire
// JSON carries the value under BOTH _meta.ui.resourceUri (nested) and
// _meta["ui/resourceUri"] (flat). Mirrors upstream @modelcontextprotocol/
// ext-apps's registerAppTool helper.
func TestToolMetaDualResourceURI(t *testing.T) {
	t.Run("marshal emits both keys", func(t *testing.T) {
		m := ToolMeta{UI: &UIMetadata{ResourceUri: "ui://x/y"}}
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		if _, ok := raw["ui"]; !ok {
			t.Errorf("expected nested 'ui' key in %s", data)
		}
		if _, ok := raw["ui/resourceUri"]; !ok {
			t.Errorf("expected flat 'ui/resourceUri' key in %s", data)
		}
		var flat string
		if err := json.Unmarshal(raw["ui/resourceUri"], &flat); err != nil {
			t.Fatal(err)
		}
		if flat != "ui://x/y" {
			t.Errorf("flat key = %q, want %q", flat, "ui://x/y")
		}
	})

	t.Run("marshal omits flat key when ResourceUri empty", func(t *testing.T) {
		// UI metadata without a ResourceUri (e.g., only Visibility) shouldn't
		// emit the flat fallback key — there's nothing to fall back to.
		m := ToolMeta{UI: &UIMetadata{Visibility: []UIVisibility{UIVisibilityModel}}}
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		if _, ok := raw["ui/resourceUri"]; ok {
			t.Errorf("flat key should be absent when ResourceUri is empty, got %s", data)
		}
	})

	t.Run("unmarshal nested form", func(t *testing.T) {
		data := []byte(`{"ui":{"resourceUri":"ui://a/b"}}`)
		var m ToolMeta
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		if m.UI == nil || m.UI.ResourceUri != "ui://a/b" {
			t.Errorf("UI.ResourceUri = %v, want %q", m.UI, "ui://a/b")
		}
	})

	t.Run("unmarshal flat form only", func(t *testing.T) {
		// Older clients that emit only the flat fallback key — mcpkit should
		// still recover the ResourceUri so tool handlers see it the same way.
		data := []byte(`{"ui/resourceUri":"ui://a/b"}`)
		var m ToolMeta
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		if m.UI == nil || m.UI.ResourceUri != "ui://a/b" {
			t.Errorf("UI.ResourceUri = %v, want %q from flat-only input", m.UI, "ui://a/b")
		}
	})

	t.Run("unmarshal both forms agreeing", func(t *testing.T) {
		data := []byte(`{"ui":{"resourceUri":"ui://a/b"},"ui/resourceUri":"ui://a/b"}`)
		var m ToolMeta
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		if m.UI == nil || m.UI.ResourceUri != "ui://a/b" {
			t.Errorf("UI.ResourceUri = %v, want %q", m.UI, "ui://a/b")
		}
	})

	t.Run("unmarshal disagreement: nested wins", func(t *testing.T) {
		// Contract per ToolMeta.UnmarshalJSON godoc — nested form is the
		// more complete one, so when both keys are present and disagree the
		// nested wins. Other UI fields would only travel under the nested
		// form anyway.
		data := []byte(`{"ui":{"resourceUri":"ui://nested"},"ui/resourceUri":"ui://flat"}`)
		var m ToolMeta
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		if m.UI.ResourceUri != "ui://nested" {
			t.Errorf("UI.ResourceUri = %q, want nested 'ui://nested' to win", m.UI.ResourceUri)
		}
	})

	t.Run("round trip preserves value", func(t *testing.T) {
		orig := ToolMeta{UI: &UIMetadata{
			ResourceUri: "ui://round/trip",
			Visibility:  []UIVisibility{UIVisibilityModel, UIVisibilityApp},
		}}
		data, err := json.Marshal(orig)
		if err != nil {
			t.Fatal(err)
		}
		var got ToolMeta
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got.UI.ResourceUri != orig.UI.ResourceUri {
			t.Errorf("ResourceUri mismatch: %q vs %q", got.UI.ResourceUri, orig.UI.ResourceUri)
		}
		if len(got.UI.Visibility) != len(orig.UI.Visibility) {
			t.Errorf("Visibility len mismatch: %v vs %v", got.UI.Visibility, orig.UI.Visibility)
		}
	})
}

// TestResourceReadContentMetaSerialization verifies that ResourceReadContent
// serializes the _meta field correctly. Per the MCP Apps spec, per-content _meta
// takes precedence over resource-level metadata from resources/list.
func TestResourceReadContentMetaSerialization(t *testing.T) {
	t.Run("with meta", func(t *testing.T) {
		rc := ResourceReadContent{
			URI:      "ui://decks/demo/view",
			MimeType: AppMIMEType,
			Text:     "<html>hello</html>",
			Meta: &ResourceContentMeta{
				UI: &UIMetadata{
					ResourceUri: "ui://decks/demo/view",
					Visibility:  []UIVisibility{UIVisibilityModel, UIVisibilityApp},
				},
			},
		}

		data, err := json.Marshal(rc)
		if err != nil {
			t.Fatal(err)
		}

		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		if _, ok := raw["_meta"]; !ok {
			t.Fatal("expected _meta key in JSON output")
		}

		// Round-trip
		var got ResourceReadContent
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got.Meta == nil || got.Meta.UI == nil {
			t.Fatal("Meta or Meta.UI is nil after round-trip")
		}
		if len(got.Meta.UI.Visibility) != 2 {
			t.Errorf("Visibility length = %d, want 2", len(got.Meta.UI.Visibility))
		}
	})

	t.Run("nil meta omitted", func(t *testing.T) {
		rc := ResourceReadContent{
			URI:      "file:///readme.md",
			MimeType: "text/plain",
			Text:     "hello",
		}

		data, err := json.Marshal(rc)
		if err != nil {
			t.Fatal(err)
		}

		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		if _, ok := raw["_meta"]; ok {
			t.Errorf("_meta key should be absent when Meta is nil, got %s", raw["_meta"])
		}
	})
}

// TestUIMetadataJSONRoundTrip verifies that a fully-populated UIMetadata struct
// survives JSON marshal/unmarshal with all fields intact. This covers the complete
// wire format as specified in the MCP Apps extension (io.modelcontextprotocol/ui).
func TestUIMetadataJSONRoundTrip(t *testing.T) {
	border := true
	original := UIMetadata{
		ResourceUri: "ui://myapp/main",
		Visibility:  []UIVisibility{UIVisibilityModel, UIVisibilityApp},
		CSP: &UICSPConfig{
			ConnectDomains:  []string{"api.example.com"},
			ResourceDomains: []string{"cdn.example.com"},
			FrameDomains:    []string{"embed.example.com"},
			BaseUriDomains:  []string{"example.com"},
		},
		Permissions: &UIPermissions{
			Camera:     &struct{}{},
			Microphone: &struct{}{},
		},
		PrefersBorder: &border,
		Domain:        "myapp",
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}

	var got UIMetadata
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}

	if got.ResourceUri != original.ResourceUri {
		t.Errorf("ResourceUri = %q, want %q", got.ResourceUri, original.ResourceUri)
	}
	if len(got.Visibility) != 2 {
		t.Errorf("Visibility length = %d, want 2", len(got.Visibility))
	}
	if got.CSP == nil {
		t.Fatal("CSP is nil")
	}
	if len(got.CSP.ConnectDomains) != 1 || got.CSP.ConnectDomains[0] != "api.example.com" {
		t.Errorf("CSP.ConnectDomains = %v, want [api.example.com]", got.CSP.ConnectDomains)
	}
	if len(got.CSP.ResourceDomains) != 1 || got.CSP.ResourceDomains[0] != "cdn.example.com" {
		t.Errorf("CSP.ResourceDomains = %v, want [cdn.example.com]", got.CSP.ResourceDomains)
	}
	if len(got.CSP.FrameDomains) != 1 || got.CSP.FrameDomains[0] != "embed.example.com" {
		t.Errorf("CSP.FrameDomains = %v, want [embed.example.com]", got.CSP.FrameDomains)
	}
	if len(got.CSP.BaseUriDomains) != 1 || got.CSP.BaseUriDomains[0] != "example.com" {
		t.Errorf("CSP.BaseUriDomains = %v, want [example.com]", got.CSP.BaseUriDomains)
	}
	if got.Permissions == nil {
		t.Fatal("Permissions is nil after round-trip")
	}
	if got.Permissions.Camera == nil || got.Permissions.Microphone == nil {
		t.Errorf("Permissions: Camera or Microphone is nil, got %+v", got.Permissions)
	}
	if got.Permissions.Geolocation != nil || got.Permissions.ClipboardWrite != nil {
		t.Errorf("Permissions: Geolocation/ClipboardWrite should be nil, got %+v", got.Permissions)
	}
	if got.PrefersBorder == nil || *got.PrefersBorder != true {
		t.Errorf("PrefersBorder = %v, want true", got.PrefersBorder)
	}
	if got.Domain != "myapp" {
		t.Errorf("Domain = %q, want %q", got.Domain, "myapp")
	}
}

// TestUIPermissionsWireShape pins the wire shape of permissions to the
// upstream MCP Apps spec form: a JSON object with per-permission keys whose
// values are empty objects (placeholders for future per-permission options).
//
// Pre-fix, mcpkit emitted permissions as a JSON array of strings
// (`["microphone", "clipboardWrite"]`). basic-host's app-bridge.ts reads
// `permissions.microphone` etc. as property lookups on an object, so the
// array form produced empty `<iframe allow=>` attributes and silently
// blocked browser-policy capabilities. This test guards the new shape.
func TestUIPermissionsWireShape(t *testing.T) {
	p := UIPermissions{
		Microphone:     &struct{}{},
		ClipboardWrite: &struct{}{},
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	want := `{"microphone":{},"clipboardWrite":{}}`
	if got != want {
		t.Errorf("UIPermissions wire shape = %s, want %s", got, want)
	}
}

// TestUIMetadataOmitEmpty verifies that zero-value and nil fields in UIMetadata
// are omitted from JSON output. This ensures clean wire format — tools without
// CSP, permissions, or border preferences don't emit empty arrays or null values.
func TestUIMetadataOmitEmpty(t *testing.T) {
	meta := UIMetadata{
		ResourceUri: "ui://minimal",
	}

	data, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}

	// Only resourceUri should be present
	if _, ok := raw["resourceUri"]; !ok {
		t.Error("resourceUri should be present")
	}
	for _, key := range []string{"visibility", "csp", "permissions", "prefersBorder", "domain", "supportedDisplayModes"} {
		if _, ok := raw[key]; ok {
			t.Errorf("key %q should be omitted for zero value, got %s", key, raw[key])
		}
	}
}

// TestUICSPConfigSerialization verifies that UICSPConfig correctly serializes
// all four domain lists (connect, resource, frame, baseUri) and round-trips
// through JSON. Hosts use these declarations to construct Content-Security-Policy
// headers for MCP App iframes.
func TestUICSPConfigSerialization(t *testing.T) {
	csp := UICSPConfig{
		ConnectDomains:  []string{"api.example.com", "ws.example.com"},
		ResourceDomains: []string{"cdn.example.com"},
		FrameDomains:    []string{"embed.example.com"},
		BaseUriDomains:  []string{"example.com"},
	}

	data, err := json.Marshal(csp)
	if err != nil {
		t.Fatal(err)
	}

	var got UICSPConfig
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}

	if len(got.ConnectDomains) != 2 {
		t.Errorf("ConnectDomains length = %d, want 2", len(got.ConnectDomains))
	}
	if len(got.ResourceDomains) != 1 {
		t.Errorf("ResourceDomains length = %d, want 1", len(got.ResourceDomains))
	}
	if len(got.FrameDomains) != 1 {
		t.Errorf("FrameDomains length = %d, want 1", len(got.FrameDomains))
	}
	if len(got.BaseUriDomains) != 1 {
		t.Errorf("BaseUriDomains length = %d, want 1", len(got.BaseUriDomains))
	}
}

// TestUIVisibilityConstants verifies that the UIVisibility enum values match
// the MCP Apps spec exactly. "model" means the tool appears in tools/list for
// the LLM; "app" means the tool is callable by apps from the same server.
func TestUIVisibilityConstants(t *testing.T) {
	if UIVisibilityModel != "model" {
		t.Errorf("UIVisibilityModel = %q, want %q", UIVisibilityModel, "model")
	}
	if UIVisibilityApp != "app" {
		t.Errorf("UIVisibilityApp = %q, want %q", UIVisibilityApp, "app")
	}
}

// TestAppMIMEType verifies the MIME type constant matches the MCP Apps spec.
// This profile parameter is what distinguishes MCP App HTML from regular HTML
// resources — hosts use it to decide whether to render in a sandboxed iframe.
func TestAppMIMEType(t *testing.T) {
	if AppMIMEType != "text/html;profile=mcp-app" {
		t.Errorf("AppMIMEType = %q, want %q", AppMIMEType, "text/html;profile=mcp-app")
	}
}

// TestToolDefMetaPrefersBorderTriState verifies the three states of PrefersBorder:
// nil (host decides), true (request border), false (request no border). This is
// a *bool to distinguish "not specified" from "explicitly false".
func TestToolDefMetaPrefersBorderTriState(t *testing.T) {
	tests := []struct {
		name   string
		border *bool
		want   string // expected JSON fragment for prefersBorder
	}{
		{"nil - omitted", nil, ""},
		{"true", boolPtr(true), "true"},
		{"false", boolPtr(false), "false"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			meta := UIMetadata{
				ResourceUri:   "ui://test",
				PrefersBorder: tt.border,
			}

			data, err := json.Marshal(meta)
			if err != nil {
				t.Fatal(err)
			}

			var raw map[string]json.RawMessage
			if err := json.Unmarshal(data, &raw); err != nil {
				t.Fatal(err)
			}

			if tt.want == "" {
				if _, ok := raw["prefersBorder"]; ok {
					t.Errorf("prefersBorder should be omitted when nil, got %s", raw["prefersBorder"])
				}
			} else {
				got, ok := raw["prefersBorder"]
				if !ok {
					t.Fatalf("prefersBorder should be present")
				}
				if string(got) != tt.want {
					t.Errorf("prefersBorder = %s, want %s", got, tt.want)
				}
			}
		})
	}
}

// TestClientSupportsExtension verifies the context-based extension capability
// check. With a session context containing the UI extension in clientCaps,
// ClientSupportsExtension returns true. Without the extension or without a
// session context, it returns false. This is the general mechanism any
// extension uses to check client support at runtime.
func TestClientSupportsExtension(t *testing.T) {
	caps := &ClientCapabilities{
		Extensions: map[string]ClientExtensionCap{
			UIExtensionID: {MIMETypes: []string{AppMIMEType}},
		},
	}
	ctx := ContextWithSession(context.Background(), nil, nil, nil, caps, nil)

	if !ClientSupportsExtension(ctx, UIExtensionID) {
		t.Error("should return true when extension is in clientCaps")
	}
	if ClientSupportsExtension(ctx, "io.example/nonexistent") {
		t.Error("should return false for unknown extension")
	}
	if ClientSupportsExtension(context.Background(), UIExtensionID) {
		t.Error("should return false with no session context")
	}
}

// TestClientSupportsUI verifies the convenience wrapper that checks for the
// MCP Apps extension specifically. This is what tool handlers call to decide
// whether to include UI-specific content or fall back to text-only responses.
func TestClientSupportsUI(t *testing.T) {
	caps := &ClientCapabilities{
		Extensions: map[string]ClientExtensionCap{
			UIExtensionID: {},
		},
	}
	ctx := ContextWithSession(context.Background(), nil, nil, nil, caps, nil)

	if !ClientSupportsUI(ctx) {
		t.Error("should return true when UI extension is declared")
	}
	if ClientSupportsUI(context.Background()) {
		t.Error("should return false with no session context")
	}
}

// TestClientSupportsExtension_StatelessWire covers issue 1458. The SEP-2575
// stateless wire has no initialize handshake, so the only place a client
// declares an extension is the per-request _meta envelope. Both the
// package-level helpers and the typed-context methods must read it.
func TestClientSupportsExtension_StatelessWire(t *testing.T) {
	meta := &RequestMeta{
		ProtocolVersion: DraftProtocolVersion2026V1,
		ClientInfo:      &ClientInfo{Name: "x", Version: "1"},
		ClientCapabilities: &ClientCapabilities{
			Extensions: map[string]ClientExtensionCap{UIExtensionID: {MIMETypes: []string{AppMIMEType}}},
		},
	}
	ctx := WithRequestMeta(context.Background(), meta)

	if !ClientSupportsExtension(ctx, UIExtensionID) {
		t.Error("ClientSupportsExtension = false, want true from per-request caps")
	}
	if !ClientSupportsUI(ctx) {
		t.Error("ClientSupportsUI = false, want true from per-request caps")
	}
	if ClientSupportsExtension(ctx, "io.example/nonexistent") {
		t.Error("ClientSupportsExtension = true for an undeclared extension")
	}
	tc := NewToolContext(ctx)
	if !tc.ClientSupportsExtension(UIExtensionID) || !tc.ClientSupportsUI() {
		t.Error("ToolContext methods = false, want true from per-request caps")
	}

	undeclared := WithRequestMeta(context.Background(), &RequestMeta{
		ProtocolVersion:    DraftProtocolVersion2026V1,
		ClientInfo:         &ClientInfo{Name: "x", Version: "1"},
		ClientCapabilities: &ClientCapabilities{},
	})
	if ClientSupportsUI(undeclared) || NewToolContext(undeclared).ClientSupportsUI() {
		t.Error("ClientSupportsUI = true when the request declared no extensions")
	}
}

// TestClientSupportsExtension_SessionAndRequestCombine pins the additive rule
// ClientSupportsExtensionForRequest already documents: a declaration in either
// source counts, and a request envelope without the extension does not revoke
// a session-level declaration.
func TestClientSupportsExtension_SessionAndRequestCombine(t *testing.T) {
	sessionCaps := &ClientCapabilities{
		Extensions: map[string]ClientExtensionCap{UIExtensionID: {}},
	}
	ctx := ContextWithSession(context.Background(), nil, nil, nil, sessionCaps, nil)
	ctx = WithRequestMeta(ctx, &RequestMeta{
		ProtocolVersion: DraftProtocolVersion2026V1,
		ClientInfo:      &ClientInfo{Name: "x", Version: "1"},
		ClientCapabilities: &ClientCapabilities{
			Extensions: map[string]ClientExtensionCap{TasksExtensionID: {}},
		},
	})

	if !ClientSupportsExtension(ctx, UIExtensionID) {
		t.Error("session-declared extension lost when the request envelope omits it")
	}
	if !ClientSupportsExtension(ctx, TasksExtensionID) {
		t.Error("request-declared extension ignored when a session is present")
	}
	if !NewToolContext(ctx).ClientSupportsExtension(TasksExtensionID) {
		t.Error("ToolContext.ClientSupportsExtension ignored the request envelope")
	}
}

// TestUIExtensionIDConstant verifies the extension ID constant matches the
// MCP Apps spec value exactly.
func TestUIExtensionIDConstant(t *testing.T) {
	if UIExtensionID != "io.modelcontextprotocol/ui" {
		t.Errorf("UIExtensionID = %q, want %q", UIExtensionID, "io.modelcontextprotocol/ui")
	}
}

// TestDisplayModeConstants verifies the wire values of DisplayMode constants.
func TestDisplayModeConstants(t *testing.T) {
	if DisplayModeInline != "inline" {
		t.Errorf("DisplayModeInline = %q, want %q", DisplayModeInline, "inline")
	}
	if DisplayModeFullscreen != "fullscreen" {
		t.Errorf("DisplayModeFullscreen = %q, want %q", DisplayModeFullscreen, "fullscreen")
	}
	if DisplayModePIP != "pip" {
		t.Errorf("DisplayModePIP = %q, want %q", DisplayModePIP, "pip")
	}
}

// TestUIMetadataDisplayModesRoundTrip verifies that SupportedDisplayModes
// survives a JSON round-trip on UIMetadata.
func TestUIMetadataDisplayModesRoundTrip(t *testing.T) {
	original := UIMetadata{
		ResourceUri:           "ui://app/view",
		SupportedDisplayModes: []DisplayMode{DisplayModeInline, DisplayModeFullscreen},
	}

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}

	var got UIMetadata
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}

	if len(got.SupportedDisplayModes) != 2 {
		t.Fatalf("SupportedDisplayModes length = %d, want 2", len(got.SupportedDisplayModes))
	}
	if got.SupportedDisplayModes[0] != DisplayModeInline {
		t.Errorf("[0] = %q, want %q", got.SupportedDisplayModes[0], DisplayModeInline)
	}
	if got.SupportedDisplayModes[1] != DisplayModeFullscreen {
		t.Errorf("[1] = %q, want %q", got.SupportedDisplayModes[1], DisplayModeFullscreen)
	}
}

// TestUIMetadataDisplayModesOmitEmpty verifies that SupportedDisplayModes
// is omitted from JSON when nil.
func TestUIMetadataDisplayModesOmitEmpty(t *testing.T) {
	meta := UIMetadata{ResourceUri: "ui://minimal"}

	data, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["supportedDisplayModes"]; ok {
		t.Errorf("supportedDisplayModes should be omitted when nil, got %s", raw["supportedDisplayModes"])
	}
}

func boolPtr(b bool) *bool { return &b }

// TestToolMetaExtra checks extra _meta keys: they marshal next to ui, ui's own keys win a
// clash, and unmarshal keeps keys it doesn't know so a client sees them.
func TestToolMetaExtra(t *testing.T) {
	m := ToolMeta{Extra: map[string]any{"io.protokit/schemaProfile": "anthropic-strict"}}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"io.protokit/schemaProfile":"anthropic-strict"}` {
		t.Errorf("extra only: got %s", b)
	}

	m = ToolMeta{
		UI:    &UIMetadata{ResourceUri: "ui://x/y"},
		Extra: map[string]any{"ui": "clobber", "ui/resourceUri": "clobber", "k": 1},
	}
	b, err = json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["ui/resourceUri"] != "ui://x/y" || got["k"] != float64(1) {
		t.Errorf("ui with extra: got %s", b)
	}
	if ui, ok := got["ui"].(map[string]any); !ok || ui["resourceUri"] != "ui://x/y" {
		t.Errorf("ui with extra: ui overwritten in %s", b)
	}

	var back ToolMeta
	if err := json.Unmarshal([]byte(`{"ui":{"resourceUri":"ui://a"},"io.protokit/schemaProfile":"gemini"}`), &back); err != nil {
		t.Fatal(err)
	}
	if back.UI == nil || back.UI.ResourceUri != "ui://a" || back.Extra["io.protokit/schemaProfile"] != "gemini" {
		t.Errorf("unmarshal: got %+v, extra %v", back.UI, back.Extra)
	}
	if _, ok := back.Extra["ui"]; ok {
		t.Errorf("unmarshal: ui leaked into Extra")
	}
}
