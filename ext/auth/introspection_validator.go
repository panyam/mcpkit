package auth

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	mcpcore "github.com/panyam/mcpkit/core"
	"github.com/panyam/oneauth/apiauth"
)

// IntrospectionValidator validates MCP requests using bearer tokens
// against an RFC 7662 OAuth 2.0 Token Introspection endpoint. It
// implements mcpcore.AuthValidator and mcpcore.ClaimsProvider by
// wrapping oneauth's IntrospectionValidator (which owns the wire
// format and the introspection-response cache) and mapping the result
// into mcpkit's core.Claims shape.
//
// Use IntrospectionValidator instead of JWTValidator when:
//
//   - Token revocation must be visible synchronously (introspection's
//     cache TTL bounds revocation lag; JWT/JWKS validation can't see
//     revocation until the token expires).
//   - The resource server cannot reach the JWKS endpoint but can reach
//     a server-to-server introspection endpoint authenticated with
//     client credentials.
//   - The authorization server issues opaque (non-JWT) tokens.
//
// Tenant encoding: the returned core.Claims carries Subject and Tenant
// as separate typed fields. Subject is the raw OAuth sub; Tenant is the
// realm parsed from the introspection response's iss claim (Keycloak's
// .../realms/<realm> URL shape) when the default mapper is used, or
// whatever the configured TenantMapper produces. Consumers that need a
// string-form principal (session-binding, webhook canonical-key) call
// auth.PrincipalFor(claims) — the single encoder that handles the
// "<tenant>/<sub>" case and the "no-tenant → bare-subject" fallback.
//
// Usage:
//
//	validator := auth.NewIntrospectionValidator(auth.IntrospectionConfig{
//	    IntrospectionURL: "https://auth.example.com/oauth/introspect",
//	    ClientID:         "mcp-resource-server",
//	    ClientSecret:     os.Getenv("OAUTH_CLIENT_SECRET"),
//	    Issuer:           "https://auth.example.com",
//	    Audience:         "https://mcp.example.com",
//	    CacheTTL:         30 * time.Second,
//	})
//	srv := mcp.NewServer(info, mcp.WithAuth(validator))
type IntrospectionValidator struct {
	v   *apiauth.IntrospectionValidator
	cfg IntrospectionConfig

	// claims holds what Validate mapped, for Claims to return. Caching
	// across requests is the introspection layer's job (cfg.CacheTTL).
	claims requestClaims
}

// TenantMapper extracts (tenant, subject) from an introspection
// response. The validator stamps these into the returned core.Claims
// as Claims.Tenant and Claims.Subject respectively — both typed
// fields, no string-encoding at this layer. Single-tenant deployments
// return tenant="" and the validator stamps Tenant="" without further
// processing.
//
// Mappers MUST NOT return subject == "" — Validate rejects the request
// with 401 when no subject is recoverable, since downstream consumers
// (events canonical-key, session-binding) require a non-empty
// principal identity.
//
// The default mapper (realm-from-issuer) is sufficient for every
// Keycloak deployment whose realm == tenant; override only when a
// deployment maps tenant from a custom claim (e.g., an admin-mapped
// "organization" attribute). Until a concrete consumer needs the
// override, callers should leave IntrospectionConfig.TenantMapper nil
// — the default is documented and stable.
type TenantMapper func(*apiauth.IntrospectionResult) (tenant, subject string)

// IntrospectionConfig configures an IntrospectionValidator. Construction
// goes through NewIntrospectionValidator — the zero value is not safe
// (no endpoint, no credentials).
type IntrospectionConfig struct {
	// IntrospectionURL is the OAuth 2.0 Token Introspection endpoint
	// (RFC 7662). Required.
	IntrospectionURL string

	// ClientID and ClientSecret authenticate this resource server to
	// the introspection endpoint via HTTP Basic auth
	// (client_secret_basic). Both required.
	ClientID     string
	ClientSecret string

	// Issuer is the expected "iss" of a token. Validate returns 401 when
	// the introspection response has another issuer or none. Empty means
	// no issuer check.
	Issuer string

	// Audience is the expected "aud" of a token: this MCP server's
	// canonical URI (RFC 8707), or whatever identifier the authorization
	// server puts there. Validate returns 401 when the introspection
	// response has other audiences or none. Required, unless
	// AllowAnyAudience is set. When it's empty, Validate refuses every
	// request with a 500.
	Audience string

	// AllowAnyAudience lets Audience be empty. The server then accepts any
	// active token from the authorization server, including one issued for a
	// different API. Use it only when the authorization server puts no
	// audience in its tokens. It has no effect when Audience is set.
	AllowAnyAudience bool

	// HTTPClient overrides the HTTP client used for introspection
	// requests. Nil means http.DefaultClient. Set this when a deployment
	// needs custom timeouts, mTLS, or to point at a sidecar proxy.
	HTTPClient *http.Client

	// CacheTTL bounds the staleness window for introspection responses.
	// A revoked token MAY remain "active" in the cache for up to
	// CacheTTL after the authorization server actually revokes it —
	// this is the load-bearing knob for the prod-events walkthrough's
	// "token revocation as auth-visibility step" demo. Default 0 (no
	// caching, every request hits the AS). Recommended 30s.
	CacheTTL time.Duration

	// ResourceMetadataURL is included in WWW-Authenticate headers on
	// 401 responses (RFC 9728). Same field as on JWTConfig.
	ResourceMetadataURL string

	// RequiredScopes are checked on every request (global minimum).
	// 403 + WWW-Authenticate scope hint on missing scopes.
	RequiredScopes []string

	// AllScopes is the complete set of scopes this server supports.
	// Included in WWW-Authenticate 401 headers for client scope
	// selection — same shape as JWTConfig.AllScopes.
	AllScopes []string

	// TenantMapper extracts (tenant, subject) from the introspection
	// response. nil means the default realm-from-issuer-URL mapper —
	// the right choice for any Keycloak deployment whose realm =
	// tenant. Override when a deployment maps tenant from a custom
	// claim, but note that oneauth's IntrospectionResult today carries
	// only RFC 7662 well-known fields; custom-claim mapping requires
	// extending oneauth (tracked as a future enhancement).
	TenantMapper TenantMapper
}

// NewIntrospectionValidator constructs a validator backed by oneauth's
// IntrospectionValidator. Required fields (IntrospectionURL, ClientID,
// ClientSecret) MUST be set on cfg; this constructor does not panic on
// missing fields — the resulting validator will reject every request
// with a 401 because the underlying introspection call fails. Without an
// Audience or AllowAnyAudience it rejects every request with a 500. Callers
// SHOULD validate cfg before construction.
func NewIntrospectionValidator(cfg IntrospectionConfig) *IntrospectionValidator {
	if cfg.TenantMapper == nil {
		cfg.TenantMapper = defaultTenantMapper
	}
	return &IntrospectionValidator{
		v: &apiauth.IntrospectionValidator{
			IntrospectionURL: cfg.IntrospectionURL,
			ClientID:         cfg.ClientID,
			ClientSecret:     cfg.ClientSecret,
			HTTPClient:       cfg.HTTPClient,
			CacheTTL:         cfg.CacheTTL,
		},
		cfg: cfg,
	}
}

// Validate implements mcpcore.AuthValidator. Extracts the bearer
// token, calls the introspection endpoint via oneauth (honors the
// configured CacheTTL), checks the configured Issuer and Audience, maps
// the response into core.Claims using IntrospectionConfig.TenantMapper,
// and checks RequiredScopes. Stores the claims for Claims(r) to return.
//
// Error semantics mirror JWTValidator: 401 + WWW-Authenticate for
// every authentication failure (missing header, inactive token,
// network error, wrong issuer or audience, missing subject); 403 +
// scope-hint for insufficient scope; 500 if the config has no Audience and no
// AllowAnyAudience.
func (v *IntrospectionValidator) Validate(r *http.Request) error {
	v.claims.forget(r)
	if v.cfg.Audience == "" && !v.cfg.AllowAnyAudience {
		return errNoAudience
	}
	const prefix = "Bearer "
	authHeader := r.Header.Get("Authorization")
	if !strings.HasPrefix(authHeader, prefix) {
		return v.unauthorized("missing or invalid Authorization header")
	}
	token := authHeader[len(prefix):]

	result, err := v.v.Validate(token)
	if err != nil {
		return v.unauthorized("introspection failed: " + err.Error())
	}
	if !result.Active {
		return v.unauthorized("token is not active")
	}

	// RFC 7662 §4 tells the authorization server to check that the caller may
	// use the token, but some report every live token as active. Keycloak
	// 26.0 does. So compare iss and aud here too, as exact strings like
	// JWTValidator (RFC 9068 §2.2, RFC 8707).
	if v.cfg.Issuer != "" && result.Iss != v.cfg.Issuer {
		return v.unauthorized("invalid issuer")
	}
	audience := audienceSlice(result.Aud)
	if v.cfg.Audience != "" && !slices.Contains(audience, v.cfg.Audience) {
		return v.unauthorized(fmt.Sprintf("invalid audience: expected %q", v.cfg.Audience))
	}

	tenant, subject := v.cfg.TenantMapper(result)
	if subject == "" {
		return v.unauthorized("introspection response missing subject")
	}

	var scopes []string
	if result.Scope != "" {
		scopes = strings.Fields(result.Scope)
	}

	if len(v.cfg.RequiredScopes) > 0 && !containsAllScopes(scopes, v.cfg.RequiredScopes) {
		return (&mcpcore.ScopeChallenge{Scopes: v.cfg.RequiredScopes}).AuthError(v.cfg.ResourceMetadataURL)
	}

	// SessionID — oneauth's IntrospectionResult doesn't surface the OIDC
	// `sid` claim today, and adding a field there is a parallel
	// upstream change. For now we decode the bearer JWT payload (no
	// signature verification — introspection just vouched for the same
	// token; we're only reading metadata) and pull `sid` out. Empty
	// when the token isn't a JWT or carries no sid. Consumed by BCL
	// fan-out (issue 709).
	sid := sidFromBearerJWT(token)

	claims := &mcpcore.Claims{
		Subject:   subject,
		Tenant:    tenant,
		Issuer:    result.Iss,
		Audience:  audience,
		SessionID: sid,
		Scopes:    scopes,
	}
	if result.ClientID != "" || result.Jti != "" {
		claims.Extra = map[string]any{}
		if result.ClientID != "" {
			claims.Extra["client_id"] = result.ClientID
		}
		if result.Jti != "" {
			claims.Extra["jti"] = result.Jti
		}
	}

	v.claims.store(r, claims)
	return nil
}

// Claims implements mcpcore.ClaimsProvider. It returns the claims from the last
// Validate(r), or nil if that call failed or never ran. Pass the same
// *http.Request to both, as with JWTValidator.Claims.
func (v *IntrospectionValidator) Claims(r *http.Request) *mcpcore.Claims {
	return v.claims.load(r)
}

// errNoAudience is a 500 because no token can fix it. After a 401, a client
// would log in again and fail the same way.
var errNoAudience = &mcpcore.AuthError{
	Code:    http.StatusInternalServerError,
	Message: "auth validator has no Audience: set it, or set AllowAnyAudience to accept tokens issued for any API",
}

// unauthorized returns a 401 AuthError with a WWW-Authenticate header
// pointing at the configured ResourceMetadataURL and the full AllScopes
// list, matching the JWTValidator shape so clients see uniform PRM
// metadata regardless of which validator is in use.
func (v *IntrospectionValidator) unauthorized(msg string) *mcpcore.AuthError {
	return &mcpcore.AuthError{
		Code:            http.StatusUnauthorized,
		Message:         msg,
		WWWAuthenticate: WWWAuth401(v.cfg.ResourceMetadataURL, v.cfg.AllScopes...),
	}
}

// defaultTenantMapper extracts the realm name from the introspection
// response's iss claim and uses the response's sub as the subject.
// Matches the Keycloak issuer URL convention .../realms/<realm>; for
// non-Keycloak issuers (no /realms/ segment) the tenant collapses to
// "" — single-tenant deployments fall back to subject-only principals
// transparently.
func defaultTenantMapper(result *apiauth.IntrospectionResult) (tenant, subject string) {
	return realmFromIssuer(result.Iss), result.Sub
}

// realmFromIssuer parses the Keycloak realm name out of an issuer URL.
// Returns "" if the URL has no /realms/ segment (non-Keycloak AS).
// The realm name is everything after the LAST /realms/ segment, with
// any trailing path stripped — Keycloak emits issuers like
// http://localhost:8081/realms/tenant-a verbatim, no trailing path
// in normal config, so the slash-strip is purely defensive.
func realmFromIssuer(iss string) string {
	const marker = "/realms/"
	i := strings.LastIndex(iss, marker)
	if i < 0 {
		return ""
	}
	realm := iss[i+len(marker):]
	if j := strings.IndexByte(realm, '/'); j >= 0 {
		realm = realm[:j]
	}
	return realm
}

// audienceSlice normalizes the introspection response's aud field into
// a slice. The RFC 7662 audience claim is either a string or a string
// array; oneauth surfaces it as any to preserve both shapes.
func audienceSlice(aud any) []string {
	switch v := aud.(type) {
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, a := range v {
			if s, ok := a.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return v
	default:
		return nil
	}
}

// sidFromBearerJWT decodes the OIDC `sid` claim from a JWT-shaped
// bearer token without verifying the signature. Caller MUST have
// already verified the token through another path (introspection,
// in our case) before invoking this — this helper is metadata-only.
// Returns "" when the token isn't a JWT (3 dot-separated parts), the
// payload isn't decodable base64url, the payload isn't a JSON object,
// or the object carries no `sid` field.
func sidFromBearerJWT(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var c struct {
		Sid string `json:"sid"`
	}
	if err := json.Unmarshal(payload, &c); err != nil {
		return ""
	}
	return c.Sid
}

// containsAllScopes returns true iff every required scope is present
// in have. Local copy of the helper rather than importing oneauth's —
// the function is one loop, and the local copy keeps the dep surface
// out of test runs.
func containsAllScopes(have, required []string) bool {
	for _, r := range required {
		found := false
		for _, h := range have {
			if h == r {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
