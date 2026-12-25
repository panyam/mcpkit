package auth

import (
	"net/http"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mcpcore "github.com/panyam/mcpkit/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type claimsValidator interface {
	mcpcore.AuthValidator
	mcpcore.ClaimsProvider
}

// eachClaimsValidator runs fn on both validators, with a function that builds
// a new request for the same valid token on every call.
func eachClaimsValidator(t *testing.T, fn func(t *testing.T, v claimsValidator, newRequest func() *http.Request)) {
	t.Run("JWT", func(t *testing.T) {
		jwksURL, issuer, token, cleanup := setupTestJWKS(t, "alice", []string{"read"})
		defer cleanup()
		v := NewJWTValidator(JWTConfig{JWKSURL: jwksURL, Issuer: issuer, Audience: "https://mcp.test"})
		fn(t, v, func() *http.Request { return newAuthedRequest(token) })
	})
	t.Run("JWT with CacheTTL", func(t *testing.T) {
		jwksURL, issuer, token, cleanup := setupTestJWKS(t, "alice", []string{"read"})
		defer cleanup()
		v := NewJWTValidator(JWTConfig{JWKSURL: jwksURL, Issuer: issuer, Audience: "https://mcp.test"})
		v.CacheTTL = time.Minute
		fn(t, v, func() *http.Request { return newAuthedRequest(token) })
	})
	t.Run("Introspection", func(t *testing.T) {
		_, asURL := newFakeAS(t, map[string]any{"active": true, "sub": "alice", "iss": "https://as", "aud": "https://mcp.test", "scope": "read"})
		v := NewIntrospectionValidator(IntrospectionConfig{
			IntrospectionURL: asURL, ClientID: "c", ClientSecret: "s",
			Audience: "https://mcp.test", CacheTTL: time.Minute,
		})
		fn(t, v, func() *http.Request { return newAuthedRequest("tok") })
	})
}

func TestClaims_TwoRequestsWithOneToken(t *testing.T) {
	eachClaimsValidator(t, func(t *testing.T, v claimsValidator, newRequest func() *http.Request) {
		r1, r2 := newRequest(), newRequest()
		require.NoError(t, v.Validate(r1))
		require.NoError(t, v.Validate(r2))
		for i, r := range []*http.Request{r1, r2} {
			claims := v.Claims(r)
			require.NotNil(t, claims, "request %d lost its claims", i+1)
			assert.Equal(t, "alice", claims.Subject)
		}
	})
}

func TestClaims_ConcurrentRequestsWithOneToken(t *testing.T) {
	eachClaimsValidator(t, func(t *testing.T, v claimsValidator, newRequest func() *http.Request) {
		var lost, failed atomic.Int64
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				for range 250 {
					r := newRequest()
					if v.Validate(r) != nil {
						failed.Add(1)
					} else if v.Claims(r) == nil {
						lost.Add(1)
					}
				}
			})
		}
		wg.Wait()
		assert.Zero(t, failed.Load())
		assert.Zero(t, lost.Load(), "validated requests with no claims, of 2000")
	})
}

func TestClaims_NilWithoutASuccessfulValidate(t *testing.T) {
	eachClaimsValidator(t, func(t *testing.T, v claimsValidator, newRequest func() *http.Request) {
		require.NoError(t, v.Validate(newRequest()))
		assert.Nil(t, v.Claims(newRequest()), "another request's Validate doesn't count")

		r := newRequest()
		require.NoError(t, v.Validate(r))
		r.Header.Del("Authorization")
		require.Error(t, v.Validate(r))
		assert.Nil(t, v.Claims(r), "a failed Validate drops the earlier claims")
	})
}

func TestRequestClaims_EntryGoesWithItsRequest(t *testing.T) {
	var c requestClaims
	for range 1000 {
		c.store(newAuthedRequest("tok"), &mcpcore.Claims{Subject: "alice"})
	}
	kept := newAuthedRequest("tok")
	c.store(kept, &mcpcore.Claims{Subject: "alice"})

	entries := func() (n int) {
		c.m.Range(func(any, any) bool { n++; return true })
		return n
	}
	assert.Eventually(t, func() bool { runtime.GC(); return entries() == 1 }, 5*time.Second, 5*time.Millisecond)
	assert.NotNil(t, c.load(kept))
	runtime.KeepAlive(kept)
}
