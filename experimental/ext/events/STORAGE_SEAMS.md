# Storage seam convention — `experimental/ext/events/`

`EventBufferStore` and the Redis `Bus` run on
[panyam/eventkit](https://github.com/panyam/eventkit) (#1817). eventkit's `CONVENTIONS.md` keeps
these rules for its `Log` and `Bus`.

This file pins the conventions every storage seam in `experimental/ext/events/` follows. The first seam (`WebhookStore`, this PR) establishes the shape; sibling PRs add `QuotaStore` (issue 626), `CursorStore` (issue 628), and the `SubscriptionIndex` storage seam (issue 631) under the same rules. The single source of truth — when in doubt, follow `webhook_store.go`'s precedent.

## Why seams

The MCP Events extension's reference deployment (the `whole-enchilada` demo, issue 407) needs the registry's subscription table, quota counters, cursor positions, and subscription index shared across N replicas. The library's POC implementation kept all of that as in-memory Go maps. Seaming those concerns out into interfaces is the prerequisite for multi-replica state-sharing — Postgres lands in issue 630, Redis lands in 634.

## One interface per concern — no umbrella

Each storage concern has its own narrow interface:

| Interface | Concern | Status |
|---|---|---|
| `WebhookStore` | Webhook subscription CRUD (canonical key → target) | landed (627 / PR 671) |
| `QuotaStore` | Reservation counts per (principal, eventName) | landed (626 / PR 673) |
| `CursorStore` | Per-subscription persisted cursors | not needed today (628 closed); the server doesn't track per-subscription cursors. Revisit when a consumer needs persisted cursor positions. |
| `SubscriptionIndexStore` | Subscription-id ↔ deliver-fn lookup table | landed (631 / PR 675) |
| `EventBufferStore` | YieldingSource poll-buffer (per-source events ring) | landed: in-memory and gorm, both a `LogEventBufferStore` over an eventkit `Log` (1817) |

No umbrella `EventsStore` interface. The reasons:

- **Backends pick the subset they need.** A Redis backend implements `QuotaStore` only (Redis pubsub + counters); the GORM backend (Postgres / SQLite) implements `WebhookStore` + `QuotaStore` — the durable rows of the registry. `SubscriptionIndexStore` is intentionally not implemented for any cross-process backend: its `Deliver func(Event)` captures per-replica state and cross-replica targeting is the `Emitter` seam's job (629). An umbrella interface would force every backend to either implement everything or carry no-op methods that lie about their semantics.
- **Method conflicts dodge.** Different storage concerns name their primary methods the same way (`GetX` / `SaveX` / `ListX`). One umbrella interface either ends up with `GetWebhookByKey` / `GetQuotaByPrincipalEvent` / etc. (verbose) or generic `Get` / `Save` (untyped). Narrow interfaces keep the types crisp.
- **Independent evolution.** Adding a method to `WebhookStore` doesn't ripple through unrelated backends.

## API shape: gRPC-style request / response

Every method on every storage seam follows the same convention:

```go
Method(ctx context.Context, req XRequest) (XResponse, error)
```

- **`ctx` is the first parameter on every method.** Threads cancellation, deadlines, and trace context. The in-memory implementation may ignore it; persistent backends honor it for I/O cancellation and for OTel span propagation (the SEP-414 P1 surface in `core.TracerProvider` is already threaded through ctx, so a Postgres backend gets distributed tracing for free).
- **Request / Response types are named per-operation** (`GetWebhookRequest` / `GetWebhookResponse`, `SaveWebhookRequest` / `SaveWebhookResponse`, etc.). Each type lives in the same file as the interface. Adding a field (pagination tokens, version stamps, hints) doesn't change the method signature — it's backwards-compatible.
- **Error semantics:** the `error` return is reserved for **storage-layer failures** (connection drops, transaction conflicts, serialization issues). Application-level absence ("the row didn't exist") is reported via `Found` / `Removed` booleans on the Response — callers never interpret error sentinels for routine flow control.
- **Forward compatibility with gRPC.** If a future deployment puts a store behind a gRPC service, the interface translates 1:1 to a `.proto` service definition. No reshaping at the consumer.

### Operation verb conventions

Per-seam operations use these verbs uniformly:

| Verb | Semantics |
|---|---|
| `GetX` | Return one entity by primary key. Found=false when absent; no error. |
| `SaveX` | Upsert one entity. Overwrites without conflict. SaveResponse may grow a version field later. |
| `DeleteX` | Remove one entity by key. Found=false when absent; no error. Removed entity is returned for hook firing. |
| `ListX` | Return a snapshot slice. Request is empty today; pagination fields land here later. |
| `CountX` | Return the cardinality. Implementations MAY approximate. |

Per-seam additions follow the same shape: for example, `QuotaStore` may add `IncrementQuotaRequest / Response` for atomic-increment semantics.

## Concurrency contract

The default in-memory implementation does NOT lock internally — its caller (the registry) holds a mutex around every call. Implementations shared across multiple registry instances (Postgres, Redis) handle their own concurrency:

- **In-memory** — single-process, single registry, no internal lock.
- **Postgres** — each call is a transaction or wraps a caller-supplied `*sql.Tx`. Cross-process concurrency safe by construction.
- **Redis** — atomic operations via `INCR` / `WATCH` / `EVAL` per call.

The contract from the registry's perspective is: "I call you under my own mutex; you do whatever locking your backend needs."

## Constructor convention

Every seam exposes a public constructor for the default in-memory implementation, plus an option that lets the registry receive a custom one:

```go
func NewInMemoryWebhookStore() WebhookStore
func WithWebhookStore(s WebhookStore) WebhookOption
```

- The in-memory implementation type is private (`inMemoryWebhookStore`) — operators get a `WebhookStore` interface back, not a concrete pointer.
- The `WithXStore` option accepts `nil` as "fall back to default" — keeps wiring sites tolerant.

## Naming and file layout

- One file per seam: `webhook_store.go`, `quota_store.go`, `cursor_store.go`, `subscription_index_store.go`.
- Tests live alongside: `webhook_store_test.go`, etc.
- The interface, request / response types, default in-memory impl, and option function all live in the seam's file. No splits.

## What the seam is NOT

- **NOT a transaction abstraction.** Backends own their own transaction boundaries. If a future use case needs atomic multi-seam writes (e.g., delete a webhook + decrement its quota in one transaction), that's a separate cross-seam abstraction added on top.
- **NOT a caching layer.** Backends decide their own caching policy. The registry talks to the seam directly.
- **NOT a migration tool.** Schema changes on a backend (e.g., adding columns to a Postgres `webhook` table) are operator concerns, not seam concerns.

## Adding a new seam

1. Define the interface + Request/Response types in a single file named after the concern.
2. Provide a `NewInMemoryX()` constructor and a private `inMemoryX` implementation.
3. Provide a `WithXStore` option on the consumer's constructor.
4. Plumb the consumer's call sites through the interface — no direct field access to the old in-memory state.
5. Add the seam's row to the table above in this doc.

The other seams (626, 631) follow this template. Reviews check against this file.

## Backends

| Backend | Stores | Where |
|---|---|---|
| In-memory (default) | All seams | Each seam's own file in this directory |
| GORM (Postgres + SQLite) | `WebhookStore`, `QuotaStore` | `stores/gorm/` (own go.mod; GORM dependency stays out of the events lib) |
| Redis (events SDK Bus + QuotaStore) | `Bus` (Pattern B events.Emitter + Subscriber) + `QuotaStore` atomic counters | `experimental/ext/events/stores/redis/`; issues 634 (Emitter), 718 (QuotaStore), 755 (Bus). Shared `Options` + `Codec` + `redistest` + capability-shaped `CapabilityBus` live in root `stores/redis/` (issue 770). |

## Adjacent seams (not storage, same code conventions)

| Interface | Concern | Status |
|---|---|---|
| `Emitter` | Output-side seam: "given an event, deliver it." Dual of `EventSource`. Default `NewLocalEmitter` matches today's single-replica behavior; multi-replica deployments use a transport-specific `Bus` (see Pattern B below) as `cfg.Emitter`. | landed (629) |
| `server.NotificationRelayReceiver` | Routing seam for cross-replica notification delivery. Transport adapters call `Receive(ctx, method, params)` on every received notification destined for this replica. Implementations are domain-specific: `server.CapabilityBroadcastReceiver` forwards to `Server.Broadcast` for catalog notifications (tools/list_changed etc.); `events.YieldingSource` routes via per-slot fanout so per-subscription `EventDef.Match` runs. | landed (755) |

`Emitter` and `NotificationRelayReceiver` are not storage seams (they don't persist anything), but follow the same `ctx`-first method shape and live in their own files per the same conventions. Listed here so future readers see the full set of seams in one place.

## Pattern B transports — Bus convention

Multi-replica deployments need a way for notifications emitted on replica K to reach the connected clients on replicas K′. The recommended wiring is Pattern B: each replica runs a paired publisher + subscriber against a shared pub/sub transport (Redis today; Kafka / NATS / SNS as adopters land them).

Every Pattern B transport adapter exposes a `Bus` constructor with this shape:

```go
bus, err := <transport>.NewBus(opts, receiver)
// bus implements events.Emitter — wire as cfg.Emitter
// bus.Subscribe(ctx, ...) declares which event channels to listen on
// bus.Run(ctx) runs the receive loop
// bus.Close() tears down
```

The `Bus` bundles three concerns behind one constructor:

1. **events.Emitter satisfaction** — the publisher leg is wired as `cfg.Emitter` so yields publish outward.
2. **Receive-side routing** — the subscriber leg invokes the caller-supplied `server.NotificationRelayReceiver` on every received notification.
3. **Self-publish dedup** — the bundled implementation generates a per-instance origin marker, stamps it on outgoing notifications, and drops incoming notifications carrying its own marker before invoking the receiver. Adopters never see the marker; it's transport-internal.

The `redisstore.Bus` (stores/redis/bus.go) is the reference implementation. New transports follow the same shape:

- `NewBus(opts, receiver)` is the canonical constructor; opts are transport-specific (`redis.Options` for Redis, broker config for Kafka, etc.).
- `events.Emitter` is the canonical publish API — every transport's `Bus` satisfies it.
- Lifecycle (`Subscribe` / `Run` / `Close`) varies by transport (Redis pubsub uses channel names; Kafka uses topic + consumer-group); convention is that subscriber state lives in the same `Bus` struct.
- Origin markers stay transport-private. If a future Pattern B work item lands a shared marker convention across transports, lift to a shared file under `stores/`; until then, each adapter manages its own.
