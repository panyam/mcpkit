# Next steps

Where each line of work left off. Work items live in GitHub issues; this file points at them.
Maintained by /checkpoint: one thread per branch, pruned when the branch merges.

## At a glance

- Mission #1737 (server_card, active): 3/3 tickets closed (#1738 merged as PR #1743 @ 60635b18), and `make exercise-server-card` passes there with the webhook identity check. Decided 2026-11-20: it stays open until conformance#550 (Server Card scenario) lands upstream, then runs that scenario against mcpkit and gets the user's by-eye check before closing. Events sends `v1a`, and the v2a question is open in tasks-events-wg.
- Mission #1701 (progressive_disclosure, active): 5/7. #1708 closed. Next is #1726, the groups client scenarios and the upstream PR. The WG's TS prototype (PR 20) still nests `groups/get` under `contents`.
- Mission #1554 (apps_host, active): 0/11, and its exercise (`make test-apps-playwright`) has never been logged. Run it for a baseline before #1454, the AppHost View lifecycle.
- Mission #1683 (ai_inside_ui): 5/5 tickets closed, issue open. It closes after a by-hand Lanternfall run from Claude Code through `rooms-channel`. `make exercise-aipage` last passed 2026-11-09 @ b67480db.
- Mission #1580 (host_completion): 7/8. Only #1576 (A2A client) is left, and it's `waiting`.
- Events (SEP-3415 Final): #1802 (heartbeat grant, `Mcp-Param`) and #1804 (retry caps and the retry control) merged 2026-12-17, and `make testconf-events` passes with no failures. Upstream conformance 521 is re-pinned to the ext-events Beta page and waits on Luca's re-review. In 541, the reconnect row's 3x rewrite (#1736) waits on KK's PR for `heartbeatMs` on the mock's `active`. The new client rows are conformance#636.
- protogen moved to protokit (panyam/protokit#37): `ext/protomcp` and the bookservice example run on protokit v0.5.1 (#1800, #1801). Next here: pass `Tool.Annotations` and `Tool.Meta` through `ext/protomcp` after protokit releases #53. Phase 4 deprecates `experimental/ext/protogen`.
- `origin/deps/sweep-2026-11` holds one minor-sweep commit on top of v0.8.15, with no PR. Open a PR for it, or redo the sweep on main.
- This run: merged #1802 and #1804, closing #1733, #1734 and #1796, and closed #1735. #1802 also fixed two local-ci re-run failures (`check_tag_set` walked into nested worktrees, `wasm_exec.js` copied read-only).

## Across threads

- Conformance fork checkouts (`../conf-events*`) are shared between sessions: one worktree per session (CLAUDE.md, conformance/NOTES.md).
