# Next steps

Where each line of work left off. Work items live in GitHub issues; this file points at them.
Maintained by /checkpoint: one thread per branch, pruned when the branch merges.

## At a glance

- Mission #1737 (server_card, active): 3/3 tickets closed (#1738 merged as PR #1743 @ 60635b18), and `make exercise-server-card` passes there with the webhook identity check. Decided 2026-11-20: it stays open until conformance#550 (Server Card scenario) lands upstream, then runs that scenario against mcpkit and gets the user's by-eye check before closing. Events sends `v1a`, and the v2a question is open in tasks-events-wg.
- #1729 (testconf-skills back to upstream main) is still `waiting` on conformance#590. Upstream draft conformance#638 waits for a SEP number.
- Mission #1554 (apps_host, active): 0/11, and its exercise (`make test-apps-playwright`) has never been logged. Run it for a baseline before #1454, the AppHost View lifecycle.
- Mission #1806 (policy enforcement) is open with no tickets yet.
- #1812 (P2): a demo where Claude Code drives a page you'd recognise, with no chat in the page. The last LangGraph check in `make exercise-aipage` got a 401 from the shell's API key, so rerun it with a working key.
- Events (SEP-3415 Final): #1802 (heartbeat grant, `Mcp-Param`) and #1804 (retry caps and the retry control) merged 2026-12-17, and `make testconf-events` passes with no failures. Upstream conformance 521 is re-pinned to the ext-events Beta page and waits on Luca's re-review. In 541, the reconnect row's 3x rewrite (#1736) waits on KK's PR for `heartbeatMs` on the mock's `active`. The new client rows are conformance#636.
- protogen moved to protokit (panyam/protokit#37) and is gone from mcpkit (#1809). `ext/protomcp` registers `protoc-gen-mcp` output on protokit v0.6.0, and its `Supports` declares elicitation and sampling for protokit's registration check (#1810). protogen's tickets now live in protokit (#59, #60, #61).
- `origin/deps/sweep-2026-12` holds one minor-sweep commit (2026-12-01), with no PR, and supersedes `deps/sweep-2026-11`. Open a PR for it, or redo the sweep on main.
- eventkit: #1818 and #1823 merged 2026-12-23, so the events buffer stores and both Buses run on eventkit v0.0.2. No release has them yet, since v0.8.38 is older. Next, release mcpkit. chakra's step (panyam/chakra#683) needs that release, and it's parked on its own trigger.
- #1822 (P2, bug): two concurrent requests with one token can race in `ext/auth`, and one loses its claims. A tenant-scoped `events/poll` then skips a page. Decide whether it goes ahead of the missions.
- This run: dropped #1821 (PR #1823 merged) and the closed missions #1701 and #1683, keeping their open follow-ups.

## Across threads

- Conformance fork checkouts (`../conf-events*`) are shared between sessions: one worktree per session (CLAUDE.md, conformance/NOTES.md).
