package auth

import (
	"net/http"
	"testing"

	mcpcore "github.com/panyam/mcpkit/core"
	"github.com/panyam/mcpkit/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Both validators get a valid token with aud "https://mcp.test".
func TestValidators_RequireAudience(t *testing.T) {
	jwksURL, issuer, token, cleanup := setupTestJWKS(t, "alice", []string{"read"})
	defer cleanup()
	_, asURL := newFakeAS(t, map[string]any{"active": true, "sub": "alice", "aud": "https://mcp.test"})

	validators := map[string]func(audience string, allowAny bool) claimsValidator{
		"JWT": func(audience string, allowAny bool) claimsValidator {
			return NewJWTValidator(JWTConfig{JWKSURL: jwksURL, Issuer: issuer, Audience: audience, AllowAnyAudience: allowAny})
		},
		"Introspection": func(audience string, allowAny bool) claimsValidator {
			return NewIntrospectionValidator(IntrospectionConfig{
				IntrospectionURL: asURL, ClientID: "c", ClientSecret: "s", Audience: audience, AllowAnyAudience: allowAny,
			})
		},
	}
	for name, build := range validators {
		for _, tc := range []struct {
			name     string
			audience string
			allowAny bool
			code     int // 0 means accepted
		}{
			{"no audience", "", false, http.StatusInternalServerError},
			{"no audience, any allowed", "", true, 0},
			{"right audience", "https://mcp.test", false, 0},
			{"other audience", "https://billing.test", false, http.StatusUnauthorized},
			{"other audience, any allowed", "https://billing.test", true, http.StatusUnauthorized},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				v := build(tc.audience, tc.allowAny)
				srv := server.NewServer(mcpcore.ServerInfo{Name: "t", Version: "1"}, server.WithAuth(v))
				claims, err := srv.CheckAuth(newAuthedRequest(token))
				if tc.code == 0 {
					require.NoError(t, err)
					assert.Equal(t, "alice", claims.Subject)
					return
				}
				assert.Nil(t, claims)
				var ae *mcpcore.AuthError
				require.ErrorAs(t, err, &ae)
				assert.Equal(t, tc.code, ae.Code)
				if tc.code == http.StatusInternalServerError {
					assert.Contains(t, ae.Message, "Audience")
					assert.Empty(t, ae.WWWAuthenticate, "a login challenge would start a loop")
				}
			})
		}
	}
}
