package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	core "github.com/panyam/mcpkit/core"
)

// SEP-2575 client-side wire integration.
//
// Three pieces:
//
//  1. adaptiveProbe — Connect's first call under ClientModeAdaptive.
//     Sends server/discover with a minimal _meta envelope. Success →
//     classify the server as stateless, store discovered metadata,
//     mark c.useStatelessWire = true. -32601 / 404 → fall back to the
//     legacy initialize handshake. Network/transport failure → propagate.
//
//  2. wrapParamsForStatelessWire — every outgoing request, when the
//     client is on the stateless wire, gets its params decorated with
//     the SEP-2575 _meta envelope (protocolVersion, clientInfo,
//     clientCapabilities). The transport additionally stamps the
//     MCP-Protocol-Version HTTP header (see streamable_client_meta.go
//     wiring on the POST path).
//
//  3. tryDecodeJSONRPC — the SEP-2575 wire returns 4xx with a JSON-RPC
//     error body for several conditions (HeaderMismatch -32020,
//     MissingRequiredCap -32021, UnsupportedVersion -32022, Method-
//     NotFound -32601 on removed methods). The transport tries to
//     decode 4xx bodies as JSON-RPC before falling back to the
//     legacy HTTPStatusError shape.

// adaptiveProbe sends server/discover and classifies the response.
// Returns the discover result on success; fallback=true when the server
// says it has no stateless wire (-32601, HTTP 404, or a 400 without a
// JSON-RPC error body); error on any other failure.
//
// Called by Connect under ClientModeAdaptive *before* the legacy
// initialize handshake. The probe carries the same _meta envelope
// the stateless dispatcher requires; servers that ignore _meta but
// understand the method (none currently exist) still get classified
// as stateless via the success path.
//
// adaptiveProbe is the internal classifier; ad-hoc callers (CLI
// inspectors, conformance harnesses) use the public Client.Discover()
// helper which calls into the same machinery and surfaces -32601 /
// HTTP 404 as a typed *UnsupportedDiscoverError instead of a
// fallback bool.
// errDiscoverRejected marks a server/discover the server answered but refused
// or answered badly: a JSON-RPC error, or a result that doesn't decode. The
// server is reachable and speaking the wire, which is what a stateless-mode
// Connect needs to know (see doConnect). Any other probe error, a refused
// connection, a 401 or a 5xx, means it isn't.
var errDiscoverRejected = errors.New("server/discover failed")

func (c *Client) adaptiveProbe(ctx context.Context) (result *DiscoverResult, fallback bool, err error) {
	params := map[string]any{
		"_meta": c.buildRequestMeta(),
	}
	// The transport only auto-attaches MCP-Protocol-Version once
	// useStatelessWire is set, but the probe runs before that flip — and
	// a compliant SEP-2575 server MUST reject headerless requests. Carry
	// the header explicitly, matching _meta.protocolVersion, so strict
	// stateless-only servers classify instead of 400ing the probe.
	cc := &CallContext{
		Context: ctx,
		Headers: map[string]string{
			core.HTTPProtocolVersionHeader: c.getNegotiatedVersion(),
		},
	}
	resp, callErr := c.rawCallWithContext("server/discover", params, cc)
	if callErr != nil {
		// Transport-level failure (network, TLS) — propagate up. The
		// caller does not attempt fallback for these; a broken
		// transport won't get better by switching wires.
		//
		// HTTP-status errors from the server (400/404) are surfaced
		// through the HTTPStatusError type — those get classified
		// below.
		if httpErr, ok := callErr.(*HTTPStatusError); ok {
			// 404 on server/discover is the canonical "not stateless"
			// signal under SEP-2575 (and our own legacy dispatcher's
			// behavior, which returns -32601 in a 200 body — also
			// handled below).
			if httpErr.StatusCode == 404 {
				return nil, true, nil
			}
			// A session-only server that checks for Mcp-Session-Id before
			// method dispatch refuses the probe with a 400 and a plain-text
			// body (go-sdk, the TypeScript SDK, mcpkit before #1637). That is
			// a no as well. A 400 carrying a JSON-RPC error is a stateless
			// server rejecting this probe (say -32020 or -32022), which is
			// fatal like any other JSON-RPC error below.
			if httpErr.StatusCode == 400 {
				rpcResp := tryDecodeJSONRPC([]byte(httpErr.Body))
				if rpcResp == nil || rpcResp.Error == nil || rpcResp.Error.Code == core.ErrCodeMethodNotFound {
					return nil, true, nil
				}
				return nil, false, fmt.Errorf("%w: %s", errDiscoverRejected, rpcResp.Error.Message)
			}
		}
		return nil, false, callErr
	}
	if resp.Error != nil {
		// -32601 method-not-found in a 200 body: legacy server
		// confirming it does not speak server/discover. Fall back.
		if resp.Error.Code == core.ErrCodeMethodNotFound {
			return nil, true, nil
		}
		// Any other JSON-RPC error from server/discover is genuinely
		// fatal — the server speaks the wire (got far enough to emit
		// a JSON-RPC envelope) but rejected the call for a non-recoverable
		// reason (invalid _meta, version mismatch, etc.).
		return nil, false, fmt.Errorf("%w: %s", errDiscoverRejected, resp.Error.Message)
	}
	var dr DiscoverResult
	if err := json.Unmarshal(resp.Result, &dr); err != nil {
		return nil, false, fmt.Errorf("%w: malformed result: %v", errDiscoverRejected, err)
	}
	// Spec PR 3002 moved server identity from the result body to
	// _meta[io.modelcontextprotocol/serverInfo]. Prefer the _meta form;
	// the body field remains as a decode fallback for servers built
	// against the pre-3002 draft shape.
	if dr.Meta.ServerInfo != nil {
		dr.ServerInfo = *dr.Meta.ServerInfo
	}
	return &dr, false, nil
}

// DiscoverResult mirrors stateless.DiscoverResult shape. Defined locally
// so client/ does not import server/stateless/ (the package boundary
// runs the other direction; client only knows wire types in core/).
//
// Surfaced through the public Client.Discover() helper for ad-hoc
// callers (CLI inspectors, conformance harnesses) that want to
// introspect a server's discovery payload without going through the
// Connect handshake.
type DiscoverResult struct {
	SupportedVersions []string                `json:"supportedVersions"`
	Capabilities      core.ServerCapabilities `json:"capabilities"`

	// ServerInfo is the server's self-reported identity. Since spec
	// PR 3002 it arrives in _meta[io.modelcontextprotocol/serverInfo]
	// (see Meta); adaptiveProbe copies it here so callers keep one
	// stable accessor. The json tag doubles as a decode fallback for
	// pre-3002 servers that still emit it in the result body.
	ServerInfo core.Implementation `json:"serverInfo"`

	// Instructions is the server's guidance for the model, a top-level
	// field of the 2026-07-28 DiscoverResult.
	Instructions string `json:"instructions,omitempty"`

	// Meta carries the result-side _meta envelope (spec PR 3002).
	Meta core.ResultMeta `json:"_meta"`
}

// UnsupportedDiscoverError is returned by Client.Discover() when the
// server reports it does not implement server/discover (either via
// JSON-RPC -32601 in a 200 body, which is what mcpkit's legacy
// dispatcher emits, or via HTTP 404 from a transport that does not
// route the method). Callers branch on this to fall back to the
// legacy initialize handshake when appropriate.
type UnsupportedDiscoverError struct {
	// Source describes how the server signaled the gap, useful for
	// diagnostics. Either "jsonrpc-32601" or "http-404".
	Source string
}

func (e *UnsupportedDiscoverError) Error() string {
	return "server does not implement server/discover (" + e.Source + ")"
}

// Discover sends server/discover and returns the server's discovery
// response payload. Does not mutate the client's session state. On a
// server that does not implement server/discover (e.g., a legacy-only
// mcpkit server before SEP-2575 rolled out), Discover returns a typed
// *UnsupportedDiscoverError so callers can branch cleanly. Transport-
// level failures (network, TLS) propagate as-is.
//
// Connect must be called before Discover so the underlying transport
// is initialized. Discover is the public entry point built on top of
// adaptiveProbe; Connect's ClientModeAdaptive path continues to call
// adaptiveProbe directly for the boolean fallback signal.
func (c *Client) Discover() (*DiscoverResult, error) {
	dr, fallback, err := c.adaptiveProbe(context.Background())
	if err != nil {
		return nil, err
	}
	if fallback {
		// adaptiveProbe folds both -32601 and HTTP 404 into the same
		// boolean. Tag the source from the call site so Source carries
		// useful diagnostics.
		return nil, &UnsupportedDiscoverError{Source: "jsonrpc-32601-or-http-404"}
	}
	return dr, nil
}

// buildRequestMeta builds the per-request _meta envelope the SEP-2575
// stateless wire requires. The clientCapabilities sub-field mirrors what
// the legacy initialize handshake advertises — same shape, additive
// across both wires.
func (c *Client) buildRequestMeta() map[string]any {
	return map[string]any{
		core.MetaKeyProtocolVersion:    c.getNegotiatedVersion(),
		core.MetaKeyClientInfo:         c.info,
		core.MetaKeyClientCapabilities: c.computeClientCapabilities(),
	}
}

// getNegotiatedVersion returns the protocol version the client emits on
// the SEP-2575 stateless wire. Initialized to DraftProtocolVersion2026V1
// in NewClient; mutated by setNegotiatedVersion when a server -32020/-32022
// response triggers a retry-with-downgrade.
func (c *Client) getNegotiatedVersion() string {
	c.negotiatedVersionMu.RLock()
	defer c.negotiatedVersionMu.RUnlock()
	return c.negotiatedVersion
}

// setNegotiatedVersion records a new negotiated protocol version. Called
// from the rawCallWithContext retry path when isUnsupportedVersionError
// yields a usable downgrade. Subsequent requests on this client emit the
// new version automatically.
func (c *Client) setNegotiatedVersion(v string) {
	c.negotiatedVersionMu.Lock()
	defer c.negotiatedVersionMu.Unlock()
	c.negotiatedVersion = v
}

// computeClientCapabilities returns the ClientCapabilities object the
// client advertises on every stateless request. Mirrors the structure
// the legacy initialize handshake populates so both wires see the same
// shape downstream.
func (c *Client) computeClientCapabilities() core.ClientCapabilities {
	caps := core.ClientCapabilities{}
	if c.samplingHandler != nil {
		caps.Sampling = &struct{}{}
	}
	if c.elicitationHandler != nil {
		caps.Elicitation = &core.ElicitationCap{
			Form: &core.ElicitationFormCap{},
		}
		if c.elicitationURLSupport {
			caps.Elicitation.URL = &core.ElicitationURLCap{}
		}
	}
	if c.rootsHandler != nil {
		caps.Roots = &core.RootsCap{ListChanged: true}
	}
	if c.fileInputs {
		caps.FileInputs = &struct{}{}
	}
	if len(c.extensions) > 0 {
		caps.Extensions = make(map[string]core.ClientExtensionCap, len(c.extensions))
		for id, cap := range c.extensions {
			caps.Extensions[id] = cap
		}
	}
	return caps
}

// wrapParamsForStatelessWire decorates outgoing call params with the
// SEP-2575 _meta envelope. If params is nil/empty, returns a bare
// {"_meta": ...} object; if it's a struct/map, the envelope is merged
// into the params map alongside whatever the caller passed.
//
// Returns the params unchanged when c.useStatelessWire is false — every
// rawCall path is safe to wrap unconditionally.
func (c *Client) wrapParamsForStatelessWire(params any) any {
	if !c.useStatelessWire {
		return params
	}
	meta := c.buildRequestMeta()
	if params == nil {
		return map[string]any{"_meta": meta}
	}
	// If the caller already supplied a map, merge meta in. Otherwise
	// marshal-then-unmarshal to expose the field set so the envelope
	// joins cleanly.
	switch p := params.(type) {
	case map[string]any:
		// Don't clobber a caller-supplied _meta — they may have set
		// per-extension keys. Merge our required sub-fields in instead.
		mergeMetaInto(p, meta)
		return p
	default:
		raw, err := json.Marshal(p)
		if err != nil {
			return params // best effort; underlying call will surface the marshal error
		}
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			return params
		}
		if obj == nil {
			obj = make(map[string]any)
		}
		mergeMetaInto(obj, meta)
		return obj
	}
}

// mergeMetaInto adds our required SEP-2575 _meta sub-fields to params,
// preserving any caller-supplied _meta keys (extension namespaces etc.).
func mergeMetaInto(params, meta map[string]any) {
	existing, _ := params["_meta"].(map[string]any)
	if existing == nil {
		existing = make(map[string]any)
	}
	for k, v := range meta {
		if _, present := existing[k]; !present {
			existing[k] = v
		}
	}
	params["_meta"] = existing
}

// captureServerExtensions records server-advertised extensions from a
// stateless-wire discover result so subsequent ServerSupportsExtension
// calls work the same way they do post-legacy-initialize.
func (c *Client) captureServerExtensions(caps core.ServerCapabilities) {
	if len(caps.Extensions) == 0 {
		return
	}
	c.serverExtensions = make(map[string]json.RawMessage, len(caps.Extensions))
	for id, ext := range caps.Extensions {
		if raw, err := json.Marshal(ext); err == nil {
			c.serverExtensions[id] = raw
		}
	}
}

// tryDecodeJSONRPC attempts to read body as a JSON-RPC envelope. Returns
// the parsed response on success, nil on parse failure. Used by the
// streamable client transport on 4xx HTTP responses (SEP-2575 returns
// JSON-RPC errors in 400 / 404 bodies; legacy never does).
func tryDecodeJSONRPC(body []byte) *core.Response {
	if len(body) == 0 {
		return nil
	}
	var resp core.Response
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil
	}
	// Must look like a JSON-RPC envelope — either a result or an error
	// alongside jsonrpc="2.0". A 4xx HTML body, for instance, will
	// unmarshal into an empty Response and we reject it here.
	if resp.JSONRPC != "2.0" || (resp.Result == nil && resp.Error == nil) {
		return nil
	}
	return &resp
}
