# Changelog

All notable changes to mcpkit are recorded here. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project
follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Each release also has a fuller write-up under [`docs/releases/`](docs/releases/).
Releases before 0.3.0 were tag-only and are not back-filled here.

## [v0.9.4] - 2027-01-02

## Merged

- #1845 make: tag main with dagbump v0.9.14
- #1844 conformance: record testconf-scope-challenge at conformance PR 481 head d571088
- #1832 events: trust a private webhook CA, and run testconf-events over https
- #1830 Update hono to 4.13.26 in examples/tasks

## Commits

- events-client: pass context.eventArguments through the conformance driver (cc77c6b1)

Full notes: [docs/releases/v0.9.4.md](docs/releases/v0.9.4.md)

## [v0.9.0] - 2026-12-24

This minor makes `Audience` required in both token validators. **Set `Audience` before you upgrade if
you use `NewJWTValidator` or `NewIntrospectionValidator`.** Without it, your server now refuses every
request.

### Breaking

- **ext/auth: a validator with no `Audience` refuses every request** (PR 1829, issue 1828). The
  response is a 500, and its message says what to set. Until v0.8.40, an empty `Audience` skipped the
  check, so the server accepted tokens issued for other APIs. To migrate:

  1. Set `Audience` to your server's URL, or to the identifier that your authorization server puts in
     `aud`:

     ```go
     auth.NewJWTValidator(auth.JWTConfig{
     	JWKSURL:  "https://auth.example.com/.well-known/jwks.json",
     	Issuer:   "https://auth.example.com",
     	Audience: "https://mcp.example.com",
     })
     ```

  2. Check that your tokens have that audience. Keycloak needs an audience mapper on each client.
  3. If your authorization server can't add one, set `AllowAnyAudience: true`. That restores the old
     behavior, so your server accepts any valid token from the issuer.

  If your server already sets `Audience`, change nothing. `Issuer` is still optional.

### Added

- ext/auth: `JWTConfig` and `IntrospectionConfig` have `AllowAnyAudience` (PR 1829).

### Changed

- examples: the fine-grained-auth demo issues tokens for its own server and checks their audience
  (PR 1829).
- examples: tokens from the demo Keycloak's webhook client have a subject (PR 1827).

Full notes: [docs/releases/v0.9.0.md](docs/releases/v0.9.0.md)

## [v0.8.40] - 2026-12-24

This patch lets `IntrospectionValidator` check who a token was issued for. **Set the new `Audience`
field if you use `NewIntrospectionValidator`.** Without it, your server accepts any active token from
your authorization server, including one for a different API.

### Upgrade notes

- **Servers on `NewIntrospectionValidator`.** Upgrading alone changes nothing, because the checks are
  off while the fields are empty. Set both:

  ```go
  auth.NewIntrospectionValidator(auth.IntrospectionConfig{
  	// ...
  	Issuer:   "https://auth.example.com",
  	Audience: "https://mcp.example.com",
  })
  ```

  First check that your authorization server puts the audience in its tokens. Keycloak needs an
  audience mapper on each client.
- **Custom clients on the whole-enchilada demo's Keycloak.** They need an audience mapper for
  `mcp-event-server` now. The demo's README has the steps.

### Added

- ext/auth: `IntrospectionConfig` has `Issuer` and `Audience`. A token with another value, or none,
  gets a 401 (PR 1826).

### Changed

- examples: the whole-enchilada event server requires its realm's issuer and its own audience
  (PR 1826).
- deps: npm updates for the rooms page client and the `ext/ui` assets (PR 1820).
- examples: `pnpm install` works in `examples/apps/react` on pnpm 12 (PR 1825).

Full notes: [docs/releases/v0.8.40.md](docs/releases/v0.8.40.md)

## [v0.8.39] - 2026-12-24

This patch fixes a race in `ext/auth`. It also moves the events buffer stores and both event Buses
onto [eventkit](https://github.com/panyam/eventkit) v0.0.2.

### Upgrade notes

- **Custom auth validators.** `Server.CheckAuth` now returns a 500 when a validator implements
  `core.ClaimsProvider`, accepts a request, and then returns nil claims. If your validator lets
  anonymous callers in this way, return a `core.Claims` for them, or list the method in
  `WithPublicMethods`. The validators in `ext/auth` need no change.
- **Events on gorm.** The buffer store now uses the tables `mcpkit_event_log` and
  `mcpkit_event_log_streams`. Nothing reads the old `event_buffer` table, so pollers don't see
  events buffered before the upgrade. You can drop that table.
- **Event cursors.** The buffer stores accept only base-10 integer cursors. `Poll` returns an error
  for any other cursor, where the old in-memory store compared them as strings.

### Fixed

- ext/auth: `JWTValidator` and `IntrospectionValidator` keep claims per request. They kept them per
  token before, so concurrent requests with the same token could lose their claims (PR 1824).
- server: `CheckAuth` refuses a request when its validator accepts it but returns no claims (PR 1824).
- events: the in-memory Bus passes trace context to its peers, as the Redis Bus does (PR 1823).

### Changed

- events: the in-memory and gorm buffer stores and the Redis Bus run on eventkit. The new
  `events.LogEventBufferStore` wraps any eventkit `Log` (PR 1818).
- events: the in-memory Bus runs on eventkit's `MemoryBus` (PR 1823).
- ci: panyam/ci-actions 0.6.3 (PR 1819).

Full notes: [docs/releases/v0.8.39.md](docs/releases/v0.8.39.md)

## [v0.8.38] - 2026-12-22

## Merged

- #1815 docs/site: pass StaticFolders as a path and folder pair
- #1814 Check for build artifacts with local-ci check-binaries

Full notes: [docs/releases/v0.8.38.md](docs/releases/v0.8.38.md)

## [v0.8.36] - 2026-12-18

## Merged

- #1813 ci: publish npm prereleases under their own dist-tag (ci-actions v0.6.3)

Full notes: [docs/releases/v0.8.36.md](docs/releases/v0.8.36.md)

## [v0.8.35] - 2026-12-18

## Merged

- #1810 ext/protomcp: declare elicitation and sampling for protokit v0.6.0
- #1809 protogen: remove experimental/ext/protogen
- #1807 groups client conformance and the upstream PR; stateless EmitLog
- #1803 ext/protomcp: pass tool hints and _meta to mcpkit
- #1804 events: cap webhook retries by count and elapsed window, and add the retry conformance control
- #1802 events: SEP-3415 Final heartbeat grant and Mcp-Param headers
- #1801 deps: protokit v0.5.1, and the bookservice example regenerated with it
- #1800 ext/protomcp: adapter for protokit's protoc-gen-mcp
- #1798 Conformance 0.2.0: stateless initialize 404, diagnostic tools, two SHOULDs
- #1789 Skills: walk the FS once per coalesce window
- #1786 deps: clear the vulncheck advisories; examples: use goapplib's shared lgtm stack
- #1785 ext/skills: Refresh rescans the FS; rooms: list_pages says why it's empty
- #1783 build(deps): bump the npm-deps group across 2 directories with 6 updates
- #1782 build(deps): bump vite from 8.3.5 to 8.4.4 in /experimental/ext/rooms/ts
- #1781 build(deps): bump vite from 8.3.4 to 8.4.4 in /ext/ui/assets
- #1779 build(deps): bump panyam/ci-actions/.github/workflows/npm-publish.yml from 0.1.2 to 0.6.2
- #1778 build(deps): bump panyam/ci-actions from 0.1.2 to 0.6.2
- #1770 build(deps): bump cross-spawn from 7.0.6 to 7.1.2 in /experimental/ext/rooms/ts
- #1750 build(deps): bump @hono/node-server from 1.19.17 to 1.19.19 in /examples/tasks in the npm_and_yarn group across 1 directory
- #1769 build(deps): bump cross-spawn from 7.0.6 to 7.1.2 in /ext/ui/assets
- #1752 build(deps): bump ossf/scorecard-action from 2.5.0 to 2.6.0
- #1776 ci: run release workflows one at a time
- #1774 Move CI onto local-ci (make ci-<group>), tag each green merge
- #1773 ci: run docs, interop and CodeQL on releases only

## Commits

- agents: answer agents/get with an empty name as agent_not_found (ec64abd7)
- agents: reject an agent with an empty name (a2d6851d)
- Pin the conformance suite to 0.2.0-alpha.12 (d5cd5aad)
- conf-fixture-guards: give the self-test listener a backlog above 1 (a8e9f1ba)
- Regenerate lanternfall static/app.js after the vite 8.4.4 bump (32ca375c)
- Clear the @hono/node-server alerts in conformance and examples/tasks (3b40a9cf)
- Bump cross-spawn and vite in the dev npm trees for open alerts (a2cada5f)
- dependabot: wait 2 days before proposing an npm version (71d8947b)

Full notes: [docs/releases/v0.8.35.md](docs/releases/v0.8.35.md)

## [v0.8.29] - 2026-12-09

A dependency-only release that picks up new versions of its dependencies.

Dependencies
- github.com/panyam/oneauth v0.4.0 -> v0.4.1
- github.com/panyam/massrelay v0.3.13 -> v0.3.14
- @panyam/massrelay ^0.3.13 -> v0.3.14

Full notes: [docs/releases/v0.8.29.md](docs/releases/v0.8.29.md)

## [v0.8.28] - 2026-12-09

A dependency-only release that picks up new versions of its dependencies.

Dependencies
- github.com/panyam/gocurrent v0.1.4 -> v0.1.5
- github.com/panyam/servicekit v0.2.9 -> v0.2.10
- github.com/panyam/oneauth v0.3.30 -> v0.4.0 (a pre-1.0 minor jump)
- github.com/panyam/demokit v0.0.35 -> v0.0.36
- github.com/panyam/demokit/notebook v0.0.35 -> v0.0.36
- github.com/panyam/templar v0.1.5 -> v0.1.7
- github.com/panyam/massrelay v0.3.12 -> v0.3.13
- github.com/panyam/s3gen v0.1.10 -> v0.1.11
- @panyam/massrelay ^0.3.12 -> v0.3.13
- @panyam/servicekit-client ^0.2.9 -> v0.2.10

Full notes: [docs/releases/v0.8.28.md](docs/releases/v0.8.28.md)

## [v0.8.27] - 2026-12-08

This release only moves mcpkit onto oneauth v0.3.30 and massrelay v0.3.12.

### Dependencies

- github.com/panyam/oneauth v0.3.29 -> v0.3.30
- github.com/panyam/massrelay v0.3.11 -> v0.3.12
- @panyam/massrelay ^0.3.11 -> 0.3.12

Full notes: [docs/releases/v0.8.27.md](docs/releases/v0.8.27.md)

## [v0.8.26] - 2026-12-06

This release only moves dependencies.

### Dependencies

- github.com/panyam/oneauth v0.3.26 -> v0.3.29
- github.com/panyam/massrelay and @panyam/massrelay v0.3.10 -> v0.3.11
- github.com/panyam/servicekit v0.2.9, and @panyam/servicekit-client to its new release
- github.com/panyam/demokit and demokit/notebook v0.0.34 -> v0.0.35
- github.com/panyam/goutils v0.1.17, s3gen v0.1.10, templar v0.1.5

Full notes: [docs/releases/v0.8.26.md](docs/releases/v0.8.26.md)

## [v0.8.25] - 2026-11-30

This release publishes `@panyam/mcpkit-rooms` to npm. The v0.8.24 publish and vulncheck failed, because CI ran Go 1.26.11 while the rooms module now needs Go 1.27.4 through massrelay. The Go code is the same as in v0.8.24.

### Fixed

- The root go.mod builds on `toolchain go1.27.4`, and every workflow reads its Go version from it. The `go` line stays at 1.26.11, so importers keep their floor.

### Dependencies (from v0.8.24)

- servicekit goes from v0.2.5 to v0.2.8 in the root module and every sub-module.
- gocurrent goes from v0.1.3 to v0.1.4, and goutils from v0.1.13 to v0.1.16, in the root module and every sub-module.
- oneauth goes from v0.3.19 to v0.3.26 in `ext/auth`, `experimental/ext/events` and its client and stores, `experimental/ext/rooms/massrelay`, `experimental/integrations/roomsevents`, `cmd/testclient`, `tests/e2e`, `tests/keycloak` and the auth and events examples.
- massrelay goes from v0.3.7 to v0.3.10 in `experimental/ext/rooms/massrelay` and the lanternfall example. Those two modules now need Go 1.27.4.
- In `experimental/ext/rooms/ts`, `@panyam/massrelay` moves to v0.3.10 and `@panyam/servicekit-client` moves to v0.2.8.
- templar goes from v0.1.2 to v0.1.4 in the examples and `docs/site`.
- demokit and demokit/notebook go from v0.0.33 to v0.0.34 in the examples.
- s3gen goes from v0.1.6 to v0.1.9 in `docs/site`.

Full notes: [docs/releases/v0.8.25.md](docs/releases/v0.8.25.md)

## [v0.8.24] - 2026-11-30

mcpkit v0.8.23 had no code changes after it, so this release only moves dependencies. Every module now builds against the new releases of servicekit, oneauth, massrelay, templar, s3gen and demokit. Each mcpkit module gets the same version, which keeps it in lockstep with the rest of the stack.

### Dependencies

- servicekit goes from v0.2.5 to v0.2.8 in the root module and every sub-module.
- gocurrent goes from v0.1.3 to v0.1.4, and goutils from v0.1.13 to v0.1.16, in the root module and every sub-module.
- oneauth goes from v0.3.19 to v0.3.26 in `ext/auth`, `experimental/ext/events` and its client and stores, `experimental/ext/rooms/massrelay`, `experimental/integrations/roomsevents`, `cmd/testclient`, `tests/e2e`, `tests/keycloak` and the auth and events examples.
- massrelay goes from v0.3.7 to v0.3.10 in `experimental/ext/rooms/massrelay` and the lanternfall example.
- In `experimental/ext/rooms/ts`, `@panyam/massrelay` moves to v0.3.10 and `@panyam/servicekit-client` moves to v0.2.8.
- templar goes from v0.1.2 to v0.1.4 in the examples and `docs/site`.
- demokit and demokit/notebook go from v0.0.33 to v0.0.34 in the examples.
- s3gen goes from v0.1.6 to v0.1.9 in `docs/site`.

Full notes: [docs/releases/v0.8.24.md](docs/releases/v0.8.24.md)

## [Unreleased]

## [0.8.23] - 2026-11-25

Full write-up: [`docs/releases/v0.8.23.md`](docs/releases/v0.8.23.md). v0.8.22 was tagged without a GitHub Release, and v0.8.23 carries everything in it.

### Security
- **gorilla/websocket at the commit that fixes GO-2026-6278**, across every module (PR 1759).

## [0.8.22] - 2026-11-25

Full write-up: [`docs/releases/v0.8.22.md`](docs/releases/v0.8.22.md).

### Added
- **Server Cards** at `<prefix>/server-card`, and `SetCardExtensionInfo` for extensions (PR 1739).
- **ed25519 `v1a` signatures on webhook deliveries**, with the keys published on the Server Card (PRs 1741, 1743).
- **`experimental/ext/groups`**, a prototype of `groups/list` and `groups/get`, and `server.SetListScope` (PRs 1709, 1727).
- **Browser playgrounds under `/try/`** on the docs site (PRs 1713, 1715, 1717, 1720, 1721, 1722, 1725, 1730).

### Changed
- **A room bridge refusal says whether the page is another person's or your own with its switch off** (PR 1757).
- **Go 1.26.11 floor, servicekit v0.2.5 and oneauth v0.3.19** across every module (PRs 1740, 1748, 1751).

### Fixed
- **One invalid `skills/list` entry no longer fails the whole listing** (PR 1728).

## [0.8.21] - 2026-11-11

Full write-up: [`docs/releases/v0.8.21.md`](docs/releases/v0.8.21.md).

### Fixed
- **A dialled room join no longer fails when room traffic arrives before its answer**
  (`experimental/ext/rooms/massrelay`, PR 1696).

### Changed
- **`experimental/ext/protogen` is tagged with every release again** (PR 1693).
- **CI builds, vets and tests every tagged module, and runs the example tests** (PRs 1694, 1692).
- **`make testall`'s protogen stage fails when generation fails** (PR 1695).

### Changed
- **`experimental/ext/protogen` is tagged with every release again** (#1319). Its last tag was
  v0.2.47, which pins mcpkit v0.2.3. `go install
  github.com/panyam/mcpkit/experimental/ext/protogen/cmd/protoc-gen-go-mcp@<tag>` works from
  this release on.
- **CI fails when a module outside `examples/` and `docs/` is missing from `SUB_MODS_TO_TAG`**
  (`make check-tag-set`, #1319).

## [0.8.20] - 2026-11-09

Full write-up: [`docs/releases/v0.8.20.md`](docs/releases/v0.8.20.md).

### Changed
- **CI jobs read the repository only**: `test.yml` grants `contents: read` at the top level
  (PR 1689).
- **Lanternfall's sign-in cookie sets `Secure` over https** (PR 1689).

## [0.8.19] - 2026-11-09

Full write-up: [`docs/releases/v0.8.19.md`](docs/releases/v0.8.19.md).

### Added
- **`rooms.Bridge.AttachedSince(session, resource)`**, when a session attached to a room
  (PR 1688).

### Changed
- **roomsevents accepts a subscription before `attach`** and starts delivering once the session
  attaches, only events from after the attach, on push and poll. It used to refuse with `-32024`.
  A call with no MCP session is still refused (PR 1688).
- **Lanternfall's game master** keeps one conversation per game and compacts it past a token
  budget, a panel shows its context live, and the page uses a border layout.

## [0.8.18] - 2026-11-09

Full write-up: [`docs/releases/v0.8.18.md`](docs/releases/v0.8.18.md).

### Added
- **`rooms.JoinHandler`, `massrelay.NewLocal` and `massrelay.Signer`.** A web app mounts a relay
  that trusts its own tokens, the bridge, and an endpoint that gives a page its room and a token
  scoped to it, in a few lines (PR 1684).
- **`joinToolRoomFrom(endpoint)`** joins a page through that endpoint, and `joinToolRoom`'s new
  `getToken` option refreshes the relay token without leaving the room (PR 1684).
- **Declared page events.** Pages declare event types with a payload schema and a context hint
  (`Page.DeclareEvent`, `registerEvent`), the bridge validates each event and sends
  `notifications/rooms/event_refused` for one it drops, and `rooms.WithPageEventCatalog` fixes the
  types up front. roomsevents lists each as its own SEP-3415 event type, with the hint under
  `_meta["io.github.panyam.mcpkit/context-hint"]` (PR 1686).
- **`rooms.Instructions`**, server instructions that explain the bridge to an agent with a fixed
  system prompt (PR 1686).
- **`experimental/ext/rooms/WIRE.md`** and a wire fixture the Go and TypeScript pages both replay
  (PR 1686).
- **`examples/rooms/lanternfall`** and **`make exercise-aipage`**: a map game whose game master is
  an agent, played by a scripted client, a LangGraph.js agent and Claude Code (PR 1686).

### Changed
- **`rooms-channel` subscribes to every room event type the bridge lists**, including declared
  ones, not just the three built-in ones (PR 1686).
- **`experimental/ext/rooms/massrelay` requires massrelay v0.3.7**, and its `Signer` wraps
  `RelaySigner` with the same API (PR 1686).
- **A Go `rooms.Page` greets a bridge in the TypeScript page's order** and sends its label once
  (PR 1686).

## [0.8.17] - 2026-11-08

Full write-up: [`docs/releases/v0.8.17.md`](docs/releases/v0.8.17.md).

### Added
- **`agentsclient.WithExtension()`** declares `io.modelcontextprotocol/agents`
  on a Go client. A client needs it now that the server refuses undeclared
  ones (see Changed).
- **`core.CreateTaskResult` and `core.DetailedTask` keep extension fields.**
  Both gain `Extras map[string]any`, which holds every top-level key the
  struct doesn't model and writes them back on encode. A typed field wins on
  a collision. SEP-2663 results extend the open `Result`, and a Go client
  used to drop a server's extra keys such as `eventSource` (#1665).
- **The server checks `Mcp-Param-{Name}` headers on `tools/call`.** For each
  argument a tool's schema marks with `x-mcp-header`, the header must mirror
  the body, after Base64 decoding. Numbers compare numerically. A missing
  header, a mismatched one, bad Base64, or an unencoded non-ASCII value gets
  HTTP 400 and `-32020`. An omitted or null optional argument needs no header.
  This runs on both wires, behind the session wire's existing 2026-07-28 gate
  (#1111).
- **A required `x-mcp-header` argument missing from the body is `-32020`.**
  SEP-2243 asks for a JSON-RPC error there. Other required arguments still
  get the `isError` tool result #1637 chose.

### Changed
- **`agents/list` and `agents/get` refuse a client that didn't declare the
  agents extension**, with `-32021` and the missing capability in `data`. On
  the stateless wire that is HTTP 400. The check runs before step-up, so an
  undeclared client never sees a 403 naming an agent's scopes. The Agents WG
  agreed the rule on Discord, and the proposal text doesn't state it yet. Go
  clients add `agentsclient.WithExtension()` (#1673).
- **`ext/skills` skips hidden files and directories by default.** A skill
  directory's `.env` or `.git/` used to be served as skill resources. The
  filter covers listing, the manifest, directory reads, packing and the
  watcher, and `mcpskills pack` no longer ships `.git/`. `WithHiddenFiles()`
  turns it off.
- **Events webhooks mint a `webhook-id` per message.** One event matching two
  subscriptions to the same receiver used to go out twice under one id, so a
  receiver deduplicating on `webhook-id` dropped the second. Each (event,
  subscription) pair now gets its own `msg_` id, reused across retries, as
  SEP-3415 requires (#1664).
- **`core.DecodeMcpHeaderValue` treats `=?base64?` without the closing `?=` as
  a literal value**, as the SEP-2243 test-case table says. It used to be an
  error, so such an `Mcp-Name` now compares as plain text.
- **The stateless wire requires `MCP-Protocol-Version`.** A stateless request
  without the header now gets HTTP 400 and `-32020`, as 2026-07-28 requires.
  Before, the server accepted a request that carried the version only in
  `_meta`. The check covers plain JSON, SSE responses and
  `subscriptions/listen`. The mcpkit client already sends the header, so only
  hand-built requests need to add it (#1569).
- **The base list methods page at 250 items by default (breaking on the
  wire).** `tools/list`, `resources/list`, `resources/templates/list` and
  `prompts/list` used to return every item in one page. A server with more
  than 250 of a kind now returns 250 and a `nextCursor`, on both wires. A
  client that ignores `nextCursor` sees only the first 250. mcpkit's
  `ListTools`, `ListResources` and `ListPrompts` already follow cursors.
  `server.WithDefaultPageSize(n)` sets the size, and `WithDefaultPageSize(0)`
  restores single-page lists (#1356).
- **An invalid cursor on a list method is `-32602`.** The server used to
  ignore a cursor it couldn't decode and return an empty page.
- **`subscriptions/listen` checks `Mcp-Method`.** The other stateless entry
  points have checked it since #1567, and listen now refuses a request without
  it in the same way, with HTTP 400 and `-32020`.

### Fixed
- **The events bridge lost events fired while it restarted.** The upstream
  treated the bridge's resubscribe as a refresh and replayed nothing. The
  bridge now unsubscribes each watch that has a cursor before resubscribing,
  so the upstream replays from the cursor (#1671).
- **`-32020` data showed a string argument in JSON quotes.**

## [0.8.16] - 2026-11-03

Full write-up: [`docs/releases/v0.8.16.md`](docs/releases/v0.8.16.md).

### Added
- **`client.WithCleanEnv()`**, a `CommandOption` that starts a stdio server
  with an empty environment, so it sees only the variables given with
  `WithEnv` instead of everything the client process has. Nothing is added
  implicitly, not even `PATH` or `HOME`. chakra uses it for an allowlist of
  what a stdio MCP server may see (chakra issue 161).
- **`client.WithReconnectWithoutReplay()`**: with `WithMaxRetries` set, a
  transient failure still reconnects (for a command transport, a fresh
  process), but the failed request is returned as failed instead of being sent
  again. A request that failed in flight may already have run on a server that
  then died, so replaying it can run a tool twice. Notifications are still
  replayed.

### Fixed
- **Reconnecting dropped the client's capabilities.** The re-initialize after a
  transient failure declared an empty `ClientCapabilities`, so a server
  reached again no longer knew the client took roots, elicitation or
  sampling. It now declares the same capabilities `Connect` does.
- **A stdio server that exited mid-request wasn't a transient error.** The
  pending call failed with `stdio transport closed`, which `IsTransientError`
  didn't recognise, so a crashed command server was never reconnected. The
  error now wraps `io.ErrUnexpectedEOF`.

## [0.8.15] - 2026-10-26

Full write-up: [`docs/releases/v0.8.15.md`](docs/releases/v0.8.15.md).

### Added
- **`taskIds` on `subscriptions/listen`** (#1523). `tasks.Register` installs
  ext-tasks' filter key, so a stateless client hears `notifications/tasks` for
  the tasks it names, limited to the ones it could read with `tasks/get`; one
  that hasn't declared the extension gets `-32021`. `Server.NotifyListeners`
  is the new delivery path behind it: listen streams only, each applying its
  filter.
- **`eventsclient.List`** (#1651) reads a server's whole `events/list`
  catalog, following `nextCursor`, and returns `ErrListOverrun` past 1000
  pages rather than a truncated list. The events bridge uses it in place of
  its own loop, so a host such as chakra no longer needs to decode
  `events/list` itself.

### Changed
- **A request with a valid bearer token passes the Origin check** (#1547). The
  Streamable HTTP transport's DNS-rebinding check used to refuse an
  authenticated browser extension (`Origin: chrome-extension://…`) on a remote
  server. A rebound page can't attach a bearer token, so an
  `Authorization: Bearer` request the server's validator accepts now passes
  whatever its `Origin`; unauthenticated requests are checked as before.
  `server/README.md` gains a "Remote deployments" section: with no
  `WithAllowedOrigins`, a server reached under a public name refuses every
  unauthenticated client, and listing its own host fixes that.

## [0.8.14] - 2026-10-26

Full write-up: [`docs/releases/v0.8.14.md`](docs/releases/v0.8.14.md).

### Added
- **`events.ErrSubscribeForbidden`**: an `OnSubscribe` refusal that wraps it is
  `-32024` Forbidden in every delivery mode (PR 1646). `ResourceContext` and
  `PromptContext` gain `Progress` and `ProgressToken` (PR 1646).

### Fixed
- **Notifications carry no `id`, and no transport answers one** (#1520). The
  client omits a nil `id`; the server runs the handler and drops the reply on
  every transport, HTTP answering `202`. Concurrent notifications on one
  session no longer collide in in-flight tracking.
- **A refused event stream is never confirmed**, and events are no longer
  lost while a bridge run waits for approval (#1603, PR 1646).
- **A stateless `Connect` fails when the server can't be reached or refuses
  the credentials.** The `server/discover` probe is the only round trip a
  stateless `Connect` makes, and every probe error was dropped, so a `Group`
  showed a down or unauthorised server as ready until its first real call
  (chakra#112). A refused connection, a 5xx or a 401 now fails `Connect`, and a
  401 classifies as needs-login. A server that answers `discover` with a
  JSON-RPC error, or doesn't implement it (issue 829), still connects.

## [0.8.13] - 2026-10-26

The stateless wire now behaves like the session wire, and stdio serves it.
Releases 0.8.3 to 0.8.12 are written up under `docs/releases/` only. Full
write-up: [`docs/releases/v0.8.13.md`](docs/releases/v0.8.13.md).

### Changed
- **Breaking: `server/stateless` no longer holds a dispatcher** (#1625).
  `stateless.Dispatcher`, `stateless.New` and the `stateless.Backend`
  interface are gone. The stateless wire's envelope checks moved into the
  `server` package, after which every method runs the same request path and
  method table as the session wire, so the interface had nothing left to
  abstract. `server/stateless` keeps `Mode` and its helpers, `DiscoverResult`,
  the `subscriptions/listen` frames, `HTTPStatusForCode` and
  `RequestMetaFromContext`, which is everything outside `server` used.
  Nothing outside mcpkit implemented `Backend`; no downstream repo needs edits.
- **Stateless requests now get the same per-request path as session ones**
  (#1625): metrics and trace middleware, panic recovery (`-32603`), the
  `Mcp-Method` response header, `WithContentChunkMethod`,
  `NotifyResourceUpdated`, and the static `WithAllowedRoots` policy, which
  `core.IsPathAllowed` used to answer true for on that wire.
  `core.SetAllowedRoots` and `core.SetNotifyResourceUpdated` keep their
  signatures and now attach to ctx when there is no session.
- **Both wires share one method table** (#1625). The stateless
  `resources/list`, `resources/templates/list` and `prompts/list` now honour
  the cursor like the session wire (invisible until a page size is set,
  #1356), and `WithNotifyInterceptor` now wraps notifications a handler sends
  on the stateless SSE response.
- **In dual mode `_meta` wins over the session id**, now documented and pinned
  by a test; no behaviour change (#1628).
- **Room bridge:** `rooms-channel` watches the room `attach` reports (#1640),
  `@panyam/mcpkit-rooms` adds `onToolRefused` and `refusedTools` (#1641), and
  massrelay is v0.3.3 in Go and npm (PR 1636).

### Fixed
- **Stateless `tools/call`, `prompts/get`, `resources/read` and
  `completion/complete` run the session handlers** (#1637), so input-schema
  and prompt-argument validation, timeouts, the completion cap and error
  prefixes match the session wire.
- **stdio serves the stateless wire and stops answering notifications**, and
  adaptive clients fall back from session-only servers, mcpkit's and other
  SDKs' alike (#1637).

## [0.8.2] - 2026-10-17

A patch release that brings mcpkit's protocol types in line with the MCP
schema field for field, headlined by `instructions`, which hosts that follow
the spec never saw. Some removed fields and helpers break compilation; nothing
outside mcpkit's own tests used them. Full write-up:
[`docs/releases/v0.8.2.md`](docs/releases/v0.8.2.md).

### Security
- **`compression` 1.8.2** in the `ext/ui` Playwright test workspace
  (#1564), for GHSA-vc2v-76pw-4v95. Test tooling only.

### Changed
- **Breaking: `PromptDef.Annotations` and `Server.RegisterExperimental{Tool,Resource,Prompt}`
  are gone** (#1562, #1566). No MCP schema gives `Prompt` an `annotations`
  field, and `experimental` is not one of the keys the spec defines for tool
  or resource annotations. Nothing outside one test called the helpers.
- **`ext/ui`: `DownloadFileRequest.Contents` is `[]core.Content`** (#1566).
  It was raw JSON because `core.Content` could not hold a `resource_link`.
- **Breaking: `PromptArgument.Schema` is no longer sent to clients** (#1562).
  It is still server-side config and the dispatcher still validates
  `prompts/get` arguments against it, but no MCP schema defines it on the
  wire, so `prompts/list` omits it.
- **Breaking: `core.ServerInfo` no longer has an `Instructions` field** (#1560).
  Set it with `server.WithInstructions(s)` instead. The spec has always put
  `instructions` on the initialize result beside `serverInfo`, never inside
  it, so hosts that follow the spec (Claude Code among them) never saw it.
- **`core.Implementation` is the identity type for both ends** (#1560), as in
  the spec. `ServerInfo` and `ClientInfo` are now aliases of it, so client
  identity gains `title`, `description`, `websiteUrl` and `icons`, and both
  gain `icons` (`core.Icon`).

### Fixed
- **`resource_link` content, and `annotations` and `_meta` on every content
  block** (#1566). `core.Content` now carries the Resource fields a
  `resource_link` block needs, and `core.ResourceLinkContent(def)` builds one.
  `Content`'s decoder copied fields by name, so it is now alias-based and
  decodes any field the struct has.
- **List primitives carry the spec fields mcpkit lacked** (#1562): `icons`
  on tools, resources, resource templates and prompts (2025-11-25), `size`
  on resources, `_meta` on resources, templates and prompts, and `title` on
  prompt arguments. Resource-level `_meta` (`ResourceMeta`, for MCP Apps
  `ui`) could not be set at all before, although `ResourceContentMeta`'s doc
  said read-level metadata overrides it.
- **`instructions` placement on both wires** (#1560). Initialize sends it at
  the top level of the result. `server/discover` sends it at the top level,
  where it was missing. The `_meta` serverInfo on every stateless result no
  longer repeats it. The client reads it into `Client.Instructions`.
- **Stateless `_meta` clientInfo sends the whole identity** (#1560). It was
  built from name and version only.
- **v1 `tasks/result` no longer hangs on a task that elicits or finishes
  just before it waits** (#390). The long-poll checked the side channel and
  the task status, then waited on the store, so a side-channel request queued
  in between (not a store update) or a completion in between went unseen. It
  now waits on the side channel and on `WaitForResult` together. This was the
  intermittent `TestTaskElicitE2E` CI failure.

## [0.8.1] - 2026-10-16

A patch release that adds opt-in DPoP (RFC 9449, SEP-1932) on the client and
server and moves oneauth to v0.2.2, which fixes two security issues. No
breaking changes. Full write-up:
[`docs/releases/v0.8.1.md`](docs/releases/v0.8.1.md).

### Security
- **oneauth v0.2.2** in every module that uses it (#1559). Its HTTP
  introspection endpoint omitted `cnf`, so a resource server introspecting
  through it accepted a DPoP-bound token presented as Bearer. Its `FAPI2`
  mode let jwt-bearer and token-exchange grants skip client authentication.
  Both are fixed in oneauth (its issue 434). mcpkit's own validators were
  not affected: `JWTValidator` reads `cnf` from the JWT, and
  `IntrospectionValidator` does not do DPoP yet.

### Added
- **DPoP (RFC 9449, SEP-1932), opt-in on both sides** (#803, #1557). SEP-1932 is
  still draft, so nothing changes unless configured.
  - Client: `ext/auth` `OAuthTokenSource.DPoPKey` binds every token to the
    key (`dpop_jkt`, proofs on the token and refresh requests) and presents
    it under the `DPoP` scheme with a fresh proof per request, answering a
    server's `use_dpop_nonce` once. The transport hook is the new
    `core.ProofTokenSource`.
  - Server: `ext/auth` `JWTConfig.DPoP` and `RequireDPoP` check the proof
    against the token's `cnf.jkt`, refuse a bound token presented as
    `Bearer`, send `DPoP` challenges with `invalid_dpop_proof` /
    `use_dpop_nonce`, and advertise `dpop_signing_alg_values_supported` in
    PRM. `core.AuthResponseHeaders` lets an auth error carry the
    `DPoP-Nonce` header.
  - Upstream client conformance is now 43/43, with `auth/dpop` and
    `auth/dpop-nonce` passing.

### Changed
- **oneauth v0.2.0, then v0.2.1** (#1556, #1557). v0.2.0 brings the DPoP,
  FAPI 2.0 and security-audit work. v0.2.1 adds `DPoPKey.ProofWithNonce`,
  which the client's nonce retry uses.

## [0.8.0] - 2026-10-15

### Security
- **`golang.org/x/net` v0.60.0** in all 49 modules that use it, fixing
  GO-2026-6617, reachable from `examples/mcpskills-walkthrough` (#1550).

### Added
- **`experimental/ext/events`: `Registry.ChangeSchema`** replaces an event
  type's `inputSchema` and/or `payloadSchema` in place. An additive change
  keeps every subscription; a breaking one ends push and webhook subscriptions
  with `-32026 {feature, reason: "schema_changed"}`, then announces
  `list_changed`. The caller says which (#1465).
- **`experimental/ext/events`: `list_changed` over `subscriptions/listen`.**
  The server registers `eventsListChanged` and echoes it only when it declared
  `listChanged: true`; the Go client gains the listen API, and the client
  conformance suite runs on both lifecycles (#1505).
- **`ext/auth/cmd/mcp-auth-proxy`** fronts an OAuth-protected MCP server with a
  loopback endpoint that adds the bearer token, logging in headlessly and again
  on any 401. **`make conf-events-remote`** uses it to grade another
  implementation's events server, `metronome-mcp.fly.dev` by default (#1535).
- **Events conformance** now quotes SEP-3415 on every row (#1502) and grades
  stream-mode refusal, the catalog-change rows, 410 survival, `lastError` and a
  cross-tenant check that can now fail (#1417, #1465, #1529). `make
  testconf-events` is 122 / 1 / 12 against kitchen-sink.
- **`experimental/ext/agents`: `notifications/agents/list_changed`.** The
  extension declares `listChanged: true`, registers the `agentsListChanged`
  filter key, and `AddAgent` / `RemoveAgent` broadcast. `NotifyListChanged`
  covers changes the registry cannot see (#1393).
- **Agents Go client: `Cache`** keeps the roster and each agent's details for
  their `ttlMs`, drops entries on `agent_not_found`, never caches
  `invalid_agent_definition`, and re-lists after `Invalidate`.
  `WatchListChanged` wires the notification to it (#1393).
- **Agents Go client: `RoleTable`** resolves `modelRoutingHint` to a host's
  own models, escalating to a larger role rather than downgrading, and
  `LargestRole` merges several agents' hints (#1393).
- **`ext/skills`: cache attributes on `resources/directory/read`.** The result
  now carries `ttlMs` and `cacheScope`, as `skills/list` and `skills/get`
  already do, following `ext-skills#157`. Defaults to `DefaultListTTLMs` and
  `public`. `WithDirectoryReadCacheHints` overrides both.
- **`experimental/ext/agents`: step-up.** `AgentDef.ScopeChallenge` keeps an
  agent in a caller's roster while refusing `agents/get` with a 403
  `insufficient_scope` challenge until the caller holds the named scopes.
  Agents hidden by `Visible` still answer `agent_not_found`.
  `Config.ResourceMetadataURL` fills the challenge's `resource_metadata`, and
  the Go client's `StepUpScopes` reads the scopes back (#1393).
- **`core.InsufficientScopeChallenge`** builds a 403 `WWW-Authenticate` value
  without depending on `ext/auth`, whose `WWWAuth403Desc` now delegates to it.
- **`examples/agents/discovery`**, a walkthrough of the agents extension:
  discovery, scoped tools, invocation through `tools/call`, per-caller
  filtering, step-up and `list_changed`, on both wires (#1393).
- **`make testconf-agents`**, conformance scenarios for agents-wg#22 graded
  against `examples/agents/discovery --conformance-agents` (stage 8k, `INFO`).
  Check IDs use the placeholder `sep-9998` until the SEP is numbered (#1393).

### Changed
- **`experimental/ext/events`: `events/stream` honours the declared
  `delivery`.** A source that can stream but declares no `push` is refused with
  `-32026 {feature: deliveryMode, value: push}`, as poll and subscribe already
  refused their modes. A source that declares nothing still derives push from
  its capability (#1417).
- **`ext/auth`: `OAuthTokenSource` binds its callback listener before client
  registration** and hands that socket to oneauth, so the port registered is
  the port served. A `CallbackPort` something else holds now fails before a
  client is registered (#1539, #1538).
- **Go toolchain floor 1.26.9** across all modules, and oneauth v0.1.40
  (typed login errors, not yet branched on).
- **`testconf-events` / `conf-events-remote` take a free port** when
  `EVENTS_PORT` / `EVENTS_REMOTE_PORT` is unset, so two sessions can run them at
  once; a pinned port that is held still refuses (#1534).
- **`experimental/ext/agents` advertises `io.modelcontextprotocol/agents`**, the
  identifier agents-wg#22 defines, in place of `io.mcpkit/agents`. The
  implementation now matches the SEP, which was the condition for switching.
  **Wire-breaking**: a host that negotiated the old key no longer finds the
  extension. Hosts using `agents.ExtensionID` follow automatically (#1393).

### Fixed
- **`make check-release-workflows`** runs its PyYAML-importing checker under
  `uv run` when available, which failed with `ModuleNotFoundError` at the
  v0.7.2 release step (#1533).

## [0.7.2] - 2026-10-14

A patch release whose main fix is stdio: mcpkit now speaks MCP's
newline-delimited framing, so an mcpkit stdio server answers spec-following
hosts. It also brings `subscriptions/listen` to the 2026-07-28 schema with
filter keys extensions can define, moves `experimental/ext/agents` to the
agents-wg#22 wire shape, and renumbers the Events error codes to SEP-3415.
Some of this is wire-breaking (pre-1.0, per `RELEASING.md`). Full write-up:
[`docs/releases/v0.7.2.md`](docs/releases/v0.7.2.md).

### Added
- **Extensions can add `subscriptions/listen` filter keys.**
  `Server.RegisterSubscriptionFilter` takes a key and an `Accept` hook that
  decides, per request, whether to honor it and which notifications it
  matches. `server.ListChangedFilterKey` covers the boolean case (#1504).
- **`Client.Listen`** opens a `subscriptions/listen` stream, returns after the
  acknowledgement with the honored filter, and routes notifications by method
  (#1504).
- **Protocol version `2025-06-18`** is supported. It was missing, so a client
  pinned to it was negotiated up to `2026-07-28` and failed (#1519).
- **`experimental/ext/events`: `Config.ChatGPTCompat`** also declares the
  capability at top-level `capabilities.events`, which is where ChatGPT reads
  it. Off by default, through a generic `core.Extension.TopLevel` hook (#1501).
- **`experimental/ext/events/clients/go`: `Stream` reconnects a silent
  stream** with its last cursor after twice the heartbeat interval, as
  SEP-3415 asks. `StreamOptions.DisableReconnect` keeps the single call
  (#1503). The client also gained a poll loop and a conformance driver.
- **`make exercise-events`** runs both events conformance suites into one
  table, and `make conf-events-setup` creates their checkouts (#1500).

### Changed
- **stdio is newline-delimited (wire-breaking for the client).** The server
  detects the framing from the client's first byte and answers in kind, so
  older mcpkit clients keep working. The client now defaults to
  newline-delimited; `client.WithStdioFraming` and `client.WithCommandFraming`
  select `Content-Length` for a server built before this release (#1517).
- **JSON-RPC batches are refused on 2025-06-18 and later**, which removed
  them. Streamable HTTP answers 400 with one `-32600`, and nothing in the
  batch runs. Earlier versions are unchanged (#1519).
- **`experimental/ext/agents` follows agents-wg#22 at `9b16840e`
  (breaking).** Cards are `{name, description, capabilities}`, `agents/get
  {name}` returns a flat result with `modelRoutingHint`, both results carry
  `resultType`, `ttlMs` and `cacheScope` (private by default), and errors carry
  `data.reason`. `AgentDef.Tools` is a list of tool names resolved against the
  registry per request, and `delegateTool`, `exampleTasks`, `tasksEnabled`
  and `skillUri` are gone (#1393).
- **`experimental/ext/events`: error codes follow SEP-3415 (wire-breaking).**
  The five Events codes move from `-32011..-32015` to `-32023..-32027`
  (`NotFound`, `Forbidden`, `ResourceExhausted`, `Unsupported`,
  `CallbackEndpointError`). The old numbers sit in the range the core
  specification leaves to implementations and never assigns, and both
  SEP-3415 and the design sketch (upstream PR 11) renumbered them. Code that
  compares against `events.ErrCode*` needs no change. Code or clients matching
  on the literal numbers do (#1501).
- **`subscriptions/listen` follows the 2026-07-28 schema.** The
  `subscriptionId` is the listen request's JSON-RPC id rather than a minted
  `sub-...` string, the acknowledgement carries the honored filter in
  `params.notifications`, and `notifications` is required. A base key is
  honored only when the matching `listChanged` capability is advertised
  (#1504).
- **Breaking:** `server/stateless.SubscribeFilter` and its `Matches` are gone,
  replaced by `core.SubscriptionFilter`. `NewAcknowledgedFrame` and
  `NewTaggedFrame` take the subscription id as `json.RawMessage` (#1504).

### Fixed
- **Typed notification params reach listen streams intact.** A struct passed
  to `Broadcast` was nested under `"data"` on a `subscriptions/listen` frame,
  and any `_meta` it carried was dropped (#1504).
- **`experimental/ext/events`: the final `events/stream` result carries the
  subscription ID** in `_meta`, as SEP-3415 says (#1501).
- **Conformance suites refuse to grade a fixture they did not start**, when
  its port is already held or it died during startup (#1513).

## [0.7.1] - 2026-09-25

A patch release for `ext/tasks`: tasks can report progress through
`statusMessage`, and a status update racing `tasks/cancel` no longer turns a
cancelled task into a completed one. No protocol changes and no breaking API
changes. Full write-up: [`docs/releases/v0.7.1.md`](docs/releases/v0.7.1.md).

### Added
- **`ext/tasks`: `TaskContext.SetStatusMessage(msg)`** sets a running task's
  `statusMessage` and sends `notifications/tasks`. SEP-2663 forbids
  `notifications/progress` on a task and points at `statusMessage` instead,
  but there was no public way to set it (#1490).

### Fixed
- **`ext/tasks`: a status update no longer revives a finished task.**
  `TaskStore.Update` has no terminal guard, so a `SetStatus(TaskWorking)` that
  landed after `tasks/cancel` moved the task back to `working`, and the
  handler's result was then stored over it: a cancelled task reported
  `completed`. `SetStatus` and `SetStatusMessage` now return
  `tasks.ErrTaskTerminal` and change nothing once the task is terminal. The
  `input_required` transitions inside `TaskElicit` / `TaskSample` go through
  the same guard, and every update now stamps `lastUpdatedAt` (#1490).
- **`ext/skills` doc comments and the skills walkthrough describe
  `skills/list` / `skills/get`** rather than the index removed in v0.6.0. The
  walkthrough's archive digest step no longer always reports a mismatch
  (walkthrough in #1489).

### Changed
- **`make bump-root` repoints sibling pins in tagged modules**, with a fixture
  self-test in CI, so a release no longer needs hand edits (#1489).
- **`make audit` fails on a gitleaks finding** instead of reporting it as a
  missing tool (#1489).

## [0.7.0] - 2026-09-25

A minor release consolidating 57 PRs since v0.6.0. Two tagged modules,
`experimental/ext/events` and `ext/ui`, break behaviour on the wire, so this is
a minor rather than a patch. Full write-up:
[`docs/releases/v0.7.0.md`](docs/releases/v0.7.0.md).

**Breaking:** Events webhooks are signed with the decoded secret, endpoints must
answer a verification challenge before they get a subscription, `http://`
callbacks are refused, and `events/poll` and `events/subscribe` honour each
type's `delivery` list. The `ext/ui` bridge JS sends MCP Apps `2026-01-26` wire
shapes, so hosts written against the old bridge output need updating. Migration
for each is in the write-up.

The Go toolchain floor is now 1.26.6, which clears five standard-library
vulnerabilities (#1485). `cmd/mcpskills`, which did not compile at v0.6.0, builds
again (#1487). Install it from source until #1488 lands.

This is the first release whose tag-triggered workflows are expected to run
(#1411, #1413). Confirm with `make check-release-workflows V=v0.7.0`.

### Breaking
- **`experimental/ext/events`: webhook signatures key the HMAC on the decoded
  secret** (#1432), as the spec defines, rather than on the literal `whsec_...`
  string. Out-of-tree receivers must decode too. `eventsclient.Receiver`, the
  Python client and the whole-enchilada receiver are updated. The legacy
  `X-MCP-Signature` mode is unchanged.
- **`experimental/ext/events`: webhook endpoints are verified before any
  delivery** (#1444). `events/subscribe` POSTs a signed
  `{"type":"verification","challenge":…}` envelope to `delivery.url` and only
  creates the subscription if the nonce is echoed in a 2xx body. Otherwise it
  fails with `-32015` and `data.reason` `challenge_failed` or a connection
  category. **Receivers that do not answer stop getting new subscriptions.**
  `eventsclient.Receiver` and the Python client answer automatically. Other
  receivers call `events.AnswerVerificationChallenge` and must be listening
  before they subscribe. `WithUnsafeSkipEndpointVerification()` restores the old
  behaviour. Waivers: `WithWebhookDeliveryAllowlist`, `WithPreVerifier` /
  `WithPreVerifiedDeliveryURL`, and the receiver-published document below.
- **`experimental/ext/events`: `events/subscribe` and `events/unsubscribe`
  enforce the spec** (#1434). An `http://` callback is refused with `-32602`
  unless `WithUnsafeWebhookAllowPlaintextCallbacks()` is set, and
  `WithWebhookAllowPrivateNetworks(true)` no longer implies it. A subscribe for a
  mode the type does not advertise returns `-32014`. An unsubscribe naming no
  subscription returns `-32011` instead of success. `WebhookRegistry.Unregister`
  returns a `bool`. A source with no declared `Delivery` now advertises
  `webhook` whenever a webhook registry exists, not only when it can stream.
- **`experimental/ext/events`: `events/poll` honours the descriptor's
  `delivery` list** (#1416). Polling a type whose `delivery` omits `poll`
  returns `-32014 Unsupported`. A source with no declared `Delivery` gets one
  derived at registration: `poll`, plus `push` if it implements `Subscribe`,
  plus `webhook` if a webhook registry exists.
- **`ext/ui` bridge JS speaks the MCP Apps `2026-01-26` wire shapes** (#1452).
  `MCPApp.updateModelContext(params)` sends `{content?, structuredContent?}` as
  given instead of wrapping it in `{context}`. `downloadFile` takes the spec
  `{contents}` object, and the old `(url, filename)` form still works and becomes
  a single `resource_link`. `requestTeardown()` sends
  `ui/notifications/request-teardown` and `log()` sends `notifications/message`
  (`{level, logger, data}`) instead of the non-spec `ui/teardown` and `ui/log`.
  `hostCapabilities` is read from the initialize result's `hostCapabilities`
  (it was always `{}` against a spec host). Messages from any window other than
  the parent are ignored. **Hosts that answered `ui/initialize` with
  `capabilities` instead of `hostCapabilities`, or that relied on `ui/log` or
  `ui/teardown`, need updating.** View code needs no change.

### Added
- **`ext/ui`: `AppHost` answers the View's `ui/*` host requests itself** (#1456).
  `ui/open-link`, `ui/download-file`, `ui/message`, `ui/request-display-mode`
  and `ui/update-model-context` go to the `HostHandlers` passed with
  `ui.WithHostHandlers` instead of being forwarded to the MCP server, which
  cannot answer them. A nil handler returns `-32601`, bad params `-32602`, and
  a handler can pick its own code with `ui.HostError`.
  `ui/request-display-mode` with no handler answers `inline`
  (`ui.DefaultDisplayMode`), since the spec requires an answer. Other View
  notifications (`size-changed`, `request-teardown`, `notifications/message`)
  reach `HostHandlers.Notification`. Those five methods used to fail at the
  server as unknown methods, so no working setup depended on the old path. A
  fixture recorded from the real bridge JS is replayed through `AppHost` in
  tests, so the two halves cannot drift apart unnoticed.
- **`ext/ui`: mcpkit's View extras work on upstream's `App`** (#1475).
  `ext/ui/assets/mcp-app-extras.js` (ES module, types in `mcp-app-extras.d.ts`)
  exports the SEP-2356 file picker (`selectFile`, `selectFiles`) and
  `withTraceRelay(transport, provider)`, which stamps SEP-414 trace context onto
  outbound requests and notifications of any MCP transport, including
  upstream's `PostMessageTransport`. The bridge now uses the same modules, and
  CI checks both bundles against their sources. `MCPApp.hostInfo` is new (#1452).
- **`experimental/ext/events`: receiver-published well-known document** (#1449,
  opt-in). With `WithWellKnownReceiverDocs()`, a callback is verified without a
  challenge when its origin serves `/.well-known/mcp-webhook-receiver.json`
  covering its path. Publish one with `events.WellKnownReceiverHandler`.
- **`experimental/ext/events`: `YieldGap`** (#1427), public `CanonicalKey` and
  `DeriveSubscriptionID` (#1430), `WebhookRegistry.UnsafeAllowCallbackOrigins`
  (#1462), `WebhookRegistry.PostGapByEventName` (#1469), and `EventsExtension`,
  which declares the capability under
  `capabilities.extensions["io.modelcontextprotocol/events"]` (#1416, #1424).
  v0.6.0 declared no Events capability, and the top-level form #1416 briefly
  added never shipped, so this is additive.
- **`examples/apps/any-frontend`** (#1474): one Go backend serving the same App
  through the mcpkit bridge, upstream `App`, React `useApp`, and `App` with the
  extras, driven by a Playwright suite in CI.

### Changed
- **`core.ClientSupportsExtension` reads the SEP-2575 per-request envelope**
  (#1458), so `ClientSupportsUI`, `ClientSupportsTasks` and the `BaseContext`
  methods return true on the stateless wire for a client that declared the
  extension there. They returned false for every stateless client. Same API,
  and the old answer was wrong, so this is a change rather than a break. The
  session wire is unaffected.
- **Verification POSTs are rate-limited per destination host** (#1448), 60 a
  minute by default. Over budget, `events/subscribe` answers `-32013` with
  `data.limit` `verifications_per_host`. Tune with `WithVerificationRateLimit`.
- **A source's gap and termination reach its webhook subscribers** (#1466).
  `YieldGap` sends a `gap` envelope with the source's latest cursor and
  `YieldTerminated` sends `terminated` and removes the subscription. `PostGap`
  with an empty cursor sends nothing.
- **Push frames carry the subscription id in `_meta`** (#1433), on every
  `notifications/events/*` frame. The top-level `requestId` stays.
- **The events stack is one compose file** (#1384). `docker-compose.yaml` is
  gone and `make up` layers `compose.dev.yaml` over `events-stack.yaml`, with
  follow-up fixes to the smoke script, stale recipes and `just clean-backends`.
  `examples/agents/deep-agent-supervisor` is removed.
- **Release process:** `make tag-push` pushes the root tag separately so tag
  workflows fire (#1411), and `make check-release-workflows V=<tag>` confirms
  they did (#1413).
- **Constraint C8:** recipes dispatch to `scripts/` and do not hold shell logic,
  gated by `make check-recipe-complexity`. The baseline went from 66 to 0.
- The bridge tests run in CI against upstream's ext-apps schemas.
  `docs/APPS_DESIGN.md` records frontend independence as a design decision. A
  prose pass across the published docs, and dependency updates including the
  OTel log family in lock-step at v0.22.0.

### Fixed
- **`cmd/mcpskills` compiles against the current `ext/skills`** (#1487). At
  v0.6.0 it called the removed `ListSkills` and `ErrNestedSkill`. `inspect` now
  uses `skills/list` and its JSON drops `indexSchema` and `type`, and `verify`
  accepts nested skills.
- **Go toolchain floor raised to 1.26.6** (#1485), clearing GO-2026-6218,
  GO-2026-6090, GO-2026-6089, GO-2026-6091 and GO-2026-5972.
- **`client` `list_changed` tests no longer race the GET SSE stream** (#1484,
  contributed by hy3560, fixes #1482).
- **Failure-based GC now drops suspended no-expiry webhook subscriptions**
  (#1447). A suspended target received no deliveries, so its GC window was never
  checked again and it stayed in the store indefinitely.
- **`stores/gorm` persists `VerifiedAt` (#1444), `Subject` and `SessionID`
  (#1445)**, so a subscription restored after a restart keeps its verification
  and can still be ended by backchannel logout. New columns default to `''` and
  `AutoMigrate` adds them to existing tables.
- **Push sends no `truncated: true` when the source has no position** (#1468),
  per the spec's rule for types without replay.
- **`events/poll` always returns an `events` array and `events/list` is sorted**
  (#1416). **`InProcessAppBridge` `tools/list` is sorted** (#1408).
- **The bridge answers `ui/resource-teardown` as a request and answers `ping`**
  (#1452). Host-context updates merge, `toolcancelled` carries `reason`, and
  `ui/notifications/initialized` goes out before anything a `connected`
  listener sends.
- Examples: the discord walkthrough subscribes with `arguments`, not `params`
  (#1445), and the skills security harness asserts the `ResolveRelative` defense
  for a `file://` reference (#1445). A flaky `TestWaitForTaskTimeout` compares
  errors with `errors.Is` (#1406).

### Conformance
- `testconf-events` drives all five scenarios: discovery 12/12, poll 30/30,
  push 20/20, webhook 25/26, webhook-delivery 23/23. kitchen-sink gained the
  `--conformance-events` controls the scenarios need (#1427, #1429, #1430,
  #1446, #1447, #1462, #1464, #1467). The one red row,
  `subscribe-auth-required`, is untestable rather than a defect.

## [0.6.0] - 2026-09-17

A minor release consolidating 37 PRs since v0.5.2. Three tagged modules break
API, so this is a minor rather than a patch. Full write-up:
[`docs/releases/v0.6.0.md`](docs/releases/v0.6.0.md).

**Breaking:** `ext/skills` deletes the `skill://index.json` surface in favour of
`skills/list` and `skills/get`; `experimental/ext/events` renames two duration
fields that were wrong against the spec; `experimental/ext/agents` moves its
extension ID to a vendor namespace. Migration recipes for each are in the
write-up.

### Breaking
- **`ext/skills`: `skill://index.json` and everything serving it is removed**,
  per the 2026-08-21 SEP-2640 revision. Gone: `IndexURI`, `IndexPath`,
  `IndexSchemaURI`, `IsIndexURI`, `IndexResourceDef`, `Index`, `IndexEntry`,
  `NewIndex`, `SkillType`, `MetaKeyFileDigests`, `FileDigest`,
  `Provider.Catalog`, `Client.ListSkills`, `Client.ReadSkillFileVerified`,
  `WithoutIndex`. Enumerate with `skills/list`, fetch with `skills/get`. The
  `_meta` version counter moved onto the `skills/list` result rather than being
  dropped.
- **`experimental/ext/events`: `nextPollSeconds` becomes `nextPollMs` (5 becomes
  5000) and `maxAge` in seconds becomes `maxAgeMs` in milliseconds**, across
  `events/poll`, `events/subscribe` and `events/stream`. In Go,
  `MaxAgeSeconds` becomes `MaxAgeMs` on `RegisterParams`, `WebhookTarget` and
  the GORM row. mcpkit had shipped the pre-rename names for four months against
  a spec that renamed them in 2026-05.
- **`experimental/ext/agents`: extension ID moves from
  `io.modelcontextprotocol/agents` to `io.mcpkit/agents`**, since no SEP defines
  the primitive and the working group has not chosen among three wire shapes.

### Fixed
- **Middleware bypass on the SEP-2575 stateless wire.** `resources/read` did not
  run the middleware chain, so a rate limiter, audit hook or authorization gate
  applied to `tools/call` and `prompts/get` and silently did not apply to
  resource reads. Where the middleware is an authorization gate this is a bypass:
  a caller refused a tool could ask for the resource instead. The session wire
  was never affected. Also completes template matching on the stateless wire,
  which previously returned `-32602 unknown resource`.
- **Extension settings are inlined per SEP-2133**, which maps an extension
  identifier straight to its settings object. mcpkit wrapped them in an
  `{id, specVersion, stability, config}` envelope of its own, so a conformant
  client reading `extensions[id].directoryRead` found nothing and
  `resources/directory/read` was served but invisible.
- **`ext/skills` accepts any URI scheme.** `ParseURI` required exactly `skill`,
  refusing a conforming catalog served under a domain-native scheme, which
  SEP-2640 explicitly permits.

### Added
- **SEP-2640 `skills/list` and `skills/get`**, server and client, with the
  `SkillEntry` shape, frontmatter verification, size checks, server page-size
  options and a cursor-following directory read.
- **Nested skills are permitted**, per the 2026-08-21 SEP-2640 reversal.
- **`skills/get` carries `ttlMs` and `cacheScope`**, now REQUIRED by the stable
  spec page.
- **Request-time scope challenges across all primitives.**
  `core.ScopeChallengeFunc` decides per request and sees the request, so the
  answer can depend on the arguments. Available on `ToolDef`, `ResourceDef`,
  `ResourceTemplate` and `PromptDef`. `RequiredScopes` and `AcceptedScopes` are
  deprecated but fully honoured, so nothing changes for an existing server.
- **Events `list_changed` and termination on event-type removal.**
- **The events stack ships as one self-contained compose.**

### Changed
- **The agent SDK left the repository**, extracted to
  [chakra](https://github.com/panyam/chakra). Not a breaking change: those
  modules were never in `SUB_MODS_TO_TAG` and were never tagged. Old
  `agent/vX.Y.Z` tags stay resolvable.
- **`testconf-tasks-v2` and `testconf-mrtr` now grade mcpkit.** Both reported
  PASS for months while scoring upstream's own reference server. Suite runs also
  report the upstream worktree SHA and warn when it is behind.
- **New conformance coverage:** `testconf-events` (INFO), `testconf-skills`
  retargeted to upstream `main` and gated, and the SEP-2350 scope-challenge
  suite at 17/17. Server tier-check moves 30/30 to 31/31.
- CI and build hygiene, a prose sweep across the docs corpus, and dependency
  updates across the Go and npm module groups.

## [0.5.2] - 2026-08-21

A patch release. `ctx` now reaches the wire, so an ordinary MCP call is
cancellable; the rest is module and CI hygiene. No protocol changes and no
breaking API changes. Full write-up:
[`docs/releases/v0.5.2.md`](docs/releases/v0.5.2.md).

### Fixed
- **`ctx` is threaded to the transport**, so cancelling a context or setting a
  deadline actually stops an in-flight call. `Client.callImpl` accepted a `ctx`
  and dropped it before `callDirect`, and the streamable transport defaulted to
  `context.Background()` unless the caller hand-built a `CallContext`. Only the
  streamable HTTP transport honours cancellation; legacy SSE and the core
  adapter document that they ignore it, unchanged.
- **Five placeholder sibling pins resolve.** `verify-submodule-deps.sh` parsed
  only the root require and skipped sibling requires, so unresolvable pins
  passed CI.

### Changed
- **C4 extension isolation is a real CI gate** (`scripts/check-ext-isolation.sh`)
  rather than an unrun shell block in `CONSTRAINTS.md`. Membership derives from
  the module path, so new extension trees are covered on arrival.
- **The agent SDK left the release train.** `agent/` moved to
  `experimental/agent/`, absent from `SUB_MODS_TO_TAG`, untagged, no
  compatibility promise. See `VERSIONING.md` § Agent SDK.

## [0.5.1] - 2026-08-07

A security patch. Three dependencies carrying published advisories move to fixed
versions. No API, protocol, or behavior changes. Full write-up:
[`docs/releases/v0.5.1.md`](docs/releases/v0.5.1.md).

### Fixed
- **`golang.org/x/crypto` v0.51.0 to v0.52.0** across all 16 modules requiring
  it, clearing GO-2026-5021, GO-2026-5023, and GO-2026-5033. The dependency is
  indirect everywhere and no affected symbol is reachable from mcpkit code, so
  this is supply-chain hygiene rather than a fix for an exploitable path. All
  modules move in lock-step per `DEPENDENCY_POLICY.md`.
- **`vitest` 2.1.9 to 3.2.6** in `conformance/`, `tools/compat-reports`, and
  `tools/conformance-report`, the three development trees still on `^2.0.0`.
  `ext/ui/assets` and `agent/surfaces/web/web` were already on 4.x.
- **`hono` 4.12.14 to 4.13.1** in `examples/tasks/package-lock.json`, a
  transitive peer dependency. The advisory range is `hono <=4.12.33`, so the fix
  line sits above the 4.12 series.

## [0.5.0] - 2026-08-06

Agent web surface, `context.Context` through the whole client I/O surface, and
the last documentation gap in mcpkit's Tier 1 posture closed. API-breaking on
the client and on two module paths; no protocol capability is removed. Full
write-up: [`docs/releases/v0.5.0.md`](docs/releases/v0.5.0.md).

Two thirds of the release is the agent layer. The rest is a breaking but
mechanical client change that makes every call cancellable, a documentation
push that took the SEP-1730 audit from 42/48 to 48/48, and a security pass that
found four reachable advisories nothing was previously scanning for.

The client and server entry-point changes below came from external feedback on
the SDK's first-run experience. Migration guide:
[`docs/CLIENT_CONTEXT_MIGRATION.md`](docs/CLIENT_CONTEXT_MIGRATION.md).

### Fixed
- **`ListTools(nil)` no longer panics.** Passing an untyped `nil` for a
  `context.Context` crashed with a nil-pointer dereference in the pagination
  loop's per-item cancellation check (`client/iterators.go`). Go permits `nil`
  for a `context.Context` parameter and neither the compiler nor `go vet` flags
  it, so this compiled and then crashed at run time. Every exported method that
  accepts a context now normalizes `nil` to `context.Background()`. It is a
  crash guard, not an endorsement — pass a real context so cancellation works.
- **`Server.Register` no longer drops unsupported values silently.** The type
  switch had no `default`, so anything that was not a `Tool`, `Resource`,
  `ResourceTemplate`, `Prompt`, or `core.TypedToolResult` was discarded with no
  error, no log, and no failure until a caller hit the missing name. Writing
  `&server.Tool{...}` instead of `server.Tool{...}` was enough to lose a tool.
  It now panics with the offending type and argument index. `Register` takes
  `...any` so a single call can mix primitive kinds, which is why the type
  system cannot catch this; registration is a start-up action, so a panic
  surfaces it immediately.

### Added
- **`Server.Ready() <-chan struct{}` and `Server.Addr() string`.** `Run` and
  `ListenAndServe` block and bound their listener inside the goroutine they
  start, so a caller had no way to know when the port was reachable and had to
  sleep before connecting. `Ready` closes once the listener is bound; `Addr`
  reports the address it bound, which makes `":0"` usable. `Ready` never closes
  if the bind fails, so select on it together with the error from `Run`.
- **`Server.RunWithListener(ln net.Listener, opts ...TransportOption)`** serves
  on a listener the caller has already bound, so the port is accepting before
  serving starts and there is no window to race at all.

### Breaking
- **Every `client.Client` method that performs I/O now takes a
  `context.Context` first.** Previously the list methods took one and
  `ToolCall` / `ReadResource` / `Call` / `Connect` did not, which left the most
  common calls with no way to time out or cancel, and made the `nil`-context
  crash above easy to hit. Affects `Connect`, `Call`, `CallContext`, `ToolCall`,
  `ToolCallFull`, `ReadResource`, `ReadResourceFull`, `SubscribeResource`,
  `UnsubscribeResource`, `SetLogLevel`, `NotifyRootsChanged`, the four
  `ListXPage` helpers, and the package-level `ToolCall` / `ToolCallTyped` /
  task helpers (`GetTask`, `UpdateTask`, `CancelTask`, `GetTaskV1`,
  `GetTaskPayloadV1`, `ListTasksV1`, `CancelTaskV1`, `ToolCallAsTaskV1`).
  Accessors are unchanged. The compiler flags every call site; see the
  migration guide for the full before/after table, including the two shapes
  (variadic and generic helpers) that surface as type errors rather than
  "not enough arguments".
- **`Connect(ctx)` bounds the handshake, not the session** — mirroring
  `grpc.DialContext`. Once it returns `nil` the session outlives the context,
  so a short timeout is safe. `WithConnectTimeout` still applies and composes;
  whichever fires first wins. Use `Close` to end a session.

### Changed
- Requires `github.com/panyam/servicekit` v0.1.4 for its new
  `http.WithListener` option, which is what lets mcpkit bind before serving and
  report readiness honestly.

### Added (agent + protocol)
- **Agent web surface** (issue 1193). A browser surface over the same
  `agent/host` the terminal drives, on the same session at the same time.
  Per-session event log on `gocurrent.Queue` with replay from offset 0, a
  pending-ask barrier so an elicitation reaches every surface with first-answer
  wins, a Connect bridge with a server-streaming `Watch`, a DockView + Solid
  frontend with five observability panels (sub-agent tree, activity timeline,
  memory inspector, tool-call and offload inspector, budget gauges), multi-
  session routing by `session_id`, and RunStore-backed persistence.
  PR 1201, 1205, 1206, 1208, 1209, 1210, 1211, 1214, 1226.
- **Server-declared agent discovery** (epic 1142). `experimental/ext/agents`
  implements the Agents WG pre-SEP wire primitive: `agents/list` returns a
  roster without tool schemas, `agents/get` resolves one agent's instructions
  and scoped tools. Only discovery is new wire surface; invocation rides the
  existing `tools/call`. Includes a Go client SDK, an `AgentSource` bridge,
  SEP-414 discovery spans, and a deep-agent supervisor demo. PR 1181, 1186,
  1190, 1191.
- **`preempt` signal kind** with a kind-aware barrier break, parent-granted
  rather than child-authoritative, and the opt-in interruptible turn.
  PR 1170, 1178.
- **Four primitive guides and 25 Go `Example` functions**, where the repo
  previously had none. `docs/COMPLETIONS.md`, `docs/PROMPTS.md`,
  `docs/ELICITATION.md`, and a Ping section in `ARCHITECTURE.md`. Completions
  was the only core capability slot with no user-facing documentation; prompts
  was the only core primitive with no dedicated prose. The examples run under
  `go test`, so the guides cannot drift. PR 1229, 1231, 1232, 1233.

### Breaking (additional)
- **`agent/web` moved to `agent/surfaces/web`** and `cmd/agentchat` to
  `agent/surfaces/chat`, grouping the surfaces under one parent. Import paths
  change; there is no shim, because the agent modules have never carried a
  release tag. PR 1223.
- **Elicitation responses are validated against `requestedSchema`.** An
  accepted response that returns a string where the server asked for an
  `integer`, a value outside a declared `enum`, or omits a `required` property
  now gets `-32602` with a structured error list instead of being forwarded.
  Opt out with `client.WithElicitationValidation(false)`; mirrors
  `server.WithSchemaValidation(false)`, and both default to on. PR 1234.

### Fixed (security)
- **Four reachable advisories nothing was scanning for.** `govulncheck ./...`
  is module-scoped and does not descend into nested modules, so the root scan
  covered the root module and nothing else, leaving all 24 published
  sub-modules unscanned including `ext/auth`. Fixing the scan surfaced
  GO-2025-3540 (`redis/go-redis/v9`), GO-2026-5970 (`golang.org/x/text`),
  GO-2026-6061 (`google.golang.org/grpc`), and GO-2026-5004 (`jackc/pgx/v5`),
  all reachable from mcpkit's own code and all now bumped. `stores/redis` is
  published, so 0.4.0 shipped with a reachable go-redis advisory.
  PR 1216, 1222.
- **A vulnerable pillow resolution** kept alive purely by a
  `requires-python = ">=3.9"` floor nothing needed. PR 1236.
- **The `pre-push` hook had been blocking every push** for anyone who ran
  `make setup-hooks`, via a stale path left behind by a module move. PR 1224.
- **Host-side SEP-2640 skills hardening**: origin tagging so a skill body
  carries its origin label before entering context, and per-origin name
  resolution so a bare name served by more than one origin returns a
  disambiguation prompt rather than silently first-matching. PR 1185, 1187.

### Changed (supply chain + CI)
- **A weekly `vulncheck` workflow and a monthly repo-wide dependency sweep**,
  both time-triggered because the advisory database moves independently of the
  code. PR 1224, 1227.
- **Two new CI gates.** `make check-dep-consistency` fails when a third-party
  dependency is pinned at two or more versions across published modules, since
  MVS resolves to the maximum and a split pin means some modules silently build
  against a version their `go.mod` does not name. `make check-dependabot-dirs`
  fails when a configured Dependabot directory no longer exists, which is how
  one npm tree went unmonitored. PR 1227, 1236.
- **Dependabot rescoped**: Go updates move as one lock-step sweep rather than
  per-directory PRs, which could not satisfy the lock-step rule the dependency
  policy requires. PR 1227.
- **`make` is the only task runner CI uses.** CI installed a third-party action
  to run six recipes `make` already had. Justfiles remain as an experiment;
  `make` is authoritative when they disagree. PR 1235.
- **Repository history rewritten.** 141 MB of committed build artifacts purged,
  taking the repository from 466 MB to 23 MB. Commit SHAs changed; no published
  module content did, verified by comparing every tag's tree SHA before and
  after, so `sum.golang.org` checksums for released versions remain valid. A
  `pre-commit` hook and CI gate now reject committed executables by magic bytes.

## [0.4.0] - 2026-08-03

Full notes: [`docs/releases/v0.4.0.md`](docs/releases/v0.4.0.md).

API-breaking bundle. 0.4.0 gathers the backward-incompatible API changes we
had queued behind a version boundary while mcpkit still has no external clients
to migrate. It does **not** remove any protocol capability. The SEP-2577
Roots / Sampling / Logging surfaces stay in place with their `// Deprecated:`
annotations; removal is deferred to a later release (tracked separately),
no earlier than the spec actually drops them (~2027). Keeping those surfaces
also preserves conformance against the deprecated-but-in-spec features on the
targeted spec version.

### Breaking
- **`core.Request.Params` is now `core.RawJSON`** (was `json.RawMessage`) —
  issue 733 slice 3, the final slice of the params-handling change. Read it with
  `req.Params.Bind(&typed)` / `.Meta()` / `.Field(key)` and the raw bytes with
  `req.Params.Raw()`; construct with `core.NewRawJSON(bytes)` or
  `core.MarshalRawJSON(v)`. A notification is still a `Request` with no ID, so
  its params flip too. Wire output is byte-identical — `Request.MarshalJSON`
  preserves param omission (JSON-RPC forbids `"params":null`). The transitional
  `ParamsLazy()` bridge is removed (`req.Params` *is* the cached parse now).
  Breaking for anyone constructing or reading `core.Request.Params` directly.
- **conformant-by-default** — safe-default SEP options flip from opt-in to
  opt-out. `server.NewServer(info)` now emits the SEP-2549 cache-control hints
  by default: list responses (tools/prompts/resources/templates) carry
  `ttlMs: 0` + `cacheScope: "public"`; `resources/read` carries `ttlMs: 0` +
  `cacheScope: "private"` (conservative — read content often varies per user).
  `ttlMs: 0` is "immediately stale", the same effective behavior as omitting the
  field but present so the SEP-2549 MUST check passes. Handlers still override
  per-read. New `server.WithoutListCacheControl()` /
  `server.WithoutReadResourceCacheControl()` opt-outs restore omission.
  *Behavior change:* list/read responses that previously omitted these fields
  now include them. (issue 496)
- **`QuotaStore` lifted to root `stores/`; `EventName` field renamed to `Key`.**
  The reservation-counter shape is generic `(Principal, Key) → counter`; the
  events SDK maps its `EventName` call sites through a one-line adapter. Breaking
  for external `QuotaStore` implementors (experimental surface). (issue 774)

### Added / Fixed
- **Go toolchain floor raised to 1.26.5** across the root module and every
  sub-module. Clears **GO-2026-5856** (Encrypted Client Hello privacy leak in
  the `crypto/tls` standard library, reachable from `server.ListenAndServe` and
  `client.DoWithAuthRetry`), fixed in go1.26.5. `just audit`'s govulncheck stage
  is green on the shipped toolchain.
- **Fixed a data race on `Client.transport`.** `doConnect` published the
  transport field while a concurrent `Close` (reachable via `client.Group`'s
  async connect) read it, both unsynchronized. Both accesses now go through the
  existing `Client` mutex, with the lock scoped to the field read/write so a
  `Close` racing an in-flight connect still cancels without blocking. Surfaced
  by `go test -race` under the go1.26.5 scheduler.
- **Generalized `resultType` discriminator + DiscoverResult caching hints
  (2026-07-28 final revision, issue 1174).** Every result the server emits on
  the 2026-07-28 wire now carries the required `resultType` field (stamped
  `"complete"` when a result type doesn't set its own; the MRTR
  `"input_required"` and tasks `"task"` variants keep their values), via a
  new `core.InjectResultTypeIntoResult` applied at both dispatch chokepoints
  — always on the stateless wire, feature-gated on the legacy wire so
  pre-draft sessions keep byte-identical output. `DiscoverResult` gains the
  now-required `ttlMs` + `cacheScope` fields (conformant defaults: 0,
  public). Clears 11 of the 13 wire-schema-valid failures surfaced by
  upstream conformance's new per-version schema validation; the remaining
  task-envelope errors are an upstream validator gap (no `resultType: task`
  branch), annotated in `conformance/known-gaps.yaml`.
- **CIMD advertised-support gate + SEP-2207 refresh-token registration.**
  `OAuthTokenSource` now prefers its configured `ClientMetadataURL` as the
  client_id exactly when the AS advertises
  `client_id_metadata_document_supported` (SEP-991 SHOULD; the flag surfaced
  by oneauth v0.1.36), falling back to DCR when the AS does not advertise it
  and DCR is available; a CIMD-only configuration still presents the URL
  best-effort. `DefaultClientRegistration()` now declares
  `refresh_token` alongside `authorization_code` in `grant_types`
  (SEP-2207). Clears the last two client-conformance warnings: the full
  suite's baseline is down to the two SEP-1932-gated DPoP scenarios.
  oneauth bumped to v0.1.36 across all consuming modules.
- **Adaptive-probe protocol-version header (SEP-2575).** The
  `ClientModeAdaptive` / `ClientModeStateless` `server/discover` probe now
  carries the `MCP-Protocol-Version` HTTP header matching its
  `_meta.protocolVersion`. The header was previously attached only after the
  client flipped to the stateless wire, so a compliant stateless-only server
  (which MUST reject headerless requests) rejected the probe itself and
  adaptive mode could never connect. Surfaced by the SEP-2352
  `auth/authorization-server-migration` conformance scenario, which now
  passes 3/3 — the AS-change re-registration machinery (issue 500 cluster D)
  was already correct once the wire connected. (issue 1100)
- **`auth.JWTBearerTokenSource` — RFC 7523 JWT-bearer grant for workload
  identity federation (SEP-1933, issue 1101).** A `core.TokenSource` for
  workloads whose identity is attested out-of-band: the caller supplies the
  signed assertion (static or via `AssertionProvider` for rotating platform
  credentials) and the source exchanges it at the discovered AS with
  `grant_type=urn:ietf:params:oauth:grant-type:jwt-bearer`, no browser and no
  client secret. Scope step-up via `TokenForScopes`; a failed exchange is
  surfaced verbatim with no self-retry or grant fallback per RFC 7523. Flips
  the `auth/wif-jwt-bearer` conformance extension scenario to pass (12/12
  checks).
- **2025-03-26 legacy OAuth discovery fallback (issue 451, reversed wontfix).**
  `ext/auth.DiscoverMCPAuth` now falls back to the 2025-03-26 authorization
  spec's discovery shape when the server publishes no Protected Resource
  Metadata: AS metadata at the origin's `oauth-authorization-server`
  well-known path, then the legacy default endpoints (`/authorize`, `/token`,
  `/register` at the origin). Reached only on a definitive 404 at both RFC
  9728 PRM locations — any other PRM failure still errors, so a modern
  server's flow cannot be downgraded, and a `WWW-Authenticate`-advertised PRM
  URL never falls back. New `MCPAuthInfo.LegacyDiscovery` field; `PRM` is nil
  on this path (nil-guard added to `ClientCredentialsTokenSource`). Flips the
  two `auth/2025-03-26-*` conformance scenarios to pass: Client: Auth
  aggregate 16/16.
- **Client conformance wired into tier-check.** `scripts/refresh-conformance.sh`
  now builds `cmd/testclient` and passes it via `--client-cmd`, so
  `CONFORMANCE.md` scores the client scenario suites (Client: Core, Client:
  Auth) alongside the server ones — previously reported as skipped 0/0. New
  `testconf-client` target runs upstream's full client suite (core + auth +
  backcompat + extensions + draft, the same set tier-check runs) against
  `conformance/baseline.yml`. `cmd/testclient`'s best-effort fallback tool
  call now synthesizes arguments from the tool's input schema instead of
  sending empty args (fixes the `tools_call` scenario, which grades argument
  types). Remaining client failures are extension/draft/backcompat categories,
  annotated in `conformance/known-gaps.yaml`.
- **SEP-2575 final-revision `_meta` identity alignment (spec PR 3002).**
  `clientInfo` in the per-request `_meta` envelope is now optional on the
  stateless wire: requests that omit it are served instead of rejected with
  `-32602` (clients SHOULD still send it, and mcpkit's client does). Servers
  now stamp `_meta["io.modelcontextprotocol/serverInfo"]` on every stateless
  success result via new `core.InjectServerInfoIntoResult` (caller-set values
  win; error responses are not stamped), restoring the server identity the
  removed `initialize` handshake used to carry. *Wire change:* `serverInfo`
  moved out of the `server/discover` result body into the result `_meta`;
  `client.DiscoverResult` reads the `_meta` form first and falls back to the
  pre-3002 body field, so older draft servers keep working. New
  `core.MetaKeyServerInfo` and `core.ResultMeta`. Both fields are
  self-reported and unverified, for display/logging/debugging only.
- **`core.RawJSON`** — a typed, parse-once wrapper for JSON-RPC raw values
  (params / `_meta` / …) with `Bind` / `Meta` / `Field` helpers; wire-transparent
  (round-trips identically to `json.RawMessage`). This is the read-side type
  behind the `Request.Params` flip above (issue 733). Every metadata reader on
  one request shares a single parse: the trace middleware's `_meta` readers
  (trace context / baggage / tracelink) and the SEP-2575 `_meta` gate now read
  through one cached parse instead of each re-scanning params. `Meta()` extracts
  only the `_meta` bytes and never copies a large `arguments` sibling, so
  metadata-only decode stays flat-allocation regardless of payload size —
  ~3× faster + ~3× less alloc on large `tools/call` payloads, and trace + gate
  together scan params once (2× faster at 1 MB).
- **Panic recovery in library goroutines** — a panic in a tool/background
  goroutine is recovered and surfaced as an error instead of crashing the host
  process. (issue 420)
- **v2 task-store multi-tenant isolation** — new `server.WithTaskBucketKeyer`
  derives the per-request task-store bucket from a `context.Context` (e.g. an
  auth subject) instead of the transport session. On the SEP-2575 stateless
  wire every task otherwise keys under `sessionID=""`, so tenants shared one
  bucket; the keyer closes that hole. Applies to v1 and v2, both wires; default
  behavior unchanged (session-ID keying). No `ext/auth` dependency. (issue 485)
- **`ClientModeStateless` works against discover-less servers** — `Connect` no
  longer hard-requires `server/discover`, so mcpkit connects to draft servers
  that don't expose discovery. (issue 829)
- **Protocol hardening** — server validates `Mcp-Name` for `prompts/get`
  (SEP-2243, issue 838), validates the `MCP-Protocol-Version` header against the
  body `protocolVersion` on `initialize` (issue 422), and rejects a duplicate
  `initialize` after a session is established (opt back in with
  `server.WithAllowReinitialize()`, issue 421).
- **Spec-compliant version negotiation** — on `initialize`, an unsupported
  requested `protocolVersion` now negotiates the server's preferred (latest)
  supported version and replies with it, instead of erroring with `-32602`
  (MCP 2025-03-26 §Version Negotiation). An absent `protocolVersion` is still
  rejected as malformed. *Behavior change:* a client that previously relied on
  the error must now check the returned `protocolVersion`.
- **Version feature-set resolver** — the version-gated behaviors (SEP-2243
  routing-header validation, SEP-2575 stateless `_meta` requirement) now resolve
  through a single `featuresForVersion` table (`server/protocol_features.go`)
  instead of scattered `negotiatedVersion == "..."` checks, so a new
  version-gated SEP is wired in one place across both wires.
- **`server.WithSupportedVersions(...)`** — override the accepted protocol
  versions per server so operators can drop older ones (e.g. refuse
  `2024-11-05`). `initialize` negotiates within the configured set (requests
  outside it get the set's preferred version); a post-init
  `MCP-Protocol-Version` header outside the set is HTTP 400. The stateless wire
  advertises its own draft-version set independently. (issue 419)

### Deprecated (unchanged in 0.4.0 — removal deferred)
- SEP-2577 Roots / Sampling / Logging surfaces keep their `// Deprecated:`
  blocks and full runtime behavior. Removal is deferred to a future release
  (no earlier than the spec drops them, ~2027). See
  [`docs/SEP_2577_DEPRECATIONS.md`](docs/SEP_2577_DEPRECATIONS.md).

### Already-landed breaks carried since 0.3.0 (documented here for the record)
- Handler return ABI is sealed-interface: `ToolHandler` returns
  `(core.ToolResponse, error)`, `PromptHandler` returns
  `(core.PromptResponse, error)`. (issue 486 / PR 487)
- experimental events request field renamed `params` → `arguments` on the wire
  and in Go structs. (PR 778)
- experimental events error codes generalized to the spec's reusable set.
  (issue 491)
- Error-code alignment landed on `main` since v0.3.0:
  `UnsupportedProtocolVersion` → **-32022**; `resources/read` cache defaults now
  applied on the stateless wire.

[0.4.0]: https://github.com/panyam/mcpkit/releases/tag/v0.4.0

## [0.3.0] - 2026-06-29

Full notes: [`docs/releases/v0.3.0.md`](docs/releases/v0.3.0.md).

### Breaking
- Error codes renumbered for SEP-2907: `HeaderMismatch` -32001 → -32020,
  `MissingRequiredClientCapability` -32003 → -32021. Clients that switch on
  the numeric code must update. (PR 813)

### Added
- `examples/common` `--wire` flag for SEP-2575 wire selection, adopted across
  the non-UI examples; dual-mode audit + `make verify-dual` harness. (PR 826, PR 828, PR 836, issue 478)
- External stateless-draft conformance checker report — the client graded on
  the `2026-07-28` wire via `make testconf-external-checker`. (PR 830)
- Auth `step-up-keycloak` SUT exercising the `AcceptedScopes` OR-hierarchy and
  `includeGrantedScopes`, with `tests/keycloak` integration. (PR 819, PR 822)

### Changed
- Stateless wire (SEP-2575): middleware `*core.AuthError` now surfaces as
  HTTP 403 + `WWW-Authenticate` (was -32603 / 200); non-`AuthError` middleware
  errors map to 401 for legacy parity. (PR 816, issue 815)
- `OAuthTokenSource` defers scope acquisition until a challenge selects the
  scope; standalone `Token()` returns `ErrNoTokenYet` until armed. (PR 820, issue 818)
- Tasks v2 (SEP-2663) and MRTR (SEP-2322) conformance suites retargeted at
  `modelcontextprotocol/conformance` `main` (merged upstream).
- experimental events: `eventId` is now globally unique (random).
- `scripts/verify-submodule-deps.sh` discovers sub-modules dynamically.

### Fixed
- Stateless wire runs SEP-2356 file-input validation before the handler. (PR 834)
- Client emits the `Mcp-Name` routing header for task ops on the stateless wire. (PR 832)
- Client honors `WWW-Authenticate scope=` on 401 retry per RFC 6750 §3.1;
  scope-challenge 403s advertise the `resource_metadata` link. (PR 819)
- `step-up-keycloak` no longer forces stateless mode by default. (PR 821)
- `CAPABILITIES.md` protocol-negotiation version list corrected.

[0.7.0]: https://github.com/panyam/mcpkit/releases/tag/v0.7.0
[0.6.0]: https://github.com/panyam/mcpkit/releases/tag/v0.6.0
[0.5.2]: https://github.com/panyam/mcpkit/releases/tag/v0.5.2
[0.5.1]: https://github.com/panyam/mcpkit/releases/tag/v0.5.1
[0.5.0]: https://github.com/panyam/mcpkit/releases/tag/v0.5.0
[0.4.0]: https://github.com/panyam/mcpkit/releases/tag/v0.4.0
[0.3.0]: https://github.com/panyam/mcpkit/releases/tag/v0.3.0
