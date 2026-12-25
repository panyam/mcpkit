package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	conc "github.com/panyam/gocurrent"
	mcpcore "github.com/panyam/mcpkit/core"
	"github.com/panyam/oneauth/apiauth"
	oacore "github.com/panyam/oneauth/core"
	"github.com/panyam/oneauth/keys"
	"github.com/panyam/oneauth/utils"
	oteltrace "go.opentelemetry.io/otel/trace"
)

// JWTValidator validates MCP requests using JWT Bearer tokens. It
// resolves verification keys from a JWKS endpoint by kid and applies
// issuer / audience / scope checks before stamping the claims on the
// active dispatch span.
//
// We resolve keys + verify the JWT directly here (rather than going
// through oneauth's TokenValidator) because the validation surface
// MCP wants is narrow and kid-based: a single JWKS, a fixed expected
// issuer + audience, and the scope-array vs space-delimited-string
// fallback Keycloak emits. The oneauth dependency stays scoped to
// the JWKS key store + utility helpers.
//
// Usage:
//
//	validator := auth.NewJWTValidator(auth.JWTConfig{
//	    JWKSURL:             "https://auth.example.com/.well-known/jwks.json",
//	    Issuer:              "https://auth.example.com",
//	    Audience:            "https://mcp.example.com",
//	    ResourceMetadataURL: "https://mcp.example.com/.well-known/oauth-protected-resource/mcp",
//	})
//	srv := mcpcore.NewServer(info, core.WithAuth(validator))
type JWTValidator struct {
	issuer           string
	audience         string
	allowAnyAudience bool
	ks               *keys.JWKSKeyStore

	// ResourceMetadataURL is included in WWW-Authenticate headers on 401 responses.
	ResourceMetadataURL string

	// RequiredScopes are checked on every request. Empty means no global scope requirement.
	RequiredScopes []string

	// AllScopes is included in WWW-Authenticate 401 headers to guide client scope selection.
	// Per spec: clients use this to request scopes upfront, reducing step-up round-trips.
	AllScopes []string

	// DPoP opts this server into sender-constrained tokens (RFC 9449,
	// SEP-1932). See JWTConfig.DPoP.
	DPoP *apiauth.DPoPProofValidator

	// RequireDPoP refuses tokens presented under the Bearer scheme. See
	// JWTConfig.RequireDPoP.
	RequireDPoP bool

	// ScopeExtractor overrides how scopes are read out of the verified claims.
	// Nil (default) uses DefaultScopeExtractor, which covers the shapes every
	// IdP we have tested emits.
	//
	// Override when the provider encodes scopes as something other than a flat
	// list of free-form strings. FusionAuth's client_credentials grant is the
	// motivating case: it is built on Entity Management, so scopes arrive as
	// "target-entity:<entity-uuid>:<permission>" and a server that gates on
	// "admin-write" never matches. The mapping is deployment-specific (the UUID
	// is), so it cannot live in this package:
	//
	//	v.ScopeExtractor = func(claims map[string]any) []string {
	//	    out := auth.DefaultScopeExtractor(claims)
	//	    for i, s := range out {
	//	        if idx := strings.LastIndex(s, ":"); idx >= 0 {
	//	            out[i] = s[idx+1:]
	//	        }
	//	    }
	//	    return out
	//	}
	//
	// Without this hook the only way to change four lines of parsing is to
	// reimplement the whole validator, including JWKS fetching, signature
	// verification and the exp/aud/iss checks, all of which are security
	// sensitive and none of which the caller wanted to touch.
	ScopeExtractor func(claims map[string]any) []string

	// claims holds what Validate parsed, for Claims to return.
	claims requestClaims

	// CacheTTL enables a validated-token cache when > 0. Tokens validated
	// within the TTL window return cached claims without re-verifying the
	// JWT signature. This avoids redundant crypto during LLM agent loops
	// making rapid sequential tool calls with the same token.
	// Default: 0 (no caching). Recommended: 30s-60s.
	CacheTTL time.Duration

	// CacheMaxSize limits the number of cached tokens to prevent memory
	// growth under token flooding. When the cache exceeds this size, new
	// tokens are validated but not cached. Default: 1000.
	// Future: consider hashicorp/golang-lru for proper LRU eviction.
	CacheMaxSize int

	// tokenCache stores validated claims keyed by SHA-256 hash of the token.
	// Lazy eviction: expired entries are removed on access, not by background goroutine.
	tokenCache conc.SyncMap[string, *cachedClaims]

	// tp optionally instruments Validate() with sub-spans for the
	// latency-bearing JWKS lookup AND active-span attributes
	// (mcp.auth.method / subject / issuer / scopes / cache_hit) on
	// the dispatch span set up by server.WithTracerProvider. Defaults
	// to core.NoopTracerProvider{} — see ensureTP — so all the
	// instrumentation call sites can unconditionally call StartSpan
	// without nil-checking. Configured via JWTConfig.TracerProvider.
	tp mcpcore.TracerProvider
}

// cachedClaims wraps claims with an expiry time for TTL-based caching.
type cachedClaims struct {
	claims *mcpcore.Claims
	expiry time.Time
}

// JWTConfig configures a JWTValidator.
type JWTConfig struct {
	// JWKSURL is the authorization server's JWKS endpoint for key discovery.
	JWKSURL string

	// Issuer is the expected "iss" claim in tokens.
	Issuer string

	// Audience is the expected "aud" claim: this MCP server's canonical URI
	// (RFC 8707), or whatever identifier the authorization server puts there.
	// Required, unless AllowAnyAudience is set. When it's empty, Validate
	// refuses every request with a 500.
	Audience string

	// AllowAnyAudience lets Audience be empty. The server then accepts any
	// valid token from the issuer, including one issued for a different API.
	// Use it only when the authorization server puts no audience in its
	// tokens. It has no effect when Audience is set.
	AllowAnyAudience bool

	// ResourceMetadataURL is the URL of this server's Protected Resource Metadata
	// document (RFC 9728). Included in WWW-Authenticate headers.
	ResourceMetadataURL string

	// RequiredScopes are checked on every request (global minimum).
	RequiredScopes []string

	// AllScopes is the complete set of scopes this server supports.
	// Included in WWW-Authenticate 401 headers for client scope selection.
	AllScopes []string

	// DPoP, when non-nil, accepts DPoP-bound tokens (RFC 9449, SEP-1932):
	// `Authorization: DPoP <token>` with a proof in the DPoP header, whose
	// key must match the token's cnf.jkt. A token carrying cnf is then
	// refused under the Bearer scheme, since dropping the proof is exactly
	// the downgrade §7.2 closes. Bearer tokens without cnf still pass
	// unless RequireDPoP is set. Nil (the default) leaves the validator
	// bearer-only and its behaviour unchanged.
	//
	// Build it with apiauth.NewDPoPProofValidator. Set DPoPConfig.BaseURL
	// to the scheme and host clients call whenever a proxy terminates TLS
	// or rewrites Host, or every proof fails its htu check. A NonceSource
	// plus NoncePolicy turns on the §9 nonce challenge. MountAuth
	// advertises the accepted algorithms in PRM.
	DPoP *apiauth.DPoPProofValidator

	// RequireDPoP refuses every Bearer presentation, so each request must
	// carry a DPoP-bound token and a proof. MountAuth advertises it as
	// dpop_bound_access_tokens_required. Ignored when DPoP is nil.
	RequireDPoP bool

	// TracerProvider optionally enables SEP-414 instrumentation of
	// token validation: a sub-span per JWKS key lookup plus
	// mcp.auth.* attributes (method / subject / issuer / scopes /
	// cache_hit) on the active dispatch span set up by
	// server.WithTracerProvider. Nil (or core.NoopTracerProvider{})
	// is the default — zero spans, zero attributes, zero allocation
	// added to the validation path. ext/auth depends on the core
	// abstraction only for its own spans.
	TracerProvider mcpcore.TracerProvider

	// OneauthTracerProvider opts oneauth's internal work (JWKS
	// HTTP fetch, refresh, signature verify, etc.) into emitting
	// its own spans, threading them through oneauth v0.1.14's
	// tracing surface via keys.WithTracerProvider on the
	// JWKSKeyStore. Nil = oneauth-internal work stays opaque (the
	// pre-v0.1.14 behavior); ext/auth's own auth.jwks_lookup span
	// still emits if TracerProvider above is set, just without
	// child spans showing oneauth's internal HTTP / parsing work.
	//
	// Pass commonotel.UnderlyingOTelTP(tp) when you want oneauth's
	// spans to share the same OTel pipeline as the rest of the
	// process — the typical production setup.
	//
	// Type is the OTel SDK's trace.TracerProvider directly (not
	// mcpkit's core.TracerProvider) because oneauth's API takes the
	// SDK type, and ext/auth already pulls OTel transitively
	// through oneauth v0.1.14.
	OneauthTracerProvider oteltrace.TracerProvider
}

// NewJWTValidator creates a JWTValidator backed by oneauth's JWT validation
// and JWKS key discovery. It doesn't check cfg: with an empty Audience and no
// AllowAnyAudience, Validate refuses every request.
func NewJWTValidator(cfg JWTConfig) *JWTValidator {
	var jwksOpts []keys.JWKSOption
	if cfg.OneauthTracerProvider != nil {
		jwksOpts = append(jwksOpts, keys.WithTracerProvider(cfg.OneauthTracerProvider))
	}
	ks := keys.NewJWKSKeyStore(cfg.JWKSURL, jwksOpts...)

	tp := cfg.TracerProvider
	if tp == nil {
		tp = mcpcore.NoopTracerProvider{}
	}

	return &JWTValidator{
		issuer:              cfg.Issuer,
		audience:            cfg.Audience,
		allowAnyAudience:    cfg.AllowAnyAudience,
		ks:                  ks,
		ResourceMetadataURL: cfg.ResourceMetadataURL,
		RequiredScopes:      cfg.RequiredScopes,
		AllScopes:           cfg.AllScopes,
		DPoP:                cfg.DPoP,
		RequireDPoP:         cfg.RequireDPoP,
		tp:                  tp,
	}
}

// Validate implements mcpcore.AuthValidator.
// Extracts the Bearer token, validates signature/issuer/audience/expiry via oneauth,
// checks required scopes, and stores the parsed claims for Claims(r) to return.
// Returns a 500 if the config has no Audience and no AllowAnyAudience.
func (v *JWTValidator) Validate(r *http.Request) error {
	v.claims.forget(r)
	if v.audience == "" && !v.allowAnyAudience {
		return errNoAudience
	}
	ctx := r.Context()

	// Stamp the auth method on the active dispatch span before any
	// branch that can early-return — even auth FAILURES should leave
	// the span carrying "we attempted JWT validation here." Noop
	// provider's SpanFromContext returns a no-op span, so SetAttribute
	// is a no-op when there's no active span; no nil-check needed.
	mcpcore.SpanFromContext(ctx).SetAttribute("mcp.auth.method", "jwt")

	// Extract the token, under the Bearer scheme or, when DPoP is wired,
	// the DPoP scheme.
	scheme, token := v.credentials(r)
	if token == "" {
		return v.unauthorized("missing or invalid Authorization header")
	}

	// Check token cache for a previously validated result (avoids redundant crypto).
	// The DPoP binding is checked on every request, cache hit or not: the
	// proof is per request, so a cached token says nothing about this one.
	if v.CacheTTL > 0 {
		tokenHash := hashToken(token)
		if cached, ok := v.tokenCache.Load(tokenHash); ok {
			if time.Now().Before(cached.expiry) {
				if err := v.enforceBinding(r, scheme, token, cnfJKT(cached.claims.Extra)); err != nil {
					return err
				}
				v.claims.store(r, cached.claims)
				v.stampClaimsAttrs(ctx, cached.claims, true)
				return nil
			}
			// Expired — remove and fall through to full validation
			v.tokenCache.Delete(tokenHash)
		}
	}

	// Validate JWT with kid-based JWKS key lookup. We use jwt.Parse directly
	// with a custom keyfunc because APIAuth.ValidateAccessTokenFull only supports
	// fixed keys, not kid-based KeyStore lookup needed for JWKS.
	parsed, err := jwt.Parse(token, v.jwksKeyFuncCtx(ctx))
	if err != nil {
		return v.unauthorized("invalid token: " + err.Error())
	}
	if !parsed.Valid {
		return v.unauthorized("invalid token")
	}

	mapClaims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return v.unauthorized("invalid claims")
	}

	// RFC 9068 §2.2 — JWT access-token validation: the issuer (iss) and
	// audience (aud) registered claims MUST match the expected values. The
	// exp and nbf claims (RFC 7519 §4.1.4 / §4.1.5) are enforced by jwt.Parse
	// above, which rejects an expired or not-yet-valid token before this point.
	// Verify issuer
	if v.issuer != "" {
		if iss, _ := mapClaims["iss"].(string); iss != v.issuer {
			return v.unauthorized("invalid issuer")
		}
	}

	// Verify audience (RFC 8707 resource indicator)
	if v.audience != "" {
		audOK := false
		switch aud := mapClaims["aud"].(type) {
		case string:
			audOK = aud == v.audience
		case []any:
			for _, a := range aud {
				if s, ok := a.(string); ok && s == v.audience {
					audOK = true
					break
				}
			}
		}
		if !audOK {
			return v.unauthorized(fmt.Sprintf("invalid audience: expected %q", v.audience))
		}
	}

	// Extract user ID
	userID, _ := mapClaims["sub"].(string)
	if userID == "" {
		return v.unauthorized("missing subject")
	}

	extract := v.ScopeExtractor
	if extract == nil {
		extract = DefaultScopeExtractor
	}
	scopes := extract(mapClaims)

	// RFC 9449 §7: a DPoP presentation needs a proof whose key matches
	// cnf.jkt, and a bound token is refused as a bearer token. This runs
	// before the scope check so a request with a bad proof learns nothing
	// about what its token could do.
	if err := v.enforceBinding(r, scheme, token, cnfJKT(mapClaims)); err != nil {
		return err
	}

	// Check required scopes
	if len(v.RequiredScopes) > 0 && !oacore.ContainsAllScopes(scopes, v.RequiredScopes) {
		ae := (&mcpcore.ScopeChallenge{Scopes: v.RequiredScopes}).AuthError(v.ResourceMetadataURL)
		ae.WWWAuthenticate = inScheme(scheme, ae.WWWAuthenticate)
		return ae
	}

	// Extract custom claims
	standardClaims := map[string]bool{
		"sub": true, "iss": true, "aud": true, "exp": true,
		"iat": true, "nbf": true, "jti": true, "type": true, "scopes": true,
		"scope": true, "scp": true,
	}
	customClaims := make(map[string]any)
	for k, v := range mapClaims {
		if !standardClaims[k] {
			customClaims[k] = v
		}
	}

	// SessionID — OIDC `sid` claim (issue 709). Empty when absent
	// (legacy issuers, non-OIDC tokens). Consumed by BCL fan-out to
	// match a revoked session to subscriptions / streams keyed on it.
	sid, _ := mapClaims["sid"].(string)

	// Build claims
	claims := &mcpcore.Claims{
		Subject:   userID,
		SessionID: sid,
		Scopes:    scopes,
		Extra:     customClaims,
	}
	if v.issuer != "" {
		claims.Issuer = v.issuer
	}
	if v.audience != "" {
		claims.Audience = []string{v.audience}
	}

	// Stamp the resolved principal info on the active dispatch span
	// once the claims are extracted. cache_hit=false because we just
	// did the full crypto path; the cache-hit branch above sets it to
	// true.
	v.stampClaimsAttrs(ctx, claims, false)

	v.claims.store(r, claims)

	// Store in TTL cache for subsequent requests with the same token.
	if v.CacheTTL > 0 {
		maxSize := v.CacheMaxSize
		if maxSize <= 0 {
			maxSize = 1000
		}
		tokenHash := hashToken(token)
		// Simple size bound: skip caching if over capacity (no eviction).
		count := 0
		v.tokenCache.Range(func(_ string, _ *cachedClaims) bool {
			count++
			return count < maxSize
		})
		if count < maxSize {
			v.tokenCache.Store(tokenHash, &cachedClaims{
				claims: claims,
				expiry: time.Now().Add(v.CacheTTL),
			})
		}
	}

	return nil
}

// hashToken returns the SHA-256 hex digest of a token string.
// Used as the cache key to avoid storing raw tokens in memory.
func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// Claims implements mcpcore.ClaimsProvider. It returns the claims from the last
// Validate(r), or nil if that call failed or never ran. Pass the same
// *http.Request to both. A copy, such as r.WithContext returns, has no claims
// until it is validated too.
func (v *JWTValidator) Claims(r *http.Request) *mcpcore.Claims {
	return v.claims.load(r)
}

// jwksKeyFuncCtx returns a jwt.Keyfunc closure that resolves the
// verification key for a JWT by looking up the kid header in the
// JWKS key store. The closure captures ctx so the JWKS lookup can
// span-wrap via the configured TracerProvider — jwt-go's Keyfunc
// signature has no ctx parameter, hence the closure.
//
// The auth.jwks_lookup sub-span wraps each GetKeyByKid call and
// surfaces both cache-hit and cache-miss latency through the OTel
// adapter — oneauth's JWKSKeyStore owns the HTTP fetch decision
// internally, so we measure the call to the store (which is what
// ext/auth's responsibility ends at), not the fetch itself. When
// oneauth grows its own observability (separate ticket), the
// store's internal HTTP work appears as a child of this span.
func (v *JWTValidator) jwksKeyFuncCtx(ctx context.Context) jwt.Keyfunc {
	return func(token *jwt.Token) (any, error) {
		kid, ok := token.Header["kid"].(string)
		if !ok || kid == "" {
			return nil, fmt.Errorf("missing kid header")
		}
		spanCtx, span := v.tp.StartSpan(ctx, "auth.jwks_lookup",
			mcpcore.Attribute{Key: "mcp.auth.jwks.kid", Value: kid},
		)
		rec, err := v.ks.GetKeyByKid(spanCtx, &keys.GetKeyByKidRequest{Kid: kid})
		if err != nil {
			span.RecordError(err)
			span.End()
			return nil, fmt.Errorf("key not found for kid %q: %w", kid, err)
		}
		span.End()
		// oneauth 0.1.9 (#217): GetKeyByKidResponse wraps a *KeyRecord rather
		// than inlining its fields. Access fields via Record.
		if rec == nil || rec.Record == nil {
			return nil, fmt.Errorf("key not found for kid %q", kid)
		}
		alg, _ := token.Header["alg"].(string)
		if alg != rec.Record.Algorithm {
			return nil, fmt.Errorf("algorithm mismatch: token has %s, key expects %s", alg, rec.Record.Algorithm)
		}
		return utils.DecodeVerifyKey(rec.Record.Key, rec.Record.Algorithm)
	}
}

// stampClaimsAttrs sets the mcp.auth.* attributes on the active
// dispatch span carried by ctx. Called from both the cache-hit fast
// path and the post-validation slow path. When no active span is
// present (Noop provider), SpanFromContext returns a no-op span and
// every SetAttribute is a no-op — single call site, no nil-check.
//
// cacheHit distinguishes the two callers: true from the cache-hit
// branch, false from the post-validation branch.
func (v *JWTValidator) stampClaimsAttrs(ctx context.Context, claims *mcpcore.Claims, cacheHit bool) {
	span := mcpcore.SpanFromContext(ctx)
	span.SetAttribute("mcp.auth.subject", claims.Subject)
	if claims.Issuer != "" {
		span.SetAttribute("mcp.auth.issuer", claims.Issuer)
	}
	if len(claims.Scopes) > 0 {
		span.SetAttribute("mcp.auth.scopes", strings.Join(claims.Scopes, ","))
	}
	if cacheHit {
		span.SetAttribute("mcp.auth.cache_hit", "true")
	} else {
		span.SetAttribute("mcp.auth.cache_hit", "false")
	}
}

// unauthorized returns an AuthError with 401 and a WWW-Authenticate header
// pointing to this server's PRM endpoint.
func (v *JWTValidator) unauthorized(msg string) *mcpcore.AuthError {
	return &mcpcore.AuthError{
		Code:            http.StatusUnauthorized,
		Message:         msg,
		WWWAuthenticate: v.challenge401(),
	}
}

// stringArrayClaim returns the claim as a []string when it is a JSON array of
// strings (the "scopes" / "scp" array shape oneauth, Okta, and Azure/Entra
// emit), or nil when the claim is absent or not a string array.
func stringArrayClaim(raw any) []string {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, s := range arr {
		if str, ok := s.(string); ok {
			out = append(out, str)
		}
	}
	return out
}

// scopeStr returns the claim as a string when it is one (the space-delimited
// "scope" / "scp" shape Keycloak and RFC 6749 issuers emit), else "".
func scopeStr(raw any) string {
	s, _ := raw.(string)
	return s
}

// Start begins background JWKS key refresh. Call this once at startup.
func (v *JWTValidator) Start() {
	v.ks.Start()
}

// Stop halts background JWKS key refresh.
func (v *JWTValidator) Stop() {
	v.ks.Stop()
}

// DefaultScopeExtractor reads scopes from whichever claim the issuer populated,
// covering the shapes we have observed in the wild:
//
//	"scopes": ["read", "write"]   oneauth array format
//	"scp":    ["read", "write"]   Okta / Azure AD / Entra array format
//	"scope":  "read write"        Keycloak / RFC 6749 space-delimited string
//	"scp":    "read write"        some IdPs emit scp as a space-delimited string
//
// First populated claim wins, in that order. Returns nil when none is present,
// which the caller treats the same as an empty scope set.
//
// This handles variation in *which claim* carries the scopes. It does not, and
// cannot, handle variation in what the scope values themselves look like: an
// issuer that emits structured values rather than free-form strings needs a
// deployment-specific mapping, which is what JWTValidator.ScopeExtractor is for.
func DefaultScopeExtractor(claims map[string]any) []string {
	if arr := stringArrayClaim(claims["scopes"]); arr != nil {
		return arr
	}
	if arr := stringArrayClaim(claims["scp"]); arr != nil {
		return arr
	}
	if s := scopeStr(claims["scope"]); s != "" {
		return strings.Fields(s)
	}
	if s := scopeStr(claims["scp"]); s != "" {
		return strings.Fields(s)
	}
	return nil
}
