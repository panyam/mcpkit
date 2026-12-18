# Next steps

Where each line of work left off. Work items live in GitHub issues; this file points at them.
Maintained by /checkpoint: one thread per branch, pruned when the branch merges.

## At a glance

- Mission #1737 (server_card, active): 3/3 tickets closed (#1738 merged as PR #1743 @ 60635b18), and `make exercise-server-card` passes there with the webhook identity check. Decided 2026-11-20: it stays open until conformance#550 (Server Card scenario) lands upstream, then runs that scenario against mcpkit and gets the user's by-eye check before closing. Events sends `v1a`, and the v2a question is open in tasks-events-wg.
- Mission #1701 (progressive_disclosure, active): 6/7. #1726 merged as PR #1807 @ 22303859: groups client scenarios, and upstream draft conformance#638 (issue #637), which stays a draft until the SEP is numbered. Only #1729 is left, and it's `waiting` on conformance#590. Next: decide whether the mission closes on its exercise or waits for #1729.
- Mission #1554 (apps_host, active): 0/11, and its exercise (`make test-apps-playwright`) has never been logged. Run it for a baseline before #1454, the AppHost View lifecycle.
- Mission #1683 (ai_inside_ui): 5/5 tickets closed, issue open. It closes after a by-hand Lanternfall run from Claude Code through `rooms-channel`. `make exercise-aipage` last passed 2026-11-09 @ b67480db.
- Mission #1580 (host_completion): 7/8. Only #1576 (A2A client) is left, and it's `waiting`.
- Events (SEP-3415 Final): #1802 (heartbeat grant, `Mcp-Param`) and #1804 (retry caps and the retry control) merged 2026-12-17, and `make testconf-events` passes with no failures. Upstream conformance 521 is re-pinned to the ext-events Beta page and waits on Luca's re-review. In 541, the reconnect row's 3x rewrite (#1736) waits on KK's PR for `heartbeatMs` on the mock's `active`. The new client rows are conformance#636.
- protogen moved to protokit (panyam/protokit#37): `ext/protomcp` passes tool hints and `_meta` through on protokit v0.5.4 (#1803), and `core.ToolMeta.Extra` holds extra `_meta` keys. The bookservice example shows a read-only hint. Phase 4 deprecates `experimental/ext/protogen`.
- `origin/deps/sweep-2026-11` holds one minor-sweep commit on top of v0.8.15, with no PR. Open a PR for it, or redo the sweep on main.
- This run: merged #1807, closing #1726, #1799 (stateless `EmitLog` at the request's `_meta` `logLevel`) and #1808 (upstream groups PR, opened as conformance#638). `../conf-groups` fast-forwarded to fork 2026a15, which `testconf-groups` now needs for the client scenarios.

## Across threads

- Conformance fork checkouts (`../conf-events*`) are shared between sessions: one worktree per session (CLAUDE.md, conformance/NOTES.md).
