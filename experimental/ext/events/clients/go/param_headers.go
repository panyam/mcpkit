package eventsclient

// SEP-3415 § Custom headers from subscription arguments. An event type's
// inputSchema may mark an argument with x-mcp-header. Over Streamable HTTP
// the client then sends Mcp-Param-{Name} on events/poll, events/stream,
// events/subscribe (each refresh included) and events/unsubscribe, encoded
// as SEP-2243 describes. The header map comes from events/list; a client that
// has not listed learns it from the server's HeaderMismatch and retries.

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/panyam/mcpkit/client"
	"github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/experimental/ext/events"
)

// headerMaps holds, per session, each listed event type's
// {property: header fragment} map. Keyed by the *client.Client, so an entry
// lives as long as the process; each one is a few strings per event type.
var headerMaps sync.Map // *client.Client -> *sessionHeaderMaps

type sessionHeaderMaps struct {
	mu     sync.RWMutex
	byName map[string]map[string]string
}

// keepValidAnnotations drops every event type whose x-mcp-header annotations
// break SEP-2243's rules, logging a warning for each, and records the header
// map of the rest for c. The spec's MUST: such a type is left out of the
// events/list result the caller sees.
func keepValidAnnotations(c *client.Client, defs []events.EventDef) []events.EventDef {
	kept := defs[:0:0]
	maps := make(map[string]map[string]string)
	for _, d := range defs {
		if err := core.ValidateMcpHeaderSchema(d.InputSchema); err != nil {
			slog.Warn("mcpkit/events-client: dropping event type with invalid x-mcp-header annotations",
				"event", d.Name, "error", err)
			continue
		}
		kept = append(kept, d)
		if m := core.ExtractMcpHeaderParams(d.InputSchema); len(m) > 0 {
			maps[d.Name] = m
		}
	}
	v, _ := headerMaps.LoadOrStore(c, &sessionHeaderMaps{})
	s := v.(*sessionHeaderMaps)
	s.mu.Lock()
	s.byName = maps
	s.mu.Unlock()
	return kept
}

// paramHeaders returns the Mcp-Param-* headers for a named request, from the
// header map events/list gave for name. Nil when there is nothing to send.
func paramHeaders(c *client.Client, name string, arguments map[string]any) map[string]string {
	v, ok := headerMaps.Load(c)
	if !ok {
		return nil
	}
	s := v.(*sessionHeaderMaps)
	s.mu.RLock()
	m := s.byName[name]
	s.mu.RUnlock()
	var out map[string]string
	for prop, fragment := range m {
		val, present := arguments[prop]
		if !present {
			continue
		}
		encoded, send := core.EncodeMcpHeaderValue(val)
		if !send {
			continue
		}
		if out == nil {
			out = make(map[string]string)
		}
		out[core.McpParamHeaderName(fragment)] = encoded
	}
	return out
}

// callNamed issues one of the four named events methods with the Mcp-Param-*
// headers its arguments call for. When the server answers HeaderMismatch,
// the cached header map is stale or was never fetched, so callNamed calls
// events/list again and retries once with the headers the current
// inputSchema asks for (the spec's SHOULD).
//
// cc may be nil. With no cc and no headers to add, the call goes through
// c.Call and keeps the client's call middleware. Adding headers needs a
// CallContext, which goes straight to the transport, the same trade-off
// tools/call makes for its Mcp-Param headers.
func callNamed(ctx context.Context, c *client.Client, cc *client.CallContext, method string, params map[string]any) (*client.CallResult, error) {
	name, _ := params["name"].(string)
	args, _ := params["arguments"].(map[string]any)
	send := func() (*client.CallResult, error) {
		headers := paramHeaders(c, name, args)
		if cc == nil && len(headers) == 0 {
			return c.Call(ctx, method, params)
		}
		if cc == nil {
			cc = client.NewCallContext(ctx)
		}
		cc.Headers = headers
		return c.CallContext(ctx, cc, method, params)
	}
	res, err := send()
	var rpcErr *client.RPCError
	if err == nil || !errors.As(err, &rpcErr) || rpcErr.Code != core.ErrCodeHeaderMismatch {
		return res, err
	}
	if _, lerr := List(ctx, c); lerr != nil {
		return res, err
	}
	return send()
}
