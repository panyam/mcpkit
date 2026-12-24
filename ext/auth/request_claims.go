package auth

import (
	"net/http"
	"runtime"
	"sync"
	"weak"

	mcpcore "github.com/panyam/mcpkit/core"
)

// requestClaims passes claims from a validator's Validate to its Claims,
// keyed by the request. Requests that share a token each get an entry.
//
// The key is a weak pointer, so an entry never keeps its request alive. A
// cleanup drops the entry once the request is garbage collected, because a
// caller may run Validate and never ask for the claims.
type requestClaims struct {
	m sync.Map // weak.Pointer[http.Request] → *mcpcore.Claims
}

func (c *requestClaims) store(r *http.Request, claims *mcpcore.Claims) {
	key := weak.Make(r)
	if _, loaded := c.m.Swap(key, claims); !loaded {
		runtime.AddCleanup(r, func(k weak.Pointer[http.Request]) { c.m.Delete(k) }, key)
	}
}

// load returns nil when no claims are stored for r.
func (c *requestClaims) load(r *http.Request) *mcpcore.Claims {
	v, _ := c.m.Load(weak.Make(r))
	claims, _ := v.(*mcpcore.Claims)
	return claims
}

// forget drops r's entry, so a failed Validate never leaves the claims of an
// earlier one behind.
func (c *requestClaims) forget(r *http.Request) {
	c.m.Delete(weak.Make(r))
}
