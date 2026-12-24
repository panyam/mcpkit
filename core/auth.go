package core

import (
	"context"
	"errors"
	"net/http"
)

// ErrNoTokenYet is returned by a TokenSource.Token call when the source
// has no token to hand out yet and is deliberately deferring acquisition
// until the server tells it what scope to request.
//
// Lazy OAuth sources (e.g. auth.OAuthTokenSource) return this before any
// operation has triggered a 401: per RFC 6750 §3.1 a least-privilege
// client SHOULD acquire its token using the scope= from the most recent
// WWW-Authenticate challenge rather than a broader catalog (PRM
// scopes_supported), so the source waits for that challenge instead of
// pre-acquiring.
//
// The client transport treats ErrNoTokenYet specially: it sends the next
// request WITHOUT an Authorization header (rather than failing the
// request), lets the server respond with a 401 carrying the per-operation
// scope, and then drives acquisition through the auth-retry path. Any
// other error from Token is fatal to the request.
var ErrNoTokenYet = errors.New("no token yet: deferring acquisition until a server challenge selects the scope")

// Claims holds the authenticated identity extracted from a validated request.
// Populated by AuthValidators that also implement ClaimsProvider.
//
// Subject vs Tenant: Subject is the raw OAuth subject (the token's `sub`
// claim). Tenant is the multi-tenancy partition the subject belongs to,
// when the validator can derive one — for Keycloak, the realm name from
// the issuer URL. Single-tenant deployments leave Tenant empty.
//
// Consumers that need a string-form identity (session-binding, webhook
// canonical-key construction, audit logs that mention "who") should call
// the ext/auth helper auth.PrincipalFor(claims) rather than concatenating
// Tenant + Subject themselves — the encoding rule (separator character,
// empty-tenant fallback) lives in one place.
type Claims struct {
	// Subject is the authenticated principal's raw OAuth subject — the
	// token's `sub` claim, unmodified. Use auth.PrincipalFor(claims) for
	// a tenant-aware string identity.
	Subject string `json:"sub"`

	// SessionID is the OIDC `sid` claim (RFC 8417 / OIDC core § 2),
	// when present. Populated by validators that can extract it from
	// the token — JWTValidator reads `sid` directly from MapClaims;
	// IntrospectionValidator pulls it from the bearer JWT payload
	// without re-verifying (introspection already vouched). Empty
	// when the token carries no sid (legacy issuers, opaque tokens,
	// non-OIDC ASes).
	//
	// Consumed by Back-Channel Logout fan-out (panyam/mcpkit issue
	// 709) so a single AS-revoked session can be matched against
	// any application-level state keyed on it (webhook subscriptions,
	// long-running streams, cached lookups).
	SessionID string `json:"sid,omitempty"`

	// Tenant is the multi-tenancy partition the subject belongs to.
	// Empty for single-tenant deployments or validators that don't
	// expose a tenant concept. Populated by the IntrospectionValidator
	// from the introspection response's iss claim (Keycloak realm) and
	// by future tenant-aware validators.
	Tenant string `json:"tenant,omitempty"`

	// Issuer identifies the authorization server that issued the token.
	Issuer string `json:"iss"`

	// Audience lists the intended recipients of the token (RFC 8707).
	Audience []string `json:"aud"`

	// Scopes lists the granted scopes.
	Scopes []string `json:"scope"`

	// Extra holds additional claims not covered by the standard fields.
	Extra map[string]any `json:"extra,omitempty"`
}

// ClaimsProvider is an optional interface for AuthValidators that can extract
// identity claims from a validated request. Called only after Validate succeeds.
//
// Validators that only perform pass/fail checks (like bearerTokenValidator)
// do not need to implement this interface.
//
// Claims gets the same *http.Request that Validate accepted. Many requests can
// have the same token at once, so a validator that keeps claims between the
// two calls must key them by the request and never by the token.
//
// Don't return nil for a request that Validate accepted. The server refuses
// such a request with a 500, because the handler would have no identity to
// check. For an anonymous caller, return a Claims that says so.
type ClaimsProvider interface {
	Claims(r *http.Request) *Claims
}

// AuthClaims returns the authenticated identity from the context, or nil
// if no auth was configured or the validator does not provide claims.
//
// Usage in a tool handler:
//
//	func myHandler(ctx core.ToolContext, req core.ToolRequest) (core.ToolResponse, error) {
//	    claims := core.AuthClaims(ctx)
//	    if claims != nil {
//	        log.Printf("called by %s", claims.Subject)
//	    }
//	    // ...
//	}
func AuthClaims(ctx context.Context) *Claims {
	if sc := sessionFromContext(ctx); sc != nil && sc.claims != nil {
		return sc.claims
	}
	return statelessClaimsFromContext(ctx)
}

// HasScope checks if the context's authenticated claims include the given scope.
// Returns false if no claims are present.
func HasScope(ctx context.Context, scope string) bool {
	claims := AuthClaims(ctx)
	if claims == nil {
		return false
	}
	for _, s := range claims.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// GetScopes returns the scope set granted to the authenticated caller, or nil
// when no claims are attached to ctx. Consistent with HasScope, absent claims
// and present-but-empty scopes both yield nil — callers that need to
// distinguish "unauthenticated" from "authenticated but no scopes" must reach
// for AuthClaims directly.
func GetScopes(ctx context.Context) []string {
	claims := AuthClaims(ctx)
	if claims == nil {
		return nil
	}
	return claims.Scopes
}

// AuthValidator validates an HTTP request and returns claims on success.
type AuthValidator interface {
	Validate(r *http.Request) error
}

// AuthError is returned when authentication fails.
type AuthError struct {
	Code            int
	Message         string
	WWWAuthenticate string // optional WWW-Authenticate header value
}

func (e *AuthError) Error() string { return e.Message }

// AuthResponseHeaders is implemented by an auth error that needs response
// headers beyond WWW-Authenticate. The server's auth error writer finds it
// with errors.As and copies the headers onto the 401/403. The motivating case
// is the DPoP-Nonce header of an RFC 9449 §9 nonce challenge, which a client
// must read to retry.
//
// It is an interface rather than a field on AuthError so that a validator in
// a sub-module built against an older core can still carry headers: it wraps
// *AuthError in its own type and implements this method.
type AuthResponseHeaders interface {
	ResponseHeaders() http.Header
}

// TokenSource provides access tokens for the MCP client.
// Simple implementations return a static token; OAuth implementations
// handle the full flow including discovery, browser auth, and refresh.
type TokenSource interface {
	// Token returns a valid access token, refreshing if necessary.
	Token() (string, error)
}

// staticTokenSource is a TokenSource that always returns the same token.
type staticTokenSource struct {
	token string
}

func (s *staticTokenSource) Token() (string, error) { return s.token, nil }

// ScopeAwareTokenSource extends TokenSource with scope step-up capability.
// When the server returns 403 with required scopes in the WWW-Authenticate
// header, the client transport calls TokenForScopes to re-authenticate with
// broader permissions.
//
// Implementations that support interactive re-auth (like OAuthTokenSource)
// should implement this interface. Static tokens and implementations that
// cannot acquire new scopes need not implement it — the transport will
// return a ClientAuthError instead of retrying.
type ScopeAwareTokenSource interface {
	TokenSource
	// TokenForScopes invalidates the cached token and triggers a new
	// authorization flow with the given scopes merged into the existing set.
	TokenForScopes(scopes []string) (string, error)
}

// InvalidatingTokenSource extends TokenSource with an explicit
// cache-invalidation hook. Retry layers call Invalidate before
// re-calling Token to force the source to re-run discovery and any
// client-credential resolution — necessary when the upstream
// authorization server has changed (SEP-2352) or when a previously
// cached token has been rejected with 401.
//
// Without this hook, a TokenSource that caches an authInfo / DCR
// credentials pair will keep handing back the same stale token on
// every retry, defeating the retry. With it, the source has a defined
// moment to drop cached state.
//
// Optional — implementations that have no internal cache (static
// tokens, the simple Bearer wrapper) need not implement it.
// DoWithAuthRetry checks for the interface via type assertion.
type InvalidatingTokenSource interface {
	TokenSource
	// Invalidate drops cached discovery, client credentials, and any
	// cached access token. The next Token call MUST re-run the full
	// flow. Safe to call multiple times — implementations clear what
	// they have and otherwise no-op.
	Invalidate()
}

// ProofTokenSource extends TokenSource for sender-constrained tokens
// (RFC 9449 DPoP). A DPoP-bound token is refused under the Bearer scheme, and
// every request needs a fresh proof, so the transport hands each outgoing
// request to AuthorizeRequest instead of writing "Authorization: Bearer"
// itself.
//
// ObserveResponse sees every response, so the source can keep a DPoP-Nonce
// the server sends on any of them (RFC 9449 §8.2). It returns true when the
// response is a nonce challenge (401 with error="use_dpop_nonce" and a
// DPoP-Nonce header) that the source has absorbed. The transport then sends
// the same request once more with a fresh proof carrying that nonce. That
// retry sits outside the 401 refresh budget, because a nonce challenge says
// nothing about the token being stale.
//
// ext/auth's OAuthTokenSource implements it when given a DPoP key. Sources
// that do not implement it keep the Bearer path.
type ProofTokenSource interface {
	TokenSource
	// AuthorizeRequest sets the Authorization header, and any proof header,
	// for presenting token on req.
	AuthorizeRequest(req *http.Request, token string) error
	// ObserveResponse records any nonce in resp and reports whether req
	// should be resent because resp was a nonce challenge.
	ObserveResponse(req *http.Request, resp *http.Response) (retry bool)
}

// Extension is one extension's declaration, which the server renders into
// capabilities.extensions during initialize.
//
// SEP-2133 (Final) maps an extension identifier straight to its settings
// object, so ID becomes the map key and Settings becomes the value. The SEP
// defines no envelope and has nowhere to put spec-version or stability
// metadata, so mcpkit no longer carries either on the wire. Where an
// implementation wants to record which spec revision it tracks, the convention
// is a package-level constant in the extension's own package (see
// skills.SpecVersion).
type Extension struct {
	// ID is the extension identifier (e.g., "io.mcpkit/auth"). It is the key
	// under capabilities.extensions, never a field inside the value.
	ID string

	// Settings holds the extension's settings object, whose schema each
	// extension defines for itself. Nil means the extension declares no
	// settings, which reaches the wire as the empty object {}.
	Settings map[string]any

	// TopLevel holds capability keys the extension also declares at the top
	// level of capabilities, outside the extensions map. It exists for clients
	// that still read a declaration from where an extension lived before it
	// moved into Extension Negotiation, and is meant to be temporary: each use
	// should name the client it serves and when it can go.
	//
	// It adds a declaration and never moves one, so the extension still
	// appears under capabilities.extensions. A key that names a core
	// capability field (tools, resources, ...) is dropped rather than allowed
	// to replace it, whether or not the server set that field.
	TopLevel map[string]any
}

// ExtensionProvider is implemented by sub-modules to declare their extension.
// This is how mcpkit/auth registers itself without the core module knowing about auth.
type ExtensionProvider interface {
	Extension() Extension
}

// RefValidator is an optional interface that ExtensionProviders can implement
// to validate tool-to-resource references at server startup. The server calls
// ValidateRefs for each extension that implements this interface, passing all
// registered tools and the URIs of registered resources and templates.
// Returns a list of human-readable warning messages (empty if all refs resolve).
type RefValidator interface {
	ValidateRefs(tools []ToolDef, resourceURIs []string, templateURIs []string) []string
}
