# MCP Auth + Experimental Features, Design

## Overview

MCPKit implements the MCP Authorization specification (draft, based on OAuth 2.1 + RFC 9728) for enterprise deployment. This document covers the architecture, protocol flows, and extension/experimental marking system.

## Supported spec versions

mcpkit targets the **2025-11-25 MCP Authorization spec** and the in-flight **2026-07-28** draft, and additionally supports the **2025-03-26 spec's** legacy discovery shapes as a client-side fallback (issue 451, reversed from an earlier wontfix: the TypeScript SDK carries the same fallback, the tier-check conformance suite scores it, and deployed pre-PRM servers are still common enough to matter).

The discovery ladder in `ext/auth/discovery.go`:

1. `WWW-Authenticate` `resource_metadata` link, when the 401 provides one.
2. PRM well-known probes: path-based, then root (`/.well-known/oauth-protected-resource{path}`, then bare).
3. **Legacy (2025-03-26) fallback**, reached only when both PRM probes return a definitive **404**: fetch AS metadata at the origin's `/.well-known/oauth-authorization-server`; if that too is 404, synthesize the legacy default endpoints (`/authorize`, `/token`, `/register` at the origin, with S256 stamped so the PKCE gate passes on our own synthesized document). The result carries `MCPAuthInfo.LegacyDiscovery = true` and a nil `PRM`.

The no-downgrade rule is not a nicety: any non-404 PRM outcome (5xx, network error) aborts discovery instead of falling back, and a header-advertised `resource_metadata` URL never falls back at all. A modern server's auth flow cannot be walked down to endpoint-guessing by inducing a transient PRM failure. `TestDiscoverMCPAuth_NoLegacyFallbackOnPRMServerError` and `TestDiscoverMCPAuth_NoLegacyFallbackWhenHeaderAdvertisesPRM` pin this.

Note: this is distinct from MCP **protocol version** negotiation. mcpkit's `server.supportedProtocolVersions` includes `2024-11-05`, `2025-03-26`, `2025-11-25`, and `2026-07-28`. The protocol version field and the auth-flow shape are independent axes. The server side serves PRM only; the legacy shapes are client-side fallback, not something mcpkit servers emit.

## Design Principles

1. **Core module stays zero-auth-deps** - static bearer token validation works out of the box. JWT/OIDC/OAuth lives in `mcpkit/auth`, a separate Go sub-module that imports oneauth.
2. **Additive extensions** - auth is opt-in. Servers without auth config work exactly as before.
3. **Interface in core, implementation in sub-module** - the core defines contracts (`AuthValidator`, `ClaimsProvider`, `TokenSource`, `ExtensionProvider`); the auth sub-module provides concrete implementations.
4. **Thin adapter over oneauth** - `mcpkit/auth` wraps oneauth's generic OAuth/JWT/OIDC primitives rather than reimplementing them. Only MCP-specific protocol logic (WWW-Authenticate format, PRM orchestration) is implemented from scratch.

## Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│  mcpkit (core module, zero auth deps)                           │
│                                                                 │
│  INTERFACES:                     TYPES:                         │
│  ├─ AuthValidator                ├─ Claims                      │
│  ├─ ClaimsProvider               ├─ AuthError                   │
│  ├─ TokenSource                  ├─ Extension                   │
│  └─ ExtensionProvider            └─ Stability (enum)            │
│                                                                 │
│  CONCRETE (zero-dep):                                           │
│  └─ bearerTokenValidator         (existing, unchanged)          │
├─────────────────────────────────────────────────────────────────┤
│  mcpkit/auth (sub-module, depends on oneauth)                   │
│                                                                 │
│  IMPLEMENTATIONS:                                               │
│  ├─ JWTValidator        → implements AuthValidator+ClaimsProvider│
│  ├─ OAuthTokenSource    → implements TokenSource                │
│  ├─ ClientCredSource    → alias for client.ClientCredentialsSource│
│  └─ AuthExtension       → implements ExtensionProvider          │
│                                                                 │
│  ADAPTERS (wraps oneauth):                                      │
│  ├─ MountAuth()         → oneauth ProtectedResourceHandler      │
│  ├─ DiscoverMCPAuth()   → oneauth client.DiscoverAS             │
│  ├─ RequireScope()      → oneauth core.ContainsScope            │
│  ├─ RegisterClient      → re-export of client.RegisterClient    │
│  └─ ValidatePKCES256()  → MCP-specific PKCE S256 check          │
│                                                                 │
│  MCP-SPECIFIC (not in oneauth):                                 │
│  ├─ WWWAuth401/403()    → MCP resource_metadata parameter       │
│  ├─ ParseWWWAuth()      → client-side header parsing            │
│  └─ DefaultClientReg()  → MCP-specific DCR defaults             │
├─────────────────────────────────────────────────────────────────┤
│  oneauth (external module)                                      │
│  apiauth.APIAuth, keys.JWKSKeyStore, client.DiscoverAS,         │
│  client.LoginWithBrowser, client.ClientCredentialsToken,        │
│  client.RegisterClient, client.ValidateHTTPS, client.ValidateCIMDURL,│
│  client.ClientCredentialsSource, core.UnionScopes,              │
│  core.ContainsScope, apiauth.ProtectedResourceHandler, etc.     │
└─────────────────────────────────────────────────────────────────┘
```

### Why Claims/ClaimsProvider live in mcpkit core

They're the contract between the transport layer and tool handlers. oneauth has its own scattered identity model (`userID`, `scopes`, `customClaims` in separate context keys). `mcpkit.Claims` is a unified struct that adapters map into. If it lived in oneauth, mcpkit core would depend on oneauth, violating the zero-deps principle.

### Authorization vs WWW-Authenticate

- `Authorization: Bearer <token>` - **client → server** header: "here's my credential"
- `WWW-Authenticate: Bearer resource_metadata="...", scope="..."` - **server → client** header on 401/403: "you need auth, here's how to get it"

Standard `WWW-Authenticate: Bearer` is defined in RFC 6750. MCP adds a non-standard `resource_metadata=` parameter pointing to the Protected Resource Metadata endpoint, which is MCP protocol vocabulary. The builders in `mcpkit/auth` emit this MCP-specific format; the parser is also MCP-specific (extracts `resource_metadata`).

## Protocol Flows

### Flow A: Server-side JWT validation (every authenticated request)

```mermaid
sequenceDiagram
    participant C as Client
    participant T as Transport Layer
    participant CA as CheckAuth
    participant JV as JWTValidator (mcpkit/auth)
    participant OA as oneauth

    C->>T: POST /mcp, Authorization: Bearer jwt
    T->>CA: CheckAuth(r)
    CA->>JV: Validate(r)
    JV->>OA: jwt.Parse(jwt, jwksKeyFunc)
    OA-->>JV: JWKS kid lookup, verify
    Note right of JV: sig, iss, aud, exp OK<br/>check RequiredScopes<br/>(core.ContainsAllScopes)
    JV-->>CA: nil (success)
    CA->>JV: Claims(r)
    JV-->>CA: *Claims [Sub, Iss, Aud, Scopes]
    CA-->>T: (*Claims, nil)
    Note over T: contextWithSession(ctx, notify, logLevel, claims)<br/>dispatchWith(dispatcher, ctx, req)
    Note over T: Tool handler can call:<br/>mcpkit.AuthClaims(ctx)<br/>mcpkit.HasScope(ctx, "admin:write")<br/>auth.RequireScope(ctx, "admin:write")
```

`JWTValidator` and `IntrospectionValidator` keep the claims between `Validate(r)` and `Claims(r)` in
an entry keyed by the `*http.Request`. The key is a weak pointer, so the entry goes when the request
is garbage collected. Keying by token doesn't work: two requests with one token share the entry, and
one of them loses its claims (#1822). A wrapper must pass the same `*http.Request` to both calls.
`r.WithContext` returns a copy, and the copy has no claims.

`CheckAuth` answers 500 when `Claims(r)` returns nil after `Validate(r)` accepted the request.

### Flow B: Auth failure with WWW-Authenticate (401)

```mermaid
sequenceDiagram
    participant C as Client
    participant T as Transport Layer
    participant CA as CheckAuth
    participant JV as JWTValidator

    C->>T: POST /mcp (no token)
    T->>CA: CheckAuth(r)
    CA->>JV: Validate(r)
    JV-->>CA: *AuthError (Code:401, WWWAuthenticate:<br/>Bearer resource_metadata=".../.well-known/oauth-protected-resource/mcp")
    CA-->>T: (nil, *AuthError)
    Note over T: writeAuthError(w, err)<br/>Set WWW-Authenticate header<br/>http.Error(w, 401)
    T-->>C: HTTP 401<br/>WWW-Authenticate: Bearer resource_metadata="..."
```

### Flow C: Client-side OAuth (OAuthTokenSource, interactive)

```mermaid
sequenceDiagram
    participant MC as MCP Client
    participant OTS as OAuthTokenSource (mcpkit/auth)
    participant OA as oneauth
    participant AS as External AS

    MC->>OTS: Token()
    Note right of OTS: no cached token; acquisition is LAZY,<br/>Token() returns core.ErrNoTokenYet until a<br/>401/403 challenge arms it via TokenForScopes<br/>(issue 818). The steps below run on the<br/>armed call, so the challenge scope wins.

    rect rgb(240, 240, 255)
        Note over OTS: DiscoverMCPAuth(serverURL)
        Note over OTS: 1. GET PRM document -> authorization_servers + scopes_supported<br/>(discovery resolves endpoints only; it no longer pins scope)
    end

    OTS->>OA: client.DiscoverAS(issuerURL)
    OA->>AS: GET /.well-known/oauth-authorization-server
    AS-->>OA: token_endpoint, authorization_endpoint, ...
    OA-->>OTS: ASMetadata

    OTS->>OA: authClient.LoginWithBrowser(cfg)
    Note right of OA: 1. Generate PKCE verifier<br/>2. Start localhost:PORT<br/>3. Open browser to AS /authorize
    OA->>AS: Browser redirect to /authorize
    Note right of AS: 4. User authenticates
    AS-->>OA: Redirect to localhost:PORT/callback?code=XYZ
    OA->>AS: POST /token (code + code_verifier + resource)
    AS-->>OA: access_token, refresh_token
    OA-->>OTS: ServerCredential

    OTS-->>MC: "Bearer access_token"
    Note over MC,OTS: Subsequent calls: cached token,<br/>refreshes if expired
```

### Flow D: Client Credentials (ClientCredentialsSource, machine-to-machine)

```mermaid
sequenceDiagram
    participant A as MCP Agent
    participant CS as ClientCredSource (mcpkit/auth)
    participant OA as oneauth
    participant AS as External AS

    A->>CS: Token()
    CS->>OA: authClient.ClientCredentialsToken(id, secret, scopes)
    OA->>AS: POST /token<br/>grant_type=client_credentials<br/>client_id=..., client_secret=..., scope=...
    AS-->>OA: access_token, expires_in
    OA-->>CS: ServerCredential
    CS-->>A: "Bearer token"
```

### Flow E: Scope step-up (403 → re-auth with broader scopes)

```mermaid
sequenceDiagram
    participant C as Client
    participant S as MCP Server
    participant TH as Tool Handler

    C->>S: tools/call "admin-tool"<br/>Authorization: Bearer (scope=read)
    Note right of S: CheckAuth OK (token valid)
    S->>TH: dispatch to handler
    Note right of TH: auth.RequireScope(ctx, "admin:write")<br/>HasScope(ctx, "admin:write") = false
    TH-->>S: *AuthError (Code:403, WWWAuthenticate:<br/>Bearer error="insufficient_scope", scope="admin:write")
    S-->>C: JSON-RPC result with isError:true<br/>ErrorResult("insufficient_scope: admin:write")
    Note left of C: Client re-authenticates with<br/>scope=read+admin:write<br/>Retries with broader-scoped token
```

### Flow F: DPoP sender-constrained tokens (RFC 9449, SEP-1932)

Opt-in on both sides, because SEP-1932 is still draft and the auth WG has not yet chosen among
DPoP, mTLS and HTTP message signatures (#803). Without configuration every path above is
unchanged.

```mermaid
sequenceDiagram
    participant C as Client (OAuthTokenSource + DPoPKey)
    participant AS as Authorization Server
    participant S as MCP Server (JWTValidator + DPoP)

    C->>S: POST /mcp (no token yet, lazy source)
    S-->>C: 401 WWW-Authenticate: Bearer ..., DPoP algs="ES256 ...", resource_metadata=...
    C->>AS: /authorize with dpop_jkt, then /token with DPoP proof
    AS-->>C: access token with cnf.jkt = key thumbprint
    C->>S: POST /mcp<br/>Authorization: DPoP <token><br/>DPoP: proof(htm, htu, ath, jti)
    S-->>C: 401 DPoP error="use_dpop_nonce" + DPoP-Nonce (only if a NoncePolicy asks)
    C->>S: same request, fresh proof carrying the nonce
    Note right of S: proof verified, key matches cnf.jkt
    S-->>C: 200
```

**Where the work lives.** oneauth does the cryptography: `client.DPoPKey` mints proofs,
`client.WithDPoPKey` binds the token and refresh requests (and answers the authorization server's
nonce), and `apiauth.DPoPProofValidator.ConfirmResource` checks a resource proof. mcpkit wires
them in:

- `OAuthTokenSource.DPoPKey` hands the key to the AuthClient and implements
  `core.ProofTokenSource`. The transport's `DoWithAuthRetry` calls `AuthorizeRequest` in place of
  writing `Bearer`, and answers a `use_dpop_nonce` from the MCP server once, below the 401 budget.
  It sits below because a lazy source spends that budget on the discovery 401, and the very next
  attempt is the one a nonce-requiring server challenges.
- `JWTConfig.DPoP` / `RequireDPoP` make `JWTValidator` accept the `DPoP` scheme, check the proof
  against `cnf.jkt` on every request (the token cache does not skip it), and refuse a bound token
  presented as `Bearer`. Errors come back as `DPoP` challenges, and an insufficient-scope 403 uses
  the scheme the client presented. The `DPoP-Nonce` header rides on the error through
  `core.AuthResponseHeaders`, which `ext/auth` satisfies by method set so it builds against an
  older core.
- `MountAuth` adds `dpop_signing_alg_values_supported` (and `dpop_bound_access_tokens_required`
  with `RequireDPoP`) to PRM.

`JWTValidator` repeats the binding rules of oneauth's `APIMiddleware.enforceBinding` rather than
calling it, because the JWT path here does its own kid-based JWKS validation.

**Not covered yet.** `IntrospectionValidator` and `RequireScope` / the scope middleware still speak
`Bearer` only. `ClientCredentialsTokenSource`, `JWTBearerTokenSource` and
`EnterpriseManagedTokenSource` have no DPoP key. Upstream's server-leg suite (conformance PR 395)
is not merged, so the server side is graded by this module's unit tests alone.

## Extension and Experimental Marking

MCPKit uses a dual-layer system for marking feature maturity:

### Extension-level (in initialize response)

Extensions declare their spec version and stability:

```go
type Extension struct {
    ID          string         `json:"id"`          // e.g. "io.mcpkit/auth"
    SpecVersion string         `json:"specVersion"` // e.g. "2025-06-18-draft"
    Stability   Stability      `json:"stability"`   // experimental, stable, deprecated
    Config      map[string]any `json:"config,omitempty"`
}
```

Advertised in `initialize` response:
```json
{
  "capabilities": {
    "tools": {},
    "extensions": {
      "io.mcpkit/auth": {
        "specVersion": "2025-06-18-draft",
        "stability": "experimental"
      }
    }
  }
}
```

The `ExtensionProvider` interface allows sub-modules to declare their extension without the core module knowing about them:

```go
type ExtensionProvider interface {
    Extension() Extension
}
```

### Tool-level (in tools/list, resources/list, prompts/list)

Individual tools, resources, and prompts can be annotated:

```go
type ToolDef struct {
    Name        string         `json:"name"`
    Description string         `json:"description"`
    InputSchema any            `json:"inputSchema"`
    Annotations map[string]any `json:"annotations,omitempty"`
}
```

Convention: `{"experimental": true}` marks an individual item.

### Sub-module advantage

`mcpkit/auth` is a separate Go module. It implements `ExtensionProvider` and declares its own stability. Users who `go get mcpkit/auth` explicitly opt into experimental auth. The extension metadata tells clients the spec version and stability level.

## Core Types

### Interfaces (in mcpkit core)

```go
// AuthValidator validates an HTTP request (existing, unchanged).
type AuthValidator interface {
    Validate(r *http.Request) error
}

// ClaimsProvider is optionally implemented by AuthValidators that extract identity.
type ClaimsProvider interface {
    Claims(r *http.Request) *Claims
}

// TokenSource provides access tokens for the MCP client.
type TokenSource interface {
    Token() (string, error)
}

// ExtensionProvider declares a protocol extension with maturity metadata.
type ExtensionProvider interface {
    Extension() Extension
}
```

### Types (in mcpkit core)

```go
type Claims struct {
    Subject  string         `json:"sub"`
    Issuer   string         `json:"iss"`
    Audience []string       `json:"aud"`
    Scopes   []string       `json:"scope"`
    Extra    map[string]any `json:"extra,omitempty"`
}

type AuthError struct {
    Code            int
    Message         string
    WWWAuthenticate string // optional WWW-Authenticate header value
}
```

### Implementations (in mcpkit/auth)

| Type | Implements | Wraps (oneauth) |
|------|-----------|----------------|
| `JWTValidator` | `AuthValidator` + `ClaimsProvider` | `jwt.Parse` with JWKS keyfunc (`JWKSKeyStore.GetKeyByKid`) |
| `OAuthTokenSource` | `TokenSource` | `client.LoginWithBrowser` + `client.DiscoverAS` |
| `ClientCredentialsTokenSource` | `TokenSource` + `ScopeAwareTokenSource` | `client.ClientCredentialsSource` (basic and `private_key_jwt` per SEP-1046) |
| `EnterpriseManagedTokenSource` | `TokenSource` + `ScopeAwareTokenSource` | `client.TokenExchange` (RFC 8693) → `client.JwtBearerGrant` (RFC 7523 §2.1), two-stage chain per SEP-990 |
| `AuthExtension` | `ExtensionProvider` | (none - declares MCP auth extension metadata) |

## Server Usage

```go
import (
    "github.com/panyam/mcpkit"
    "github.com/panyam/mcpkit/auth"
)

// Create JWT validator
validator := auth.NewJWTValidator(auth.JWTConfig{
    JWKSURL:             "https://auth.example.com/.well-known/jwks.json",
    Issuer:              "https://auth.example.com",
    Audience:            "https://mcp.example.com", // required (RFC 8707)
    ResourceMetadataURL: "https://mcp.example.com/.well-known/oauth-protected-resource/mcp",
})

// Create server with auth
srv := mcpkit.NewServer(
    mcpkit.ServerInfo{Name: "my-mcp", Version: "1.0"},
    mcpkit.WithAuth(validator),
    mcpkit.WithExtension(auth.AuthExtension{}),
)

// Mount MCP handler + auth endpoints
mux := http.NewServeMux()
mux.Handle("/mcp", srv.Handler(mcpkit.WithStreamableHTTP(true)))
auth.MountAuth(mux, auth.AuthConfig{
    ResourceURI:          "https://mcp.example.com",
    AuthorizationServers: []string{"https://auth.example.com"},
    ScopesSupported:      []string{"tools:read", "tools:call", "admin:write"},
    MCPPath:              "/mcp",
})
```

Both validators need an `Audience`. Without one they refuse every request with a 500 that says what
to set. Some authorization servers put no audience in their tokens. Keycloak is one, until you add an
audience mapper to each client. If you can't add one, set `AllowAnyAudience: true`. The server then
accepts any valid token from the issuer, including one issued for a different API.

To accept DPoP-bound tokens (Flow F), give the validator a proof validator and pass it to
`MountAuth` as `AuthConfig.Validator` so PRM advertises it. `BaseURL` is the scheme and host
clients call, which the proof's `htu` is checked against:

```go
validator := auth.NewJWTValidator(auth.JWTConfig{
    // ...JWKSURL, Issuer, Audience, ResourceMetadataURL as above...
    DPoP: apiauth.NewDPoPProofValidator(apiauth.DPoPConfig{BaseURL: "https://mcp.example.com"}),
    // RequireDPoP: true, // refuse Bearer presentations outright
})
```

## Client Usage

```go
// Static bearer token (simple)
client := mcpkit.NewClient(serverURL, info,
    mcpkit.WithClientBearerToken("my-token"),
)

// OAuth interactive (browser-based)
client := mcpkit.NewClient(serverURL, info,
    mcpkit.WithTokenSource(auth.NewOAuthTokenSource(auth.OAuthConfig{
        ServerURL: serverURL,
        ClientID:  "my-client",
        Scopes:    []string{"tools:call"},
    })),
)

// DPoP-bound OAuth (RFC 9449). The key must outlive the tokens bound to it.
key, _ := oneauthclient.NewDPoPKey()
client := mcpkit.NewClient(serverURL, info,
    mcpkit.WithTokenSource(&auth.OAuthTokenSource{ServerURL: serverURL, DPoPKey: key}),
)

// Machine-to-machine (client credentials)
client := mcpkit.NewClient(serverURL, info,
    mcpkit.WithTokenSource(auth.NewClientCredentialsSource(auth.ClientCredConfig{
        TokenEndpoint: "https://auth.example.com/token",
        ClientID:      "service-account",
        ClientSecret:  "secret",
        Scopes:        []string{"tools:call"},
    })),
)
```

## Spec Compliance Checklist (MCP 2025-11-25)

Source: https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization

### Inline spec-marker convention (issue 504)

Every ext/auth site that implements a spec-mandated clause carries an inline
comment citing the clause, in one of three forms:

- `// RFC NNNN §X.Y - …` for a consumed RFC (7591 DCR, 8414 AS metadata,
  8707 resource indicators, 9068 JWT access tokens, 9207 iss, 9728 PRM, …)
- `// MCP-Auth §X.Y - …` for the MCP authorization spec (§C6-style checklist
  letters allowed)
- `// SEP-NNNN - …` for an MCP SEP

The markers travel with the code, so `grep -rE "// (RFC|MCP-Auth|SEP-) [0-9]"
ext/auth/` reconstructs the clause→site mapping that
[`conformance/AUTH_SPEC_COVERAGE.md`](../../../conformance/AUTH_SPEC_COVERAGE.md)
records by `file:line` (which drifts). `just check-auth-markers` asserts that
every matrix row citing an ext/auth site has its inline marker, so the matrix
stays accurate as the code moves. When you add a matrix row, add the marker;
when you touch a spec-mandated site, cite the clause inline.

### Server-side (MCP server as OAuth resource server)

| # | Requirement | Status | Notes |
|---|-------------|--------|-------|
| S1 | Implement OAuth 2.0 Protected Resource Metadata (RFC 9728) | Phase 2 | `MountAuth` via oneauth `NewProtectedResourceHandler` |
| S2 | PRM document MUST include `authorization_servers` field | Phase 2 | Via `AuthConfig.AuthorizationServers` |
| S3 | Implement at least one PRM discovery: WWW-Authenticate header OR well-known URI | Phase 2 | Both: `JWTValidator` returns WWW-Authenticate, `MountAuth` serves well-known |
| S4 | SHOULD include `scope` in WWW-Authenticate header | Phase 2 | `WWWAuth401(url, scopes...)` |
| S5 | Validate access tokens per OAuth 2.1 Section 5.2 | Done | `JWTValidator` uses `jwt.Parse` with JWKS keyfunc for kid-based key lookup |
| S6 | MUST validate tokens were issued specifically for this server (audience per RFC 8707) | Phase 2 | `JWTConfig.Audience` and `IntrospectionConfig.Audience` (array-aware). Required: a validator without one refuses every request, unless `AllowAnyAudience` is set |
| S7 | Invalid/expired tokens → HTTP 401 | Done | `CheckAuth` + `writeAuthError` |
| S8 | MUST NOT accept or transit tokens from other issuers | Phase 2 | `JWTConfig.Issuer` and `IntrospectionConfig.Issuer`. Leaving either empty turns the check off |
| S9 | MUST NOT pass through client tokens to upstream services | N/A | Application responsibility |
| S10 | Insufficient scope → HTTP 403 with `error="insufficient_scope"` | Phase 2 | `RequireScope` returns `AuthError{Code:403, WWWAuthenticate: WWWAuth403(...)}` |
| S11 | 403 SHOULD include `scope`, `resource_metadata`, `error_description` | Phase 2 | `WWWAuth403` builder |
| S12 | MUST use `Authorization: Bearer` header (not query string) | Done | `bearerTokenValidator` + `JWTValidator` read header only |
| S13 | Auth MUST be included in every HTTP request (even same session) | Done | Both transports call `CheckAuth` on every request |

### Client-side (MCP client as OAuth client)

| # | Requirement | Status | Notes |
|---|-------------|--------|-------|
| C1 | MUST support PRM discovery via both WWW-Authenticate header and well-known URI | Done | `DiscoverMCPAuth` - probes server, parses header, falls back to well-known |
| C2 | MUST use resource_metadata from WWW-Authenticate when present, fallback to well-known | Done | `DiscoverMCPAuth` step 2-3 |
| C3 | Well-known fallback: try path-based first, then root | Done | `DiscoverMCPAuth` - `/.well-known/oauth-protected-resource/<path>` then root |
| C4 | MUST support both OAuth AS metadata (RFC 8414) and OIDC discovery | Done | oneauth `client.DiscoverAS` with full fallback chain |
| C5 | AS metadata fallback chain (3 URLs for path, 2 for no-path) | Done | oneauth `client.DiscoverAS` |
| C6 | Client registration priority: pre-registered > CIMD > DCR > prompt user | Done | `OAuthTokenSource.resolveClientID()` |
| C7 | SHOULD support Client ID Metadata Documents | Done | `OAuthTokenSource.ClientMetadataURL` + `client.ValidateCIMDURL` (oneauth) |
| C8 | CIMD: client_id URL MUST use https, contain path, match document URL | Done | `client.ValidateCIMDURL` (oneauth/client/validation.go) |
| C9 | MAY support Dynamic Client Registration (RFC 7591) | Done | `client.RegisterClient` (oneauth) + `OAuthTokenSource.EnableDCR` |
| C10 | MUST implement PKCE with S256 | Done | oneauth `LoginWithBrowser` uses S256 PKCE |
| C11 | MUST verify PKCE support in AS metadata (`code_challenge_methods_supported`) | Done | `ValidatePKCES256` in `token_source.go` |
| C12 | If `code_challenge_methods_supported` absent → MUST refuse to proceed | Done | `ValidatePKCES256` returns error |
| C13 | MUST include `resource` parameter in both auth and token requests (RFC 8707) | Done | `BrowserLoginConfig.Resource = ServerURL` |
| C14 | MUST send `resource` parameter regardless of AS support | Done | Always set in `OAuthTokenSource.Token()` |
| C15 | MUST use `Authorization: Bearer` header (not query string) | Done | `setAuthHeader` in client transports |
| C16 | Auth MUST be included in every HTTP request | Done | Both client transports inject on every call/notify |
| C17 | MUST NOT send tokens to servers other than the intended audience | Done | Token bound to specific `OAuthTokenSource.ServerURL` |
| C18 | Scope selection: use WWW-Authenticate scope > scopes_supported > omit | Done | Lazy acquisition (issue 818): `OAuthTokenSource.Token()` defers with `core.ErrNoTokenYet` until a 401/403 challenge arms it via `TokenForScopes`, so the per-operation challenge scope wins; falls back to `info.PRM.ScopesSupported` only when the challenge carries no `scope=`; omits when both empty |
| C19 | SHOULD implement step-up auth (re-auth on 403 insufficient_scope) | Done | `doWithAuthRetry` + `ScopeAwareTokenSource.TokenForScopes` in client transport |
| C20 | SHOULD implement retry limits for scope step-up | Done | Max 1 retry per status code (401 + 403) in `doWithAuthRetry` |
| C21 | SHOULD use and verify state parameters | Done | oneauth `LoginWithBrowser` generates random state |
| C22 | MUST have redirect URIs registered with AS | Done | Via CIMD or DCR |
| C23 | Secure token storage | Done | oneauth `CredentialStore` |

### Security requirements

| # | Requirement | Status | Notes |
|---|-------------|--------|-------|
| X1 | All AS endpoints MUST be HTTPS | Done | `client.ValidateHTTPS` (oneauth/client/validation.go, localhost exempt) |
| X2 | Redirect URIs MUST be localhost or HTTPS | Done | oneauth `LoginWithBrowser` uses localhost |
| X3 | Refresh token rotation for public clients | Done | AS responsibility, client stores new tokens via `CredentialStore` |
| X4 | Short-lived access tokens | N/A | AS configuration |
| X5 | Secure token storage | Done | oneauth `CredentialStore` (filesystem) |

## oneauth Integration Map

| mcpkit/auth component | oneauth function | oneauth file |
|---|---|---|
| JWTValidator.Validate | `jwt.Parse` + `keys.JWKSKeyStore.GetKeyByKid` | `keys/jwks_keystore.go` |
| JWTValidator (keys) | `keys.NewJWKSKeyStore` | `keys/jwks_keystore.go` |
| MountAuth (PRM) | `apiauth.NewProtectedResourceHandler` | `apiauth/protected_resource.go` |
| MountAuth (AS metadata) | `apiauth.NewASMetadataHandler` | `apiauth/as_metadata.go` |
| RequireScope | `core.ContainsScope` | `core/scopes.go` |
| OAuthTokenSource (discovery) | `client.DiscoverAS` | `client/discovery.go` |
| OAuthTokenSource (auth) | `client.AuthClient.LoginWithBrowser` | `client/browser_login.go` |
| ClientCredentialsSource | `client.AuthClient.ClientCredentialsToken` | `client/client.go` |
| JWT minting (tests) | `apiauth.CreateAccessToken` | `apiauth/auth.go` |
| Introspection (optional) | `apiauth.IntrospectionValidator` | `apiauth/introspection_client.go` |

## File Layout

```
mcpkit/
  auth.go                   # Claims, ClaimsProvider, TokenSource, Extension, Stability, ExtensionProvider
  server.go                 # AuthError (evolved), CheckAuth (evolved), writeAuthError, WithExtension
  logging.go                # sessionCtx.claims, contextWithSession (evolved)
  transport.go              # Auth check on SSE GET (gap fix)
  streamable_transport.go   # Auth check on DELETE (gap fix)
  dispatch.go               # Extensions in handleInitialize
  tool.go                   # Annotations on ToolDef
  resource.go               # Annotations on ResourceDef, ResourceTemplate
  prompt.go                 # Annotations on PromptDef
  client.go                 # TokenSource, WithClientBearerToken, WithTokenSource, header injection
  auth/
    go.mod                  # github.com/panyam/mcpkit/auth
    extension.go            # AuthExtension (ExtensionProvider)
    jwt_validator.go        # JWTValidator (AuthValidator + ClaimsProvider)
    server_auth.go          # MountAuth, AuthConfig
    www_authenticate.go     # WWWAuth401, WWWAuth403, ParseWWWAuthenticate
    scopes.go               # RequireScope
    token_source.go         # OAuthTokenSource, ClientCredentialsSource
    discovery.go            # DiscoverMCPAuth, MCPAuthInfo
  tests/
    e2e/                    # E2E auth tests (separate Go module)
      testenv_test.go       # TestEnv: oneauth TestAuthServer + mcpkit MCP server
      jwt_validation_test.go # 8 tests: valid, expired, wrong iss/aud, tampered
      transport_auth_test.go # 5 tests: Streamable + SSE auth enforcement
      scope_test.go         # 4 tests: RequireScope allowed/denied
      prm_test.go           # 3 tests: PRM well-known endpoints
      www_authenticate_test.go # 3 tests: 401/403 header format
    keycloak/               # Keycloak interop tests (separate Go module)
      realm.json            # mcpkit-test realm (RS256, 2 clients, test user)
      interop_test.go       # 7 tests: Keycloak JWT → mcpkit JWTValidator
```

## Testing

Auth is tested at three levels:

1. **Unit tests** (`auth_test.go`, `auth/www_authenticate_test.go`) - mock validators, claims propagation, header format.
2. **E2E tests** (`tests/e2e/`) - real oneauth AS (in-process via `testutil.TestAuthServer`) + real mcpkit MCP server with JWTValidator. RS256 JWTs validated through JWKS. 22 tests covering JWT validation, transport auth, scopes, PRM, WWW-Authenticate.
3. **Keycloak interop** (`tests/keycloak/`) - real Keycloak instance (Docker) issuing tokens validated by mcpkit. 7 tests. Skips gracefully without Docker.

### Scope format compatibility

JWTValidator reads scopes from both formats:
- `"scopes": ["read", "write"]` - oneauth array format
- `"scope": "read write"` - Keycloak/RFC 6749 space-delimited string

This was discovered during Keycloak interop testing (oneauth#68).

### JWT algorithm performance

MCPKit's JWTValidator supports any algorithm the JWKS key store provides (RS256, ES256, EdDSA, etc.). For new deployments, **ES256 (ECDSA P-256) is recommended** over RS256 (RSA-2048) for three reasons:

1. **Verification speed**: ES256 verification is roughly 10x faster than RS256 on modern hardware (~0.01ms vs ~0.1ms per verify). In MCP agent loops with rapid sequential tool calls, this compounds - at 1000 RPS with 10 tool calls per agent turn, RS256 burns ~100ms/s of CPU on signature verification vs ~10ms/s for ES256.

2. **Key size**: ES256 public keys are 64 bytes vs 256 bytes for RSA-2048. Smaller JWKS responses, faster key rotation.

3. **Token size**: ES256 signatures are 64 bytes vs 256 bytes for RS256. Smaller JWTs mean smaller `Authorization` headers on every request.

The validated-token cache (`JWTValidator.CacheTTL`) mitigates verification cost for repeated tokens in steady-state. But cold starts, cache misses, and high-cardinality token scenarios (many distinct users) still hit the verification path, where ES256 has a clear advantage.

**Caveat**: RS256 remains the default signing algorithm in most identity providers (including Keycloak, as configured in our test realm). Switching to ES256 requires explicit authorization server configuration. Consult your IdP documentation for key generation and algorithm settings.

## Tracing (SEP-414 P6, issue 658)

`JWTConfig.TracerProvider` opts the validator into SEP-414 instrumentation. Nil (or `core.NoopTracerProvider{}`, the default) means zero spans, zero attributes, zero allocation added, and zero compile-time dependency on `ext/otel`; the validator codes against `core.TracerProvider` only.

What's emitted when a `TracerProvider` is wired:

- **`auth.jwks_lookup` sub-span** - wraps each `JWKSKeyStore.GetKeyByKid` call from `jwksKeyFuncCtx`. Carries the `mcp.auth.jwks.kid` attribute. Surfaces both cache-hit and cache-miss latency through the OTel adapter. oneauth's `JWKSKeyStore` owns the internal HTTP fetch decision, so we measure the call to the store (where `ext/auth`'s responsibility ends), not the fetch itself.

- **`mcp.auth.*` attributes on the active dispatch span** (the outer span the SEP-414 P2 trace middleware started; reached via `core.SpanFromContext(r.Context())`):
  - `mcp.auth.method = "jwt"` - set unconditionally at the top of `Validate`, even on failure paths, so a failed auth still shows up as "we attempted JWT validation here".
  - `mcp.auth.subject` - the `sub` claim of the validated JWT.
  - `mcp.auth.issuer` - the `iss` claim.
  - `mcp.auth.scopes` - comma-joined granted scopes (one searchable attribute in Tempo's TraceQL; per-element indexing reserved for if/when consumers ask).
  - `mcp.auth.cache_hit` - `"true"` on token-cache fast-path hits, `"false"` after a full validation. Both branches emit so cache effectiveness is visible without a separate metric.

When no active dispatch span is present (auth running outside a traced path), `core.SpanFromContext` returns a no-op span and every `SetAttribute` is a no-op, so no nil-checking is required at the call site.

### oneauth-side tracing (v0.1.14+)

`JWTConfig.OneauthTracerProvider` opts oneauth's own internal work (JWKS HTTP fetch, refresh, key parsing, signature verify) into emitting spans via the OTel SDK `TracerProvider` you supply. Threads through `keys.WithTracerProvider` on the `JWKSKeyStore` constructor (oneauth v0.1.14 added the option). Nil keeps oneauth's internal work opaque. `ext/auth` still emits its own `auth.jwks_lookup` span, just without child spans showing what oneauth was doing inside.

Typical wiring against the standard examples telemetry helper:

```go
tp, shutdown, err := commonotel.SetupTelemetry(ctx, ...)
defer shutdown(ctx)

validator := auth.NewJWTValidator(auth.JWTConfig{
    JWKSURL:               jwksURL,
    Issuer:                issuer,
    Audience:              audience,
    TracerProvider:        tp,                                  // ext/auth's own spans
    OneauthTracerProvider: commonotel.UnderlyingOTelTP(tp),     // oneauth's spans, same OTel pipeline
})
```

`commonotel.UnderlyingOTelTP` extracts the OTel `TracerProvider` that `SetupTelemetry` constructed internally, needed because oneauth's API takes the OTel SDK type directly, not mcpkit's `core.TracerProvider` abstraction. When `tp` is the Noop provider (EXPORTER=""), `UnderlyingOTelTP` returns nil and oneauth's options no-op cleanly.

End-to-end trace shape with both wired:

```
client.tools/call          (mcpkit/client)
└─ server.tools/call       (mcpkit/server, parent via _meta.traceparent)
   ├─ auth.jwks_lookup     (ext/auth, child of dispatch span)
   │  └─ oneauth.jwks.refresh
   │     └─ oneauth.jwks.key_lookup
   └─ tool handler work
```

Tracked in panyam/oneauth#254 (closed by oneauth PR 256, released as v0.1.14).

### Documented limitation: transport-level 401 is not traced

If the streamable transport rejects a request before the dispatch span starts (e.g., a malformed `Authorization` header caught at transport setup), the rejection happens **before** the SEP-414 P2 trace middleware runs, so there's no active span to decorate and no parent for an `auth.*` sub-span. That 401 is invisible in trace data today. Adding a transport-level span purely for rejected auth would change the spine semantics of "one inbound span per JSON-RPC dispatch", so it is deferred until a real adopter reports it as a missing signal.

### What's deliberately deferred

- **`auth.introspect` sub-span (RFC 7662 token introspection)** - no introspection validator exists in `ext/auth` today. Will land when that surface does.
- **`auth.oauth_exchange` sub-span** - outbound OAuth token-exchange flow (`client_credentials.go` / `enterprise_managed.go`) is a client-side `TokenSource` path with its own instrumentation arc.
- **Outbound `traceparent` HTTP header on the JWKS fetch** - `keys.JWKSKeyStore` (in oneauth) owns the HTTP call, so ext/auth can't inject `traceparent` without an oneauth-side option. Tracked as a separate oneauth ticket; once landed, oneauth-internal work appears as a child of the `auth.jwks_lookup` span we already emit.
- **`scope_middleware.go` (`auth.NewToolScopeMiddleware`)** - scope enforcement is a separate concern from token validation; a follow-up ticket can decorate its decision points with `mcp.auth.scope.required` / `mcp.auth.scope.granted` attributes.
