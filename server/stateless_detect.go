package server

import (
	"encoding/json"
	"net/http"

	core "github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/server/stateless"
)

// wireKind classifies an incoming request to a Streamable HTTP endpoint
// into which dispatcher path it should hit.
type wireKind int

const (
	wireUnknown   wireKind = iota
	wireLegacy             // legacy session wire (initialize, Mcp-Session-Id)
	wireStateless          // SEP-2575 stateless wire (_meta envelope, server/discover)
)

func (k wireKind) String() string {
	switch k {
	case wireLegacy:
		return "legacy"
	case wireStateless:
		return "stateless"
	default:
		return "unknown"
	}
}

// detectWireKind classifies a parsed request under a given mode and
// returns the dispatch path. Pure: doesn't mutate the request or the
// response. The transport routes based on the returned kind; for the
// stateless path it additionally validates the MCP-Protocol-Version
// header / _meta cross-check via headerMatchesMetaVersion.
//
// Precedence (high → low):
//
//  1. params._meta protocolVersion present → stateless
//  2. Method == initialize / notifications/initialized → legacy
//  3. Method == server/discover → stateless (doesn't exist on legacy)
//  4. Mcp-Session-Id HTTP header present → legacy (mid-session call)
//  5. Otherwise → legacy under Dual mode (backward compat)
//
// Signal 1 comes first so an initialize carrying the stateless envelope
// reaches the stateless dispatcher, which refuses it with 404 and -32601
// (#1797). A legacy initialize puts protocolVersion in params, never in
// _meta, so it still reaches the session wire.
//
// Signal 1 before 4 is a decision (#1628): in Dual mode _meta wins over the
// session id. A client that initialized a session at 2026-07-28 must send
// _meta on every request, so all its follow-ups reach the stateless
// dispatcher and its session caps and GET SSE push are never consulted.
// 2026-07-28 drops initialize, so such a session is back-compat only; a
// client that wants push on that version uses subscriptions/listen. A
// deployment that needs the session served uses ModeLegacyOnly.
//
// The HTTP MCP-Protocol-Version header is intentionally NOT a wire
// signal: per the MCP 2025-11-25 transport spec it's a universal
// post-initialize requirement on every HTTP request regardless of
// wire, so its presence discriminates nothing. The header is still
// cross-checked against _meta.protocolVersion on requests already
// routed to stateless (see statelessVersionMismatch) — that's a
// value check, not a routing decision.
//
// Pure-Stateless and Pure-Legacy modes short-circuit: an incoming
// shape that doesn't match the configured mode still routes to that
// mode's dispatcher, which then returns -32601 for whatever method
// arrived. Detection itself does not refuse traffic — refusal happens
// at the dispatcher with the correct error code/HTTP status.
func detectWireKind(r *http.Request, body []byte, req *core.Request, mode stateless.Mode) wireKind {
	switch mode {
	case stateless.ModeLegacyOnly:
		return wireLegacy
	case stateless.ModeStateless:
		return wireStateless
	}
	// stateless.ModeDual — full detection. Signals 1-3 come from the
	// message itself, shared with stdio.
	if k := wireKindFromMessage(req); k != wireUnknown {
		return k
	}

	// Signal 4: legacy session id present.
	if r.Header.Get(mcpSessionIDHeader) != "" {
		return wireLegacy
	}

	// Signal 5: Dual default — fall back to legacy for backward compat.
	// A stateless client that forgot both _meta and server/discover
	// will surface as a legacy-shaped missing-session error, which is
	// the right "wake up" signal.
	return wireLegacy
}

// wireKindFromMessage is the part of dual-mode detection that needs nothing
// but the message: signals 1-3 of detectWireKind. It returns wireUnknown when
// the message carries no wire signal, which HTTP resolves with the
// Mcp-Session-Id header and stdio resolves to the session wire. stdio has no
// headers, so this is all of its detection.
func wireKindFromMessage(req *core.Request) wireKind {
	// Signal 1: params._meta carries a protocolVersion (stateless envelope).
	if hasStatelessMetaProtocolVersion(req.Params.Raw()) {
		return wireStateless
	}

	// Signal 2: distinctly-legacy methods.
	switch req.Method {
	case "initialize", "notifications/initialized", "initialized":
		return wireLegacy
	}

	// Signal 3: distinctly-stateless methods.
	switch req.Method {
	case "server/discover", "subscriptions/listen":
		return wireStateless
	}
	return wireUnknown
}

// hasStatelessMetaProtocolVersion peeks the params blob for the
// SEP-2575 _meta envelope's protocolVersion field. Returns true iff
// the field is present (any non-empty string). Tolerant: malformed
// JSON / missing keys return false rather than erroring.
func hasStatelessMetaProtocolVersion(params json.RawMessage) bool {
	if len(params) == 0 {
		return false
	}
	var probe struct {
		Meta struct {
			ProtocolVersion string `json:"io.modelcontextprotocol/protocolVersion"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(params, &probe); err != nil {
		return false
	}
	return probe.Meta.ProtocolVersion != ""
}

// statelessVersionMismatch returns a -32020 HeaderMismatch JSON-RPC
// response when the MCP-Protocol-Version HTTP header is missing, or when it
// disagrees with the _meta protocolVersion field. 2026-07-28 makes the header
// required on every request, and the stateless wire speaks only that version
// (#1569). The response uses the SEP-2243 headerMismatchResponse shape, so
// routing-header and version failures carry the same error data.
//
// Returns nil when the values agree, or when _meta has no version: absent
// _meta is the dispatcher's -32602 path, not -32020.
func statelessVersionMismatch(id json.RawMessage, headerVer, metaVer string) *core.Response {
	if headerVer != "" && (metaVer == "" || headerVer == metaVer) {
		return nil
	}
	return headerMismatchResponse(id, mcpProtocolVersionHeader, headerVer, metaVer)
}
