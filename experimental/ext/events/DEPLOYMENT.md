# Deployment Notes — `experimental/ext/events`

Operational guidance for running an MCP Events server with webhook delivery in private-cloud environments. Focused on the questions that come up when production WAFs and firewall teams get involved.

This is a living document — the events extension itself is experimental, and so are some of the deployment patterns. Where mcpkit ships partial implementation (e.g., `ValidateWebhookURL`'s loopback handling), this doc calls out what to add for production.

## Direction of traffic

Webhook delivery is **server → client**. The MCP server (your `events.WebhookRegistry`) is the HTTP *client*; the receiver URL is the HTTP *server*.

```
                                                   private cloud
                                                  ┌────────────────────┐
                                                  │                    │
  ┌──────────────┐         (1) events/subscribe   │  ┌──────────────┐  │
  │              │  ───────────────────────────►  │  │  Receiver    │  │
  │  MCP Host    │                                │  │  (HTTPS in)  │  │
  │  (host app)  │  ◄───────────────────────────  │  │              │  │
  │              │     refreshBefore, secret      │  └──────▲───────┘  │
  └──────┬───────┘                                │         │ POST     │
         │                                        │         │ + HMAC   │
         │ runs on / behind                       │         │          │
         ▼                                        │  ┌──────┴───────┐  │
  ┌──────────────┐         (2) POST events        │  │     WAF      │  │
  │              │  ───────────────────────────►  │  │  (allowlist) │  │
  │  MCP Server  │   X-MCP-Signature, ...         │  └──────▲───────┘  │
  │  + events    │                                │         │          │
  │  WebhookReg  │                                │         │ HTTPS    │
  │              │                                │         │          │
  └──────────────┘                                │         │          │
                                                  └─────────┼──────────┘
        ▲                                                   │
        │ public internet                                   │
        └───────────────────────────────────────────────────┘
```

Implications for firewalls:

- The MCP server needs **outbound** internet egress to reach receiver URLs. No inbound webhook traffic to the MCP server itself.
- The receiver lives **inside the customer's network**, behind their WAF. The WAF must allow the MCP server's source IPs to reach it.
- Subscribers (browsers, agents, etc.) connect to the MCP server over MCP's normal Streamable HTTP transport — that's a separate flow.

## What to put in your WAF

For deployments where the receiver sits behind a WAF, the rules need to allow webhook deliveries through. Recommended allowlist:

| Field | Value | Why |
|---|---|---|
| **Method** | `POST` | All deliveries are POSTs |
| **Path** | Whatever the subscriber registered (`callback_url`) | The MCP server POSTs to exactly this URL |
| **Source IP** | The MCP server's egress IPs | Restrict to known issuers |
| **Headers required** | `Content-Type: application/json` + the signature pair (see below) | Reject unsigned requests at the edge |
| **Headers (StandardWebhooks mode, default)** | `webhook-id` + `webhook-timestamp` + `webhook-signature` (`v1,<base64>`) | Per [standardwebhooks.com](https://www.standardwebhooks.com/) |
| **Headers (MCPHeaders mode, opt-in)** | `X-MCP-Signature` (`sha256=<hex>`) + `X-MCP-Timestamp` (unix seconds) | The pre-r3167245184 default; opt-in for callers that already wired against this shape |
| **Body size** | Reasonable cap (1 MB is plenty for almost any event payload) | Limit DoS surface |
| **Rate limit** | Per source IP, generous (≥ 100 r/s) | Bursts happen during reconnects + identity-mode rebroadcasts |

Don't reject based on User-Agent — mcpkit uses Go's default `net/http` UA which can change between versions.

## SSRF guards (server side)

`events.ValidateWebhookURL` runs at `events/subscribe` time and rejects obviously bad callback URLs. Today it checks:

- Scheme is `http` or `https`.
- **Warns** (does not reject) on `localhost` / `127.0.0.1` / `::1` / `0.0.0.0` — useful for dev/test.

For production, **add DNS resolution + private-IP rejection**:

- Resolve the URL's hostname to A/AAAA records at subscribe time.
- Reject if any resolved address falls in RFC 1918 private space (`10/8`, `172.16/12`, `192.168/16`), link-local (`169.254/16`), or IPv6 ULA (`fc00::/7`).
- Re-resolve on each delivery if you're paranoid about DNS rebinding (mcpkit's default `http.Client` does not do this).

The cheapest place to add this is by wrapping `ValidateWebhookURL` and configuring your own validator on the registry, or by patching the existing function for your fork. Until the spec settles, it's an operator responsibility.

## Endpoint verification

A subscriber authenticates to the MCP server, but nothing about that tells the server whether the receiver at `delivery.url` wants the traffic. Without a check, any authenticated caller can point deliveries at a third party. The HMAC signature stops that third party being fooled by forged events; it does nothing to stop the POSTs arriving. So the server confirms the endpoint's intent before it activates a subscription (SEP-3415 §"Webhook security" (endpoint verification)). This is **on by default**.

The check runs inside `events/subscribe`, before the subscription is created, and takes the first of these that applies:

| Path | How | Option |
|---|---|---|
| Challenge handshake | Server POSTs `{"type":"verification","challenge":"<nonce>"}`, signed and headed like a delivery. The endpoint must answer `2xx` with `{"challenge":"<nonce>"}`. | default |
| Allowlist | Delivery URL matches an operator-configured pattern: same scheme and host, path prefix at a segment boundary. | `WithWebhookDeliveryAllowlist([]string{...})` |
| Out-of-band | Your own registry says this principal already verified this URL, for example through a dashboard. | `WithPreVerifier(pv)`, `WithPreVerifiedDeliveryURL(principal, url)` |
| Well-known document | The callback's `https` origin serves `/.well-known/mcp-webhook-receiver.json` listing the path prefixes that accept deliveries (`{"receivers": ["/hooks/"]}`), and the URL falls under one. Opt-in. | `WithWellKnownReceiverDocs()`; receivers publish with `events.WellKnownReceiverHandler(prefixes...)` |

A handshake that reaches the endpoint but gets no correct echo fails the subscribe with `-32027 CallbackEndpointError`, `data.reason: "challenge_failed"`. One that cannot connect reports the connection category (`connection_refused`, `timeout`, `tls_error`). Nothing from the endpoint's response reaches the subscriber.

Results are cached per `(principal, url)`, so refreshes and subscribes that differ only in `arguments` do not repeat the POST, and one principal's verification never covers another. The verification POST goes through the same SSRF-guarded client as deliveries and does not follow redirects. Allowlisted, pre-verified and well-known-covered URLs skip the handshake but not the SSRF guard.

**What receivers have to do.** Answer the challenge, and be serving before calling `events/subscribe`, because the POST arrives while that call is in flight. `eventsclient.Receiver` and the Python `events_client.py` receiver answer automatically. A hand-rolled Go receiver can call `events.AnswerVerificationChallenge(w, body)` after checking the signature. A receiver that has not been told the secret yet should either accept unsigned challenges or learn the secret before subscribing; `eventsclient.SubscribeOptions.Secret` lets the caller choose it up front.

**Turning it off.** `WithUnsafeSkipEndpointVerification()` restores the old behavior of delivering to any URL that passes validation. It exists for tests and for receivers that predate the handshake, and it violates the spec's MUST. Prefer the allowlist.

**Rate limiting.** Challenge POSTs to any one destination hostname are capped at `DefaultVerificationsPerHost` (60) a minute, as a token bucket with the same burst. Only real challenges count, so cache hits, allowlist matches and pre-verified URLs are free. A subscribe over budget fails with `-32025 ResourceExhausted`, `data.limit: "verifications_per_host"`. Tune it with `WithVerificationRateLimit(max, window)`; `WithVerificationRateLimit(0, 0)` turns it off. A gateway onboarding many tenants behind one host is the case to size it for.

**Well-known documents.** Off unless you pass `WithWellKnownReceiverDocs()`, because it sends a request to every new callback origin and it is the part of the section most likely to change during SEP review. Only `https` origins count, since the document stands in for proof the receiver controls the origin. The fetch uses the same SSRF-guarded, no-redirect client, is capped at 64 KiB, and spends one token of the host's verification budget on a cache miss. Documents are cached per origin, honouring `Cache-Control: max-age` up to an hour (5 minutes without one), and an origin with no usable document is left alone for a minute. A missing, malformed, redirected or oversized document never fails a subscribe; the handshake decides instead. Publishing the document also tells anyone who fetches it where your endpoints are, which is the trade-off Svix raised; receivers that mind can rely on the handshake.

**Private CAs.** Callbacks verify against the system roots. A receiver signed by your own CA needs `WithWebhookRootCAs(pool)`, which sets the roots for deliveries, the handshake and the well-known fetch. The pool replaces the system roots, so build it from `x509.SystemCertPool()` to trust both. Don't rely on `SSL_CERT_FILE`: Go on macOS ignores it.

**Server identity.** `WithWebhookSigningKeys` adds an ed25519 `v1a` signature to every delivery, control envelope and verification POST, one per key. `events.Register` publishes the keys on the Server Card when the server has `server.WithServerCard`, and receivers check them with `eventsclient.WithServerIdentity` (README § Server identity). Serve the card over HTTPS on the same origin as `/mcp`: receivers refuse a card behind a cross-origin redirect. `WithWebhookEgressIPRanges` publishes the ranges your deliveries leave from, for receivers that firewall. The server does not enforce them. Hold the private key in a KMS if you can. `v1a` hands the signer the whole body, so a KMS with a message size cap (AWS KMS allows 4096 bytes) fails on larger deliveries. A failed signature is logged and left out, and the delivery still goes with its `v1` HMAC. To rotate, sign with both keys, publish both, and drop the old one after gateways have refetched the card.

## Retry and backoff timing

The default retry policy, `DefaultWebhookRetryPolicy()` in `webhook_retry.go`:

| Field | Value |
|---|---|
| HTTP client timeout | 5 seconds per attempt |
| Elapsed cap | 15 minutes from the first attempt (the attempt cap binds first by default) |
| Initial backoff | 500 ms |
| Backoff growth | 2x per retry |
| Max backoff | 5 seconds |
| Max retries | 3 (so up to 4 attempts total) |
| Retry on | Network errors, HTTP 5xx |
| Don't retry on | HTTP 4xx (treated as receiver-side reject) |

Worst-case wall clock for a fully-failing delivery: roughly `5s + 0.5s + 5s + 1s + 5s + 2s + 5s ≈ 23s` (timeouts + backoffs + retries). Tune your WAF / proxy idle timeouts so they don't kill the connection inside this window.

`WithWebhookRetryPolicy(events.WebhookRetryPolicy{...})` changes these caps for every delivery, and `WithWebhookRetryPolicyFunc(func(WebhookTarget) WebhookRetryPolicy)` picks them per subscription, for example a longer window for one tenant. Zero fields keep the defaults. A retry whose backoff would end at or past `MaxElapsed` is not made. `WithWebhookOnDeliveryAbandoned(func(DeliveryAbandoned))` fires when a message runs out of retries, with its `webhook-id`, the cap that ended it (`attempts` or `elapsed`) and the attempt count. Use it to feed a dead-letter queue or a metric. It does not fire for 410, 413 or other 4xx, which end a delivery without retrying.

**Receiver implications:**

- Receivers should be **idempotent**. The same event may arrive more than once if the receiver returned a 5xx and the retry succeeded. Deduplicate by `event.eventId` (always present, always unique per source).
- Returning **HTTP 4xx** stops retries. Use 4xx for "I will never accept this" (bad signature, malformed payload). Use 5xx for "try again" (transient infrastructure issue).
- Returning **HTTP 2xx fast** matters more than the body — the body is ignored. A WAF that buffers responses can hold up the delivery loop briefly but won't cause re-delivery if the upstream returned 2xx.

## TTL negotiation and refresh

Per spec PR1 commit `99f3589c` SEP-3415 §"Subscription TTL", the wire shape is a client-suggested TTL the server grants or clamps:

- Request: `ttlMs` is optional and tristate. Absent → server picks. Numeric → suggested ms. Explicit `null` → request no-expiry.
- Response: `refreshBefore` is always present and nullable. An ISO 8601 string is a finite grant; JSON `null` is a no-expiry grant.

mcpkit's default TTL is 1 hour, clamped to the spec envelope **[5 min, 24 h]** at `WithWebhookTTL` registration time. Client suggestions outside the envelope are clamped UP to the floor (the spec's "one sanctioned exception") or DOWN to the ceiling. Tests and demos that need sub-minimum TTLs to drive SDK refresh behavior pass `WithUnsafeWebhookTTLBypass` — production deployments MUST NOT use the bypass. Per spec there is no rejection path for TTL values: clamping is self-announcing on the wire, so a client reading the granted `refreshBefore` just learns what was actually granted.

### No-expiry subscriptions

`WithAllowInfiniteWebhookTTL()` opts the registry into accepting `ttlMs: null` requests and returning `refreshBefore: null`. Default is OFF — without the option, `ttlMs: null` collapses to the server-default finite grant, which the client treats like any other finite refresh-before.

A server granting no-expiry accepts the spec's durability obligations:

- subscriptions persist until `events/unsubscribe` or server-initiated termination;
- subscriptions MUST persist across restarts (no refresh cycle to recover them otherwise — use a durable `WebhookStore` backend like Postgres);
- verification status MUST be persisted alongside the subscription (a persisted sub resumes delivery without a re-subscribe handshake);
- TTL expiry no longer GCs orphans — the server MAY drop after sustained delivery failure (failure-based GC) and SHOULD attempt a `terminated` envelope when it does.

The library wires the in-process pieces: prune loop skips no-expiry targets, `WebhookStore` round-trips the nil `ExpiresAt` sentinel, and the response emits `refreshBefore: null`.

**Failure-based GC.** Each delivery failure anchors a `FailingContinuouslySince` timestamp on the subscription (distinct from the existing `FailedSince` which is reset by the sliding suspend window — the GC anchor is **never** reset by quiet periods, only by a successful delivery). When a no-expiry subscription has been continuously failing for longer than `DefaultNoExpiryFailureGCWindow` (72 hours by default; tune via `WithNoExpiryFailureGCWindow(d time.Duration)`), the registry drops the subscription and POSTs a `terminated` envelope to the receiver as a courtesy notification. The drop fires through the same `PostTerminated` path as `events/unsubscribe` so on-remove hooks run and downstream stores release their per-subscription state. Finite-TTL subscriptions also accumulate `FailingContinuouslySince` for diagnostic purposes but are exempt from the GC trigger — their backstop remains TTL expiry.

**Construction-time validation.** Calling `WithAllowInfiniteWebhookTTL()` without also passing `WithWebhookStore(persistent)` triggers a stark warning at registry construction. No-expiry subscriptions held in the default in-memory store violate the spec's "persist across restarts" obligation — the warning points operators at the GORM-backed implementation as the supported choice. Dev/test setups can ignore it; production deployments must replace the default store.

**Persisted verification status.** Each subscription records `WebhookTarget.VerifiedAt` when its endpoint is verified (see [Endpoint verification](#endpoint-verification)), and the GORM store round-trips it. A refresh of a subscription restored from a durable store after a restart finds `VerifiedAt` set and skips the handshake, which is the spec's requirement for no-expiry grants. Custom `WebhookStore` backends must persist the field too.

### Refresh loop

The shipped client SDKs handle TTL refresh automatically:

- **Go** (`experimental/ext/events/clients/go`): `Subscription` runs a background loop that re-calls `events/subscribe` at `RefreshFactor × (refreshBefore - now)` (default factor 0.5). For no-expiry grants the loop drops to a 1-hour health-check cadence (per spec: "Even with no expiry, clients SHOULD still re-call events/subscribe occasionally" for cursor advancement, `deliveryStatus` observation, and reactivation).
- **Python** (`experimental/ext/events/clients/python/events_client.py`): `WebhookSubscription` does the same finite-TTL refresh; no-expiry support is pending.

Both Go helpers handle the boundary race: if a refresh hits the registry just after the TTL expired (subscription not found), they immediately re-subscribe and fire the `OnRecover` callback.

**Operational implications:**

- The refresh traffic is `events/subscribe` calls on the MCP wire, **not** webhook traffic. Stateful firewalls between the subscriber and the MCP server need to allow that.
- If the network between the subscriber and the MCP server flaps, the refresh won't land and (for finite-TTL subs) the registry will GC the subscription. A new `events/subscribe` once connectivity returns is the recovery path; expect a small gap in deliveries. No-expiry subscriptions survive the flap because the registry doesn't GC them on TTL.
- Sizing: 1 hour default TTL × 0.5 refresh factor = one refresh call per subscription per 30 min. No-expiry subscriptions drop to one health-check per hour. With 10K active finite subscriptions this is ~5 r/s of subscribe traffic; with 10K no-expiry subs it's ~3 r/s.

## Webhook secret considerations

Per spec, the webhook signing secret is **client-supplied only** (`whsec_` + base64 of 24-64 random bytes per the Standard Webhooks profile). The server validates the format at `events/subscribe` time and stores the value as-is. The server does NOT generate or rotate secrets.

Operational notes:

- **Receiver and subscriber must agree on the secret.** If they're the same process (e.g., a forward proxy that subscribes on its own behalf), this is automatic. If they're different — e.g., proxy receives, app subscribes — the subscriber must communicate the secret to the proxy out-of-band. SDKs auto-generate by default; surface the value via your secrets-manager / proxy-config path.
- **Rotation is client-initiated.** Supply a new `whsec_` value on a refresh `events/subscribe` call. The server replaces the stored value; in-flight deliveries signed with the old secret will fail verification at the receiver. Spec describes a Standard-Webhooks dual-sign grace window for this case (not yet implemented in mcpkit).
- **Treat each `whsec_` value as a credential.** Provision via secrets manager (Vault, AWS Secrets Manager, GCP Secret Manager, K8s secret with appropriate restrictions) when subscribing programmatically. Compromise of one secret only compromises that subscription's deliveries — there's no master root.

## Auth and tuple subscription identity

Per SEP-3415 §"Subscription identity" (authentication required), webhook `events/subscribe` and `events/unsubscribe` MUST require an authenticated principal — servers reject unauthenticated calls with `-32024 Forbidden`. The registry keys subscriptions on the canonical tuple `(principal, delivery.url, name, params)`; cross-tenant isolation is by construction since the principal is part of the key.

Production wiring (the spec-strict path):

```go
validator := auth.NewJWTValidator(auth.JWTConfig{
    JWKSURL:  "<your-OIDC-issuer>/.well-known/jwks.json",
    Issuer:   "<your-OIDC-issuer>",
    Audience: "mcp-events",
})
validator.Start()

srv := server.NewServer(
    core.ServerInfo{...},
    server.WithSubscriptions(),
    server.WithAuth(validator),  // ← anonymous webhook subscribes → -32024 Forbidden
)
events.Register(events.Config{
    Sources:  ...,
    Webhooks: webhooks,
    Server:   srv,
    // UnsafeAnonymousPrincipal intentionally NOT set — production
    // deployments rely on the spec-strict auth gate.
})
```

The `events` package only depends on `core.Claims` (the abstract auth contract), not on `ext/auth` or any specific auth implementation. You can swap in mTLS-derived principals, session-cookie validators, or custom JWKS — Events keeps working as long as `ctx.AuthClaims().Subject` returns the principal.

### `UnsafeAnonymousPrincipal` is for demos only

The `events.Config.UnsafeAnonymousPrincipal` field deliberately deviates from the spec — when set, anonymous calls are accepted under the configured principal. **Production deployments MUST leave this field empty.** The startup log line emitted by `events.Register` explicitly warns when it's non-empty so misconfiguration is loud rather than silent.

If a production deployment sets it: the spec's `-32024 Forbidden` rejection is bypassed; webhook subscribe accepts anonymous calls under a single shared principal; cross-tenant isolation breaks (everyone is "the demo user"); the audit trail loses its principal field. None of these are acceptable production properties.

The demos use it as an escape hatch so `make demo` works without standing up an auth provider. Each demo also auto-detects `OAUTH_ISSUER` and switches to real auth when present — see `examples/events/discord/README.md` for the env-var contract.

## Connecting an MCP host

Once the server is running, point any MCP host at it:

```bash
# Claude Code
claude mcp add events --transport streamable-http http://your-server/mcp

# Claude Desktop / VS Code (mcp.json)
{
  "mcpServers": {
    "events": {
      "type": "streamable-http",
      "url": "http://your-server/mcp"
    }
  }
}
```

For interactive demos, see the walkthroughs in [`examples/events/discord/`](../../../examples/events/discord/) and [`examples/events/telegram/`](../../../examples/events/telegram/).

## Quick checklist

Before going live with a webhook-enabled events server in a private-cloud deployment:

- [ ] Receiver behind WAF, allowlist rules in place (method/path/source-IP/headers).
- [ ] MCP server has outbound egress to receiver URLs.
- [ ] SSRF protection — DNS resolution + private-IP rejection wraps `ValidateWebhookURL`.
- [ ] WAF / proxy idle timeouts > 25 s to survive the worst-case retry chain.
- [ ] Receiver answers the endpoint-verification challenge (or its URLs are covered by `WithWebhookDeliveryAllowlist` / a `PreVerifier`). `WithUnsafeSkipEndpointVerification` is not set.
- [ ] Receiver is idempotent on `event.eventId`.
- [ ] Receiver returns 2xx for accept, 4xx for reject-permanently, 5xx for retry.
- [ ] Webhook secrets (each subscription's `whsec_` value) reach the receiver via your secrets-management path; rotation procedure documented.
- [ ] **`events.Config.UnsafeAnonymousPrincipal` is EMPTY** in production code paths. Auth is wired via `server.WithAuth(...)`. Anonymous webhook subscribes return `-32024 Forbidden`.
- [ ] Server startup log shows `[events] WARNING: UnsafeAnonymousPrincipal=...` is **NOT** present. (Its presence indicates the demo escape hatch is on.)
- [ ] If using Standard Webhooks header mode, WAF allowlist has the `webhook-*` headers (not `X-MCP-*`).
- [ ] Subscribers run an SDK that auto-refreshes (or have explicit refresh logic that fires before `refreshBefore`).
