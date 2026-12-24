package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	mcpcore "github.com/panyam/mcpkit/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newRealmRouter returns a router over one fake introspection endpoint per
// realm. Each endpoint accepts every token and calls the user alice.
func newRealmRouter(t *testing.T, realms ...string) *IssRoutingIntrospectionValidator {
	t.Helper()
	var urls []string
	for _, realm := range realms {
		as := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"active":true,"sub":"alice","iss":"http://kc/realms/%s","aud":["account","c"]}`, realm)
		}))
		t.Cleanup(as.Close)
		urls = append(urls, as.URL+"/realms/"+realm+"/introspect")
	}
	v := buildIssRoutingValidator(realmConfig{URLs: urls, IssuerBase: "http://kc", ClientID: "c", ClientSecret: "s"})
	require.NotNil(t, v)
	return v
}

func realmRequest(realm string) *http.Request {
	enc := base64.RawURLEncoding.EncodeToString
	token := enc([]byte(`{"alg":"none"}`)) + "." + enc(fmt.Appendf(nil, `{"iss":"http://kc/realms/%s"}`, realm)) + ".sig"
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	return r
}

func TestIssRouting_ClaimsComeFromTheTokensRealm(t *testing.T) {
	v := newRealmRouter(t, "asgard", "midgard")
	for _, realm := range []string{"asgard", "midgard"} {
		r1, r2 := realmRequest(realm), realmRequest(realm)
		require.NoError(t, v.Validate(r1))
		require.NoError(t, v.Validate(r2))
		for _, r := range []*http.Request{r1, r2} {
			claims := v.Claims(r)
			require.NotNil(t, claims)
			assert.Equal(t, realm, claims.Tenant)
		}
	}
	assert.Nil(t, v.Claims(realmRequest("asgard")), "never validated")
	assert.Error(t, v.Validate(realmRequest("jotunheim")))
	assert.Nil(t, v.Claims(realmRequest("jotunheim")))
}

func TestIssRouting_ConcurrentRequestsWithOneToken(t *testing.T) {
	v := newRealmRouter(t, "asgard")
	var bad atomic.Int64
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				r := realmRequest("asgard")
				if v.Validate(r) != nil || v.Claims(r) == nil {
					bad.Add(1)
				}
			}
		})
	}
	wg.Wait()
	assert.Zero(t, bad.Load(), "requests refused or left with no claims, of 400")
}

func TestIssRouting_RefusesATokenForAnotherAPI(t *testing.T) {
	for name, claims := range map[string]string{
		"other audience": `"iss":"http://kc/realms/asgard","aud":"billing-api"`,
		"no audience":    `"iss":"http://kc/realms/asgard"`,
		"other issuer":   `"iss":"http://elsewhere/realms/asgard","aud":"c"`,
	} {
		t.Run(name, func(t *testing.T) {
			as := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"active":true,"sub":"alice",%s}`, claims)
			}))
			t.Cleanup(as.Close)
			v := buildIssRoutingValidator(realmConfig{
				URLs: []string{as.URL + "/realms/asgard/introspect"}, IssuerBase: "http://kc", ClientID: "c", ClientSecret: "s",
			})
			var authErr *mcpcore.AuthError
			require.ErrorAs(t, v.Validate(realmRequest("asgard")), &authErr)
			assert.Equal(t, http.StatusUnauthorized, authErr.Code)
		})
	}
}
