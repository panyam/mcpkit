# Next steps

Where each line of work left off. Work items live in GitHub issues; this file points at them.
Maintained by /checkpoint: one thread per branch, pruned when the branch merges.

## At a glance

- Mission #1737 (server_card, active): 3/3 tickets closed (#1738 merged as PR #1743 @ 60635b18), and `make exercise-server-card` passes there with the webhook identity check. Decided 2026-11-20: it stays open until conformance#550 (Server Card scenario) lands upstream, then runs that scenario against mcpkit and gets the user's by-eye check before closing. Events sends `v1a`, and the v2a question is open in tasks-events-wg.
- #1729 (testconf-skills back to upstream main) is still `waiting` on conformance#590. Upstream draft conformance#638 waits for a SEP number.
- Mission #1554 (apps_host, active): 0/11, and its exercise (`make test-apps-playwright`) has never been logged. Run it for a baseline before #1454, the AppHost View lifecycle.
- Mission #1806 (policy enforcement) is open with no tickets yet.
- #1812 (P2): a demo where Claude Code drives a page you'd recognise, with no chat in the page. The last LangGraph check in `make exercise-aipage` got a 401 from the shell's API key, so rerun it with a working key.
- Events (SEP-3415 Final): Upstream conformance 521 is re-pinned to the ext-events Beta page and waits on Luca's re-review. In 541, the reconnect row's 3x rewrite (#1736) waits on KK's PR for `heartbeatMs` on the mock's `active`. The new client rows are conformance#636.
- `origin/deps/sweep-2026-12` holds one minor-sweep commit (2026-12-01), with no PR, and supersedes `deps/sweep-2026-11`. Open a PR for it, or redo the sweep on main.
- eventkit: chakra's step (panyam/chakra#683) needs mcpkit v0.8.39 or later, and it's parked on its own trigger.
- Advisories GHSA-xq7g-mxr8-g33m and GHSA-3w85-hg4c-9j9c, and slyds' GHSA-cqw2-83xf-89f3, are published. CVEs were requested for all three by 2026-12-24. If one has no CVE or question from GitHub by early January, check on its page that the request went in. Once the numbers arrive, add them to the release notes for mcpkit v0.8.39 and v0.8.40 and slyds v0.4.0.
- This run: merged PR #1829 (validators require `Audience`, closes #1828) and released v0.9.0 (2026-12-24). Dropped the finished protogen, #1802 and #1804 notes.

## Across threads

- Conformance fork checkouts (`../conf-events*`) are shared between sessions: one worktree per session (CLAUDE.md, conformance/NOTES.md).
