# Next steps

Where each line of work left off. Work items live in GitHub issues; this file points at them.
Maintained by /checkpoint: one thread per branch, pruned when the branch merges.

## At a glance

- Mission #1737 (server_card, active): 3/3 tickets closed (#1738 merged as PR #1743 @ 60635b18), and `make exercise-server-card` passes there with the webhook identity check. Decided 2026-11-20: it stays open until conformance#550 (Server Card scenario) lands upstream, then runs that scenario against mcpkit and gets the user's by-eye check before closing. Events sends `v1a`, and the v2a question is open in tasks-events-wg.
- Mission #1701 (progressive_disclosure): closed 2026-12-17 on a passing `make exercise-disclosure` @ 22303859. #1729 moved off it and is still `waiting` on conformance#590. Upstream draft conformance#638 waits for a SEP number.
- Mission #1554 (apps_host, active): 0/11, and its exercise (`make test-apps-playwright`) has never been logged. Run it for a baseline before #1454, the AppHost View lifecycle.
- Mission #1580 (host_completion): 7/8. Only #1576 (A2A client) is left, and it's `waiting`. Mission #1806 (policy enforcement) is open with no tickets yet.
- Mission #1683 (ai_inside_ui) closed 2026-12-18 after the by-hand Claude Code run. `make exercise-aipage` passed @ 7249bebd, but the LangGraph check got a 401 from the shell's API key. Follow-up: #1812 (P2), a demo where Claude Code drives a page you'd recognise, with no chat in the page. #1811 (shared page widgets) was closed: mcpkit ships no chat component, and chat inside the page belongs to chakra's `<chakra-chat>`.
- Mission #1580 (host_completion): 7/8. Only #1576 (A2A client) is left, and it's `waiting`.
- Events (SEP-3415 Final): #1802 (heartbeat grant, `Mcp-Param`) and #1804 (retry caps and the retry control) merged 2026-12-17, and `make testconf-events` passes with no failures. Upstream conformance 521 is re-pinned to the ext-events Beta page and waits on Luca's re-review. In 541, the reconnect row's 3x rewrite (#1736) waits on KK's PR for `heartbeatMs` on the mock's `active`. The new client rows are conformance#636.
- protogen moved to protokit (panyam/protokit#37) and is gone from mcpkit (#1809). `ext/protomcp` registers `protoc-gen-mcp` output on protokit v0.6.0, and its `Supports` declares elicitation and sampling for protokit's registration check (#1810). protogen's tickets now live in protokit (#59, #60, #61).
- `origin/deps/sweep-2026-12` holds one minor-sweep commit (2026-12-01), with no PR, and supersedes `deps/sweep-2026-11`. Open a PR for it, or redo the sweep on main.
- This run: merged #1810 (`ext/protomcp` declares `Supports` for protokit v0.6.0). Dropped the #1683 line (mission closed 2026-12-18). The deps line now points at `deps/sweep-2026-12`.

## Across threads

- Conformance fork checkouts (`../conf-events*`) are shared between sessions: one worktree per session (CLAUDE.md, conformance/NOTES.md).
