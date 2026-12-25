# conformance/ — implementation notes

How the suites are wired and the failure classes that have fooled us. For the posture itself see
the repo-root `CONFORMANCE.md` (generated) and `UPSTREAM_AUDIT.md`.

---

## The suites are brand-neutral, on purpose

`conformance/*/` assert **what the spec says, not what mcpkit does.** mcpkit-specific behavior
(echoing SEP-2243 routing headers on responses, for instance) belongs in `server/*_test.go`, never
in a conformance scenario.

The suites are the marketing. Keep them framed as "what any server must do".

---

## `MCPCONFORMANCE_*_PATH` per-suite paths

Defined in `conformance/justfile` via a generated `path-defaults.just`. Most `testconf-*` targets
point at a worktree of the [`panyam/mcpconformance`](https://github.com/panyam/mcpconformance) fork
mostly because some SEPs still live on draft branches. Tasks v2, MRTR, and stateless point at
[`modelcontextprotocol/conformance`](https://github.com/modelcontextprotocol/conformance) `main`
directly, since those scenarios merged upstream.

Defaults, resolved relative to `conformance/justfile`:

| Var | Points at |
|---|---|
| `MCPCONFORMANCE_TASKS_V2_PATH`, `MCPCONFORMANCE_MRTR_PATH` | `../conf-upstream-main` (upstream `main`) |
| `MCPCONFORMANCE_BASE_PATH` | `../conf-upstream-main` (audit + stateless) |
| `MCPCONFORMANCE_FILE_INPUTS_PATH`, `MCPCONFORMANCE_AUTH_PATH` | `../conf-pending` (fork `pending`), created by `make conf-pending-setup` |
| `MCPCONFORMANCE_SKILLS_PATH` | `../conf-upstream-main` (upstream `main`, retargeted once PR 330 merged) |
| `MCPCONFORMANCE_EVENTS_PATH` | `../conf-events` (fork `feat/events-conformance-suite`, upstream PR 521) |
| `MCPCONFORMANCE_EVENTS_CLIENT_PATH` | `../conf-events-client` (fork `feat/events-client-conformance`, upstream PR 541, a worktree of `../conf-events`) |

Override per invocation when a SEP splits to its own branch awaiting upstream approval. Each target
fail-fasts with a remediation message if its path is missing. The root `Makefile` runs
`make -C conformance`, so a relative override on the `make` line resolves from `conformance/`, not
the repo root. Pass an absolute path.

`MCPCONFORMANCE_BASE_PATH` must stay on upstream, because the audit reads the canonical scenario set and
fork drift would defeat its purpose.

**Rebuild after moving a worktree.** The harness runs `node dist/index.js`, so a stale `dist/` runs
the OLD scenarios and a `--scenario <new-name>` silently matches nothing. The conf scripts now call
`build_conf_dist` (in `conformance/scripts/_common.sh`), which rebuilds unconditionally rather than
guarding on `[ ! -f dist/index.js ]`. That guard cannot tell a fresh build from one left over before
a `git pull`, and it bit us: a `dist/` predating the conformance PR 468 merge kept reporting the
issue 424 wire-schema failures that had already been fixed upstream.

Running a scenario by hand (`node dist/index.js server --scenario …`) skips `build_conf_dist`
entirely, so it grades whatever was last built. Twice in one session a hand run reported the numbers
from before a suite commit, once as a missing row and once as a missing control. `npm run build`
first, or grep `dist/index.js` for the new check id.

**Two kinds of stale, and only one is auto-fixed.** Rebuilding `dist/` fixes a stale *build* of the
checked-out commit. It does nothing about a stale *checkout*, where the worktree itself sits behind
upstream and the whole suite is old. `require_conf_dir` therefore calls `conf_source_status`, which
prints the checked-out branch and SHA on every run and warns when the worktree is behind its tracked
branch:

```
MCPCONFORMANCE_MRTR_PATH: /path/to/conf-upstream-main
  checked out main @ a983ba9
  WARNING: MCPCONFORMANCE_MRTR_PATH is 3 commit(s) behind @{u}. Grading against an older suite.
           Re-run with CONF_PULL=1, or: git -C /path/to/conf-upstream-main pull --ff-only
```

It warns rather than pulling, on purpose. Auto-pulling would make a local `make testconf-*` start
failing in the middle of unrelated work because upstream landed a scenario, would mutate a worktree
four suites share (`../conf-upstream-main` backs tasks-v2, MRTR, client and stateless), and would
fight `check-conformance-stale`, which pins `upstream-conformance@<sha>` in `CONFORMANCE.md`. Pass
`CONF_PULL=1` to fast-forward deliberately. The freshness check is best-effort: offline, or on a
PR-ref worktree like `../conf-481` with no tracking branch, it degrades to just the SHA line.

This is the gap that let `../conf-pending` drift 45 commits behind without anyone noticing.

A warning at the top of a run still gets missed when the numbers come at the bottom. On 2026-10-22
`make exercise-events` printed `events-poll: Passed: 1/36` against a green tree, because
`../conf-events` sat 8 commits behind upstream and predated `Mcp-Name` on `events/*` (#1567). The
warning was there, a screen and a half above the table. So the warning names its path variable, and
`exercise-events` repeats any such line under its results (#1585).

**One session, one worktree.** The default paths are shared by every session on the machine, so two
sessions editing the fork at once edit the *same files*. On 2026-10-15, #1505 and #1529 were both
working in `../conf-events`, and either session's next `git add` would have swept up the other's work.
Before editing a fork checkout, look at `git status` there: anything modified that you didn't write
belongs to someone else, so leave it. Then work in a worktree of your own, and point the suite at it:

```bash
git -C ../conf-events fetch origin
git -C ../conf-events worktree add ../conf-events-<ticket> -b <branch> origin/feat/events-conformance-suite
ln -s ../conf-events/node_modules ../conf-events-<ticket>/node_modules
MCPCONFORMANCE_EVENTS_PATH=../conf-events-<ticket> make testconf-events
```

Push with `git push origin <branch>:feat/events-conformance-suite` once it fast-forwards, so the
fork branch (and the upstream PR it backs) moves without touching anyone's checkout.

Ports no longer collide (#1534). `testconf-events` takes the first free port from `:18101` and
`conf-events-remote` from `:18201`, so a second run beside a first lands on the next port instead of
waiting. Set `EVENTS_PORT` / `EVENTS_REMOTE_PORT` to pin one, and a pinned port that is held still
refuses through `require_port_free`, so an explicit choice is never silently moved. Two runs from
the *same* checkout still race on building `kitchen-sink-events`, which is one more reason for a
worktree per session.

---

## Two audit artifacts, grading different things

- **`UPSTREAM_AUDIT.md`** grades mcpkit against every scenario upstream currently ships, grouped by
  SEP. Regenerated by `make testconf-upstream-audit`, which runs inside the conformance umbrella
  and **exits 0 regardless of scenario verdicts**. It is informational, not a gate, but its
  inclusion keeps the committed snapshot fresh. The header carries no wall-clock timestamp, so the
  file only diffs when upstream advances, mcpkit advances, or a scenario flips. Each `fail` /
  `harness-gap` row is a follow-up. The `also-covered-by-fork` tag is **hand-maintained** in
  `scripts/conformance-audit-report.ts`. Update the `FORK_OVERLAP` map when SEP-fork targets gain
  or lose coverage.
- **`FIXTURE_AUDIT.md`** grades the fixtures, drivers, and scripts that *back* those tests,
  verifying we pass using the same API paths real users are taught to use rather than undocumented
  backdoors. Point-in-time, not auto-regenerated. Re-audit when a new fixture lands under
  `examples/`, when a typed helper obsoletes a JUSTIFIED entry, or before a release.

---

## Client harness (tier-check `--client-cmd`)

`cmd/testclient` is the runner-compatible client. `make testconf-client` runs upstream's full
`--suite all` (~1.3s, 43 scenarios) gated by `conformance/baseline.yml`. `refresh-conformance`
passes `--client-cmd` so `CONFORMANCE.md` and the badge carry client numbers.

**testclient wire selection is legacy-first with a stateless-signature retry**: pin
`ClientModeStateless` when connect fails with the `-32020` missing-`MCP-Protocol-Version` error. A
blanket `ClientModeAdaptive` **breaks** legacy mocks in the same suite (`tools_call`,
`elicitation-defaults`, `scope-step-up`), an empirical re-confirmation of the asymmetric SEP-2575
client default.

---

## The thin-shadow failure class

**A scenario that dies at setup emits a fraction of its check surface while the scenario-level
verdict still looks normal.** The migration scenario emitted 3 of the 31 countable checks for
months without anyone noticing, which is 3 of 16 unique substantive check IDs.

Mind the denominator. A run of that scenario writes 79 entries to `checks.json`, but 48 of them are
`incoming-request` / `outgoing-response` INFO rows, which are wire logs rather than conformance
checks. Only 31 are countable in the `Passed: N/M` summary, and those collapse to 16 unique IDs
because a check can emit more than once. An earlier version of this note said "3 of 79" and was
comparing the before-run's countable checks against the after-run's raw entry count.

Guard: `make testconf-client` snapshots per-scenario emitted-check counts into
`conformance/client-check-counts.json` (`scripts/check_client_check_counts.py`). A passing
scenario's count *dropping* fails the target. Refresh deliberately with
`CONF_CLIENT_UPDATE_COUNTS=1`. One known weakness is that the snapshot stores `len(checks)`, INFO rows
included, so it partly tracks HTTP traffic volume and will move a bit when request patterns change.

A systemic upstream fix is in flight as conformance PR 327, which was commented with this incident,
and as conformance issue 451, which asks for per-scenario expected-vs-emitted coverage. If 451
ships, we should retire this guard and its snapshot rather than keep maintaining them.

---

## A passing check is not an exercised check

Sibling to the thin-shadow class above, and it bit the SEP-2640 suite on 2026-09-04. A check can
report SUCCESS having verified nothing, because the condition it tests never arose.

The directory scenario issued one `resources/directory/read` and never followed `nextCursor`, so
every child-inspection check below it saw a single page. It passed for months, because every server
it had ever run against returned one page. mcpkit in particular hardcoded its page size to zero and
could not emit a cursor at all. The bug surfaced the first time the suite met a server with a
different default: `go-sdk#1238` configured with `DirectoryOptions{PageSize: 1}` put the
subdirectory on page two, and a **conformant** server was reported as failing.

Two guards worth applying to any new scenario:

- **Name what a check proves when the interesting case does not occur.** A pagination check that a
  harness cannot force should say "cursors are honoured when present", not claim pagination coverage.
- **Run against a second implementation before trusting the numbers.** Our own server is the one
  configuration guaranteed not to surprise us. The same 09-04 run that exposed this also caught a
  YAML normalization bug in the go-sdk, so the traffic went both ways.

---

## A green suite is not proof it graded mcpkit

Third member of the family above, and the worst of the three: the other two grade the wrong
*surface*, this one grades the wrong *implementation*. `testconf-tasks-v2` and `testconf-mrtr`
reported PASS for months while scoring upstream's own TypeScript reference server. They exported
`TASKS_SERVER_URL` / `MRTR_SERVER_URL` and ran an upstream vitest file; nothing upstream reads those
vars, and the test files spawn their own `everything-server.ts`. Fixed in #1358 by driving each
scenario through the CLI instead. The per-suite history is in `CONFORMANCE.md` footnotes 2 and 3.

**Before trusting a new or edited suite, prove it contacts our binary.** Cheapest check: break the
fixture so it *must* fail, and confirm the suite goes red. Nothing else caught this — tasks reported
an identical 48/48 with and without an upstream PR applied, which is what finally looked wrong.

**Break the code under test, not the fixture, when the scenarios discover at runtime.** The events
suite selects an event type by capability rather than by name, on purpose: nothing is hardcoded to a
fixture's names, so a scenario asks which types offer poll and takes one. That makes the obvious
break useless. Removing `poll` from `alert.fired` during #1416 left the suite at 29/29, because the
scenario simply chose `chat.message` instead, and a reader who stopped there would have concluded
the suite was not grading anything. Disabling the poll delivery gate in the library did turn
`sep-3415-poll-mode-unsupported` red, with a message naming the source. The rule generalises: a
fixture break only proves grading against a suite that cannot route around it, so for any
capability-discovering suite, break the behaviour the check describes.

**A suite's own notes go stale and will mislead you.** The `sep-3415.yaml` header (then
`sep-9999.yaml`) attributed `sep-3415-descriptor-input-schema` to `events.topology` alone and
recorded that #1381 had given the three kitchen-sink sources an `inputSchema`. Neither was true by
the time it was read: the failure was on `chat.message`, and no source in that example declared one.
The artifacts say what actually failed, so read `checks-*/\*/checks.json` rather than the prose
written about a previous run.

**Env vars are not a contract.** `FILE_INPUTS_SERVER_URL` and `AUTH_SERVER_URL` *are* read by the
fork's test files; `MRTR_SERVER_URL` and `TASKS_SERVER_URL` never were. Grep the target worktree
before assuming a var does anything.

**The fixture is not always the obvious example.** `testconf-mrtr` drives `cmd/testserver`, not
`examples/mrtr`, because the scenarios call `test_input_required_result_*` tools that only
`cmd/testserver/conformance_input_required.go` registers. Pointing a gate at an example that cannot
serve the fixtures gives you a gate that can never pass.

**A held port grades a stranger.** Every `conf-*.sh` here spawns its fixture on a fixed port in the
background, and the readiness loop breaks on the first answer from that port, whoever gives it. On
the first `make exercise-events` run after #1512, a leftover process held `:18101`. The fresh
kitchen-sink died on `bind: address already in use`, and discovery, poll and push came back green
against the leftover. The run only looked wrong because that process later went away and the
webhook scenarios failed. `require_port_free` (before the spawn) and `require_fixture_alive`
(after the loop) in `_common.sh` now make every fixture-spawning suite refuse instead, exiting 1
with the port's holder or the fixture's log tail (#1513). The suites never run in CI, so the guards
are self-tested there instead: `make check-conf-fixture-guards`.

## "Failed" in these suites means failed-or-unmeasurable

Upstream's policy (#248, `src/scenarios/untestable.ts`) is that a check whose prerequisite is
missing reports **red, not SKIPPED** — SKIPPED reads as green in pass counts, exit codes and
baselines, so a gap would be invisible to anyone burning down a list. Severity follows the
underlying requirement's keyword, so an untestable MUST is FAILURE and an untestable SHOULD is
WARNING.

The consequence is that a summary line cannot distinguish "you violated this" from "nobody can
check this". `events-webhook` once read `6 failed` when three were defects and three were
untestable. Every untestable check carries `details.untestable: true` and a `Not testable:` prefix
in its message, so the distinction is in the artifacts; our `testconf-*` wrappers print only the
ratio. Read `checks-*/*/checks.json` before believing a count, and see "Read the denominator" above
for the sibling trap.

The productive response is to remove the prerequisite gap rather than to soften the row. Of eleven
untestable rows in the events suite, six became real grades once the fixture could be provoked, and
one of those six immediately caught a defect nobody had evidence for.

The same trap applies when grading someone else's server. metronome on 2026-10-16 read
`push 13/20, 7 failed`, and every one of the seven was untestable from outside (no catalog control,
no fault injection, one credential). Zero were violations. Report a remote run as
pass / violated / untestable, never as the runner's ratio.

## The fork's own main goes stale

`origin` in the `conf-skills` worktree is `panyam/mcpconformance`, the fork, not
`modelcontextprotocol/conformance`. The fork's `main` lags the real upstream, so **"am I up to date
with `origin/main`" gives a false green**. Verified 2026-09-07: fork main sat at `74edef3` while
upstream main was at `a983ba93`, six days newer.

Check against the real thing:

```bash
gh api repos/modelcontextprotocol/conformance/commits/main --jq .sha
git merge-base --is-ancestor <that-sha> HEAD && echo in-branch
```

Related trap when reporting branch state: re-fetch before claiming a commit is unpushed. A fetch
taken several steps earlier is a snapshot, and "ahead 3" from a stale fetch reads exactly like real
unpushed work.

## Grading without the negotiated version

A check that reads a field without checking whether the negotiated protocol defines it is wrong in
**both** directions, not one. `sep-2640-skills-list-cache-attributes` warned when a pre-2026-07-28
server omitted `ttlMs` and `cacheScope`, which that schema does not define at all, so the server was
correct and the warning was noise. Above the floor the same check only warned where the fields are
required, so a genuinely missing field was under-reported.

`ctx.specVersion` is on `RunContext` and is the negotiated version. Gate on it: SKIPPED with a
version reason below the floor, SUCCESS or FAILURE above it. Reported by Sam Bloomberg against the
Go SDK, which was correct on both wires while the check mis-graded it on both.

## Read the denominator, not just the ratio

Upstream's runner builds the denominator from `SUCCESS + FAILURE` only (`src/runner/server.ts`,
and the same in `client.ts`), so a WARNING or a SKIPPED check falls out of **both** halves of the
ratio. A nine-check scenario with one warning prints `Passed: 8/8`, which at a glance is
indistinguishable from a scenario where one check never ran at all.

This cost real time on 2026-09-07. A draft review comment asserted that a FusionAuth fixture's
`8/8` meant the OR-hierarchy check had gone SKIPPED because `ACCEPTED_TOKEN` was unset. All nine
checks had in fact run and passed. The missing one was a WARNING for an unadvertised
`resource_metadata`, which the fixture author's own README stated plainly. The claim would have
been posted to a contributor had the numbers not been checked against the runner source first.

Read the `N failed, M warnings` tail alongside the ratio, always. Our own `testconf-*` wrappers
print `pass / fail / warn / skip` explicitly, so this only bites when reading upstream's default
output or a run someone has pasted.

## Debug the wire with a proxy, not by inference

Working out why a scenario's requests behaved differently from hand-rolled curl took several rounds
of guessing during the SEP-2350 work. A twenty-line logging proxy in front of the SUT answered it on
the first run. The stateless envelope carries the handshake in `_meta` and sends `Mcp-Method`,
neither of which is obvious from reading the scenario source.

## Writing to a repo we do not own

A fine-grained token gets 403 "Resource not accessible by personal access token" on
`modelcontextprotocol/*` writes, **even on a PR you authored**. Fine-grained tokens only reach repos
in their owner's account, so no setting fixes it. `gh pr create`, `gh pr edit`, REST
`PATCH /repos/{o}/{r}/pulls/{n}` and review comments are all affected. A `gh auth login` OAuth login
with `repo` scope does all of them (verified on PR 504, 2026-09-15).

**The fork's pre-push hook runs the whole suite, and a `timeout` wrapper kills it without a word.**
`conf-events` (and any clone of `panyam/mcpconformance`) has a lefthook `pre-push` that runs prettier
and all ~736 vitest tests, plus the browser tests, about 4.5 minutes. Wrapping the push in
`timeout 90` killed the hook partway through three times in one session and left the branch
unpushed with nothing on screen saying so, since the push is what prints and the push never ran.

The hook is now about six minutes, and that breaks SSH too. Git opens the SSH connection *before* the
hook runs, and GitHub drops it after a few idle minutes, so the hook passes and the push then fails
with `send-pack: unexpected disconnect` / `the remote end hung up`. Twice on 2026-10-15 the only
visible output was the hook's green summary. Push over HTTPS instead. HTTPS opens its connection
after the hook, and `gh`'s credential helper answers without a prompt:
`git -c credential.helper='!gh auth git-credential' push https://github.com/<fork>.git <local>:<branch>`.
Either way, confirm with `git ls-remote origin <branch>` rather than trusting the exit status.
In a backgrounded shell the same failure shows as exit 141 after the hook's summary (2026-12-17).
When the hook has just passed on that commit, `LEFTHOOK=0` skips the rerun. An `npm ci` in a scratch
worktree of the fork reinstalls the shared hook pointing at that worktree, so run
`npx lefthook install` from `../conf-events` afterwards.

**`modelcontextprotocol/conformance` dismisses stale reviews on push.** A commit landed after an
approval flips that review to `DISMISSED` and `reviewDecision` back to `REVIEW_REQUIRED`. This cost
PR 330 its approval on 2026-09-09, and routing a reviewer there in the first place took from 08-29
to 09-09, so it is not a cheap thing to spend. Batch changes into one push rather than trickling
them, and if the reviewer is already back in the PR the approval is spent anyway, which is the
window to land anything queued.

## Host obligations graded against a non-host

`sep-2640-client-verify-unlisted` grades a **host**, whose pass is refusing a read of a URI the
manifest does not list. An inspection tool has no concept of loading a skill and so has nothing to
refuse; it performs the read and reports the divergence, which is correct for what it is.

The two are wire-distinguishable, since a host that refuses produces no read and an inspector
produces one, but which answer is *correct* depends on what the SUT is and the harness has no way
to know that. MCP Inspector 2.6.0 is the first implementation other than mcpkit to run these five
scenarios: it satisfies `no-prefetch`, `verify-digest`, `verify-size` and `verify-frontmatter`, and
reports `verify-unlisted` as "surfaced" rather than passed, with the caveat spelled out in its own
writeup.

Raised on PR 330 with three options: label the scenario host-only and exclude it from a general
client run, give client scenarios a profile the runner declares, or leave the grading and document
that it grades hosts. Open as of 2026-09-10.

## A check that cannot fail is not a check

Two of the SEP-2640 capability checks shipped green while testing nothing, both caught in review of
PR 330:

- `sep-2640-capability-empty-object` reported a hardcoded `SUCCESS`. Behind it sat a worse bug:
  `skillsCapability` folded any non-object declaration into `undefined`, which downstream read as
  "extension not declared", so a server declaring the extension as `true` **skipped the entire
  suite and reported a clean run**. `declaredSkillsCapability` now separates absent from malformed.
  The base `DiscoverResult` schema rejects a non-object too, so `wire-schema-valid` was catching it
  all along and our scenario was masking it with a SKIP.
- `sep-2640-name-naming-rules` encoded three of the Agent Skills spec's four naming rules, so
  `pdf--processing` passed. The four are 1-64 characters, lowercase alphanumeric and hyphens, no
  leading or trailing hyphen, and **no consecutive hyphens**.

Both now have recorded negative controls in `server/skills/negative.test.ts`, which is the standing
rule on this branch: never publish a check's numbers without watching it fail.

The events suite found three more shapes of the same thing in one week (2026-09-24):

- **A verdict drawn from an outcome two rules share.** `ssrf-reject-non-routable` passed on the
  refusal of an `http://127.0.0.1` receiver, which the https rule produces on its own, so a server
  with no routability check passed (#1460). A probe has to be one only the rule under test can
  refuse, and here also needed a listener to tell a refusal from a dial that failed afterwards.
- **A negative test asserting only `WARNING`.** An untestable row is also a `WARNING`, so a test for
  "malformed envelope warns" passed against a scenario that never saw an envelope (#1463). Assert on
  the graded body (`details.body`) as well as the status.
- **A row graded in one scenario, against a target it does not apply to.**
  `truncated-false-when-no-replay` was graded only by poll, whose target replays, so it read
  `SKIPPED` while push broke the rule on every gap (#1468). A `SKIPPED` that nobody reads for the
  reason is the same blind spot as a green one.

## What SEP-2640 delegates, and what that means for checks

SEP-2640 delegates the skill format "entirely to the Agent Skills specification" and "defines only
the transport binding". The only frontmatter obligations it puts on a **server** are fidelity ones:
`frontmatter` MUST be identical in content to the `SKILL.md`, and the final `<skill-path>` segment
MUST equal `frontmatter.name`.

So an Agent Skills authoring rule is only checkable against a server when SEP-2640 restates it as
its own MUST. `name` qualifies, through the URI final-segment requirement, which is why
`sep-2640-name-naming-rules` legitimately grades a server. `description` max-1024 does not: a
server republishing an author's over-long description satisfies every SEP-2640 MUST it has, and the
non-conformant artifact is the skill. If a check for it is ever added it belongs folded into
`sep-2640-skillmd-frontmatter` as a WARNING, naming Agent Skills rather than SEP-2640 as the
authority. Every one of the 89 rows in `src/seps/sep-2640.yaml` carries a verbatim SEP quote, and
there is no sentence to quote for this one.

**SEP-2640 went Final on 2026-09-11** (`8075db4a` upstream; Accepted was `d6b31a03`, 2026-09-03).
We wrote the conformance tests that gated Final, and they merged as
`modelcontextprotocol/conformance` PR 330: three server scenarios and five client scenarios. Three
independent implementations passed them all: mcpkit, go-sdk and csharp-sdk. **Don't quote row or
check counts from prose.** An earlier `CLAUDE.md` said 96 rows and 89 checks against a merged file
holding 98 and 90. The yaml's own header was wrong by a similar margin in four places. Nothing
recomputes either number, so each one is a claim with a date. Read the counts from a
`traceability` run. Running it against another implementation found two bugs in the suite, and
mcpkit alone could reach neither. Per-SDK setup is in `RUNNING_SEP2640.md` on the conformance
branch, and more detail in `ext/skills/NOTES.md`.

## Adding a `testconf-*` target

Six places, and two independent CI gates. Passing the first gate says nothing about the second,
which is how #1378 went green on everything except `conformance-report` and had to go round again.

1. `conformance/scripts/conf-<name>.sh` — the runner. Source `_common.sh`, guard with
   `require_conf_dir`, `build_conf_dist`, spawn the fixture, run each scenario by exact name.
2. `conformance/Makefile` — the target, plus `.PHONY` and the `test:` umbrella.
3. `conformance/justfile`, root `Makefile`, root `justfile` — the three mirrors. `just` is the one
   people forget, and the drift check catches it.
4. `scripts/testall.sh` — both the `resolve_script` case arm **and** a `run_stage <label> 9 <name>
   <token> [info]` line.
5. `conformance/local-suites.yaml` — the manifest entry. Then
   `uv run scripts/gen_conf_paths.py --write`; never hand-edit `path-defaults.{mk,sh,just}`.
6. `make refresh-conformance`, and commit the regenerated `CONFORMANCE.md` **and**
   `docs/site/static/conformance/badge.json`.

Gate one is `check-local-suites-stale` (`uv run scripts/check_local_suites.py`): manifest vs
Makefile vs generated path-defaults. Gate two is `check-conformance-stale`: `CONFORMANCE.md` and the
badge are *rendered from* `local-suites.yaml`, so adding an entry staled them even though gate one
was clean. Run both locally before pushing.

The docs site needs nothing extra. `docs/site/content/conformance/index.html` is a shim
(`{{ renderMarkdownFile "CONFORMANCE.md" }}`), so step 6 is the site update; Pages rebuilds on merge.

---

## MCP Events suite

`testconf-events`, stage 8i, `INFO`. Drives `examples/events/kitchen-sink`; scenarios live on
`feat/events-conformance-suite` of the fork and are proposed upstream as
`modelcontextprotocol/conformance` PR 521 (server) and PR 541 (client, stacked on it), both out of
draft since 2026-10-16. The upstream runner puts extension scenarios on the draft lifecycle,
`2026-07-28`, without any `--spec-version` (`resolvedSpecVersion` in `src/runner/server.ts`), so the
events scenarios have always run on that wire. Every declared row in `sep-3415.yaml` is emitted;
rows a single-principal harness cannot grade (`error-forbidden`, the `authz-*` pair) are
`excluded:` with that reason rather than declared and untested.

The client half is `testconf-events-client`, stage 8j, also `INFO`. It reads its own checkout of
`feat/events-client-conformance` rather than reusing `../conf-events`, so each suite grades the head
of its own upstream PR. It builds the Go driver into a scratch dir on every run (a bare `go build` in
the module would leave a binary for `git add -A` to find), and `EVENTS_CLIENT_DRIVER=/usr/bin/false`
swaps in a driver that cannot speak MCP. All four scenarios go red when you do, which is the quick
way to confirm the suite is grading the SDK at all. `make conf-events-setup` creates both checkouts,
the second as a worktree of the first, and `make exercise-events` runs both suites into one table
for mission #1508. Before those existed, the exercise took a hand-cloned fork, a second checkout, an
`npm ci`, a hand-built driver and a `node dist/index.js` loop, and a scratch checkout lost between
sessions meant redoing all of it.

**Its rows quote a design document, and the SEP came later.** The source is
`docs/design-sketch-proposal.md` on `main` of
`modelcontextprotocol/experimental-ext-triggers-events`, merged 2026-09-08. The SEP,
`modelcontextprotocol/modelcontextprotocol` PR 3415, arrived on 2026-10-05, after the suite was
built. Three consequences worth knowing before touching any of it:

- **The suite carried a placeholder number for a month.** SEP numbers are PR numbers upstream, and
  no events PR existed, so the yaml was `sep-9999`. Both traceability gates are numeric, the
  directory filter `/^sep-\d+\.yaml$/` and the check-id filter `/^sep-\d+-/`, and a non-matching
  filename is *silently dropped* from the manifest rather than rejected, so no honest name worked.
  It became `sep-3415` in #1502. The rename left 160 ids and the 135 / 122 / 13
  declared / tested / untested traceability counts unchanged.
- **Every row was re-quoted, because the SEP rewords the sketch.** Only 11 of 165 row texts appeared
  in the SEP verbatim, even where the rule was unchanged, so #1502 re-quoted all of them against the
  SEP pinned at `c47fd245`. Each `text` is an exact span of the SEP and each `url` the section it sits
  under, both checked by script against the pinned file, which is what made 166 rows reviewable at
  all: a quote that is a paraphrase fails the check instead of reading plausibly. One row went
  (`descriptor-description`, a rule the SEP never states), two came in (`refreshBefore` always
  present, the empty unsubscribe `Result`), and five graded rows now quote a rule the SEP states
  differently from the sketch; the yaml header lists them. Traceability after: 137 / 124 / 13.
  Re-pinned to `2ec39b9c` on 2026-10-20 for the `Mcp-Name` section (#1567). No quoted row changed,
  checked by the same script, so the move was URLs plus three new rows. Diff the SEP before
  re-extracting. Re-pinned to `b08e4f9d` on 2026-11-08 (#1664): two rows changed wording, one
  graded row and one excluded receiver row are new. The checking script was never committed.
  It is about 20 lines: each row's whitespace-normalised `text` must be a substring of the
  pinned file. Table rows fail that test by design, because they quote cells joined by a
  colon. So diff the failures between the old pin and the new one, rather than reading the
  raw count.
  Re-pinned to the ext-events Beta page at `537c03d0` on 2026-12-17 (#1735, #1736), after
  SEP-3415 went Final and ext-events#24 made that page normative. No events docs site exists, so
  the urls pin the GitHub blob, whose rendered headings carry the anchors. Rows quoting Appendix A
  link to the Final SEP at `bbc31f8d`. That run's script split table rows on unescaped pipes and
  joined the cells as `a b: c`, and set each url from the heading above the row's text, so every
  row located. Five rows changed wording, and the heartbeat and `Mcp-Param` rows came in.
- **`new-sep` does not apply cleanly.** It expects a PR in
  `modelcontextprotocol/modelcontextprotocol` touching `docs/specification/draft/*.mdx`, and
  `specPathToUrl` hard-requires that prefix, so `--spec-path` fails too. Scaffold with `--spec-url`.
- **Most rows quote no RFC 2119 keyword.** 85 of 131 come from schema tables and example payloads,
  which are normative but keyword-free, so "severity follows the keyword" is undefined for them. The
  rule used is in the yaml header: a field the document marks required, or a wire fact a client
  cannot work without, is `FAILURE`; anything from an example payload is `WARNING`. Pure `MAY` and
  `OPTIONAL` sentences get no row at all.

**The capability gate asks before it skips, and that is deliberate.** Every other extension scenario
treats an undeclared optional capability as a clean SKIP. Events does not: it probes `events/list`
first, and only a server that *both* declares nothing and implements nothing is skipped. A server
that answers `events/list` while declaring no `capabilities.events` has a surface no spec-following
client can reach, and a SKIP would report that as green. mcpkit is in exactly that state, so the
conventional design would have hidden the single most consequential finding. Same reasoning as
`declaredSkillsCapability` upstream, applied to an absent declaration rather than a malformed one.

**All five scenarios exist; `testconf-events` drives four.** That gap was invisible for three days:
the scenarios landed on the fork branch on 2026-09-20 and `conf-events.sh` kept a two-name list with
a comment saying push and webhook would "land later", so the target reported 12/12 and 29/29 while
covering 40% of the suite. Worth remembering as a shape, not just an incident: a suite you author and
a suite you run are two different things, and the same gap exists today for SEP-2640's five
client-side scenarios, which `testconf-skills` does not run either.

`events-webhook-delivery` was left out until #1457. Its rows need a callback the server under test
can reach, and the harness has to be that callback, because signatures, headers, retries and the
verification handshake are only observable from the endpoint the server POSTs to. The harness
listens on loopback, and a fixture with its SSRF guards on correctly refuses it, which is exactly
what the two SSRF rows grade. Lifting the guards wholesale for the run parks those rows red. A
self-signed https receiver doesn't help either, because `https://127.0.0.1` is still refused at
dial time.

The way in is ordering. The scenario subscribes with the guards on and grades the SSRF rows from
the refusal, then calls `events_conformance_allow_callback_origin` for its receiver's origin and
subscribes again. The control calls `WebhookRegistry.UnsafeAllowCallbackOrigins`, which lifts both
guards for that one origin and leaves every other callback refused. Measured 2026-09-24: 3/30 before
the control (27 untestable), 21/21 after, with 8 warnings. The warnings are rows needing a second
principal, a rotation mid-flight, or a gap or termination during the run.
`ssrf-validate-at-delivery-time` reports SKIPPED, since a delivery to a deliberately permitted
origin says nothing about revalidation.

**Until #1457, `--conformance-events` only enforced half the SSRF rule.** kitchen-sink set
`WithWebhookAllowPrivateNetworks(true)` in every mode, so under the conformance flag only the https
rule was live. `ssrf-reject-non-routable` still passed, because the suite grades it SUCCESS on any
refusal of its `http://127.0.0.1` receiver, and that refusal was the scheme check's. The fixture now
sets private networks only for the demo, and `TestConformanceEvents_RefusesNonRoutableHTTPSCallback`
pins it. The suite couldn't tell the two rules apart from one refusal either, so #1460 gave
`reject-non-routable` its own probe: an `https://127.0.0.1` callback aimed at a bare TCP listener
that records whether the server connected. The https scheme takes the scheme rule out of it, and
the listener separates a refusal from a dial that failed afterwards, which matters because a server
that skips the check and then fails verification answers `-32027`, and that reads as a refusal.
Turning private networks back on under `--conformance-events` now fails the row with exactly that
message.

**`error-resource-exhausted` needs a capped type named (#1461).** The push scenario used to grade
`-32025` only inside its concurrency probe, three streams on one type, which also has to keep all
three open for `stream-exempt-from-concurrency-cap`. On one type the two rows can't both pass, so
kitchen-sink, which caps `chat.message` and not the push target, reported it untestable.
`events_conformance_quota` answers `{"name":"chat.message","max":2}`, read back from the `Quota`,
and the scenario opens streams on that type until it's refused.

**The webhook envelope rows need per-subscription controls (#1463).** `envelope-gap` and
`envelope-terminated` reported untestable, and the push scenario's answer (`yield_gap`,
`terminate`) doesn't carry over. `YieldGap` and `YieldTerminated` fan out to push streams only, so
a webhook subscriber never hears of either; the registry's `PostGap` and `PostTerminated` are the
webhook path, per subscription, and nothing in kitchen-sink called them. Terminating by type was
out too, since no webhook type here is disposable. `events_conformance_webhook_gap` and
`events_conformance_webhook_terminate` take the subscription id and signal only the harness's own
subscription. The gap is refused while the source is still empty.

#1466 closed the asymmetry in the library: `YieldGap` now posts a gap carrying `Latest()` to every
webhook subscriber of the type, `YieldTerminated` ends them with a `terminated` envelope, and
`PostGap` sends nothing for an empty cursor, where it used to send a gap with no cursor. The
controls stay, since they signal one subscription where the yields signal the whole type.

**`truncated-false-when-no-replay` is graded on push too (#1468).** Only poll graded it, against a
target that replays, so it read SKIPPED while push streams on `presence.changed` got
`active{cursor: null, truncated: true}` on every gap. The push scenario now finds a type whose
stream confirms with `cursor: null`, asks for a gap through `yield_gap` (which accepts
`presence.changed` for this), and checks no `truncated: true` follows. The library fix skips the
fresh `active` whenever there is no cursor to put in it, the same rule webhook's `PostGap` applies.

**Building it found six divergences in mcpkit**, which was the point. #1379 closed the
`nextPollSeconds` rename, #1381 added `list_changed` and termination, and #1416 closes the rest.
With that branch applied both scenarios report **events-discovery 12/12 and events-poll 29/29, zero
failures**; it is open at the time of writing. The
discovery denominator moved from 11 to 12 because a check that could not previously run now does.

What #1416 settled, since the issue left two of them open as questions:

- **The meta-source keeps the same contract as everyone else.** #1380 scoped `events.topology` out
  as entangled with G34, but enforcing `delivery` on the poll path made that impossible to defer: a
  source advertising `delivery: null` stops answering polls the moment the gate lands. Exempting the
  library's own descriptor from the contract it enforces on authors' descriptors was the worse
  option, so topology now carries a delivery array and an `inputSchema`.
- **`delivery` is enforced, and an undeclared array is derived rather than defaulted.** 68 of the
  121 `EventDef` literals in the package's tests leave it unset, so strict enforcement would have
  broken them wholesale, and defaulting to all three modes would have claimed push for sources that
  cannot stream. `normalizeDelivery` keeps an author's own list untouched and otherwise derives from
  what the source can actually serve.

**Three things it found that the issue did not know about.** `events/list` ranged a map, so its
order flapped (now constraint C10). No kitchen-sink source declared an `inputSchema` at all, so
argument validation had never been graded. And `sep-3415-poll-invalid-arguments` reports
*untestable* rather than failing when the selected event type declares no typed property, which
looks like a defect in the report and is a fixture gap.

**The capability location was an open WG question and is now answered, the useful way.** The document
put it top-level under `capabilities.events`; metronome, the sketch author's own server, put it under
the SEP-2133 `extensions` map. mcpkit followed the document, the suite graded it there, and the
disagreement went to the author on 2026-09-22 rather than being smoothed over. He confirmed the
extensions map and opened upstream PR 7 to correct the sketch; #1421 moved mcpkit and the rows
together. PR 7 then closed unmerged on 2026-09-28, and SEP-3415's Capability Negotiation section
carries the rule instead, so `main` of the sketch repository still says top-level. He also fixed metronome's `-32603`-instead-of-`-32602` on `inputSchema` violations the same
day, which this suite had reported against him.

Two implementations and a suite, and the suite found a defect in each plus one in the document. That
is the case for running a suite against something you did not write, and it only worked because the
rows were not softened to make both sides pass.

**The capability rows agree with the SEP and not with the sketch's `main`.** They quoted PR 7's head,
which never merged, until #1502 re-quoted them from SEP-3415's Capability Negotiation. The citation
changed and the verdicts did not.

**Two capability rows are declared and not yet emitted** by any scenario: the client declaration
and `listChanged` gating the notification. Both moved in the SEP, the declaration to per-request
`_meta` and the notification to `subscriptions/listen`, so a scenario for either needs the
2026-07-28 wire (#1505). They report untested, which is the manifest working. The empty-settings
and `-32601` fallback rows that used to sit beside them are emitted now.

**Thirteen divergences, and the shape of what the suite catches.** Six closed by #1379/#1381/#1416,
five by #1432/#1433/#1434, endpoint verification by #1444, and one a fixture question. Current:
discovery 12/12, poll 29/29, push 18/18, webhook 25/26, the last red row being untestable rather
than a defect. The TTL durability rows came in with #1443 through a restart control that rebuilds
kitchen-sink's server over the same subscription store.

Two are worth remembering beyond their fix:

- **Mutual consistency is not correctness.** Webhook signatures keyed the HMAC on the literal
  `whsec_` string where the spec says the decoded bytes. Signer, both verifiers, the Go and Python
  clients and the whole-enchilada receiver all made the same substitution, so every round-trip test
  passed and every other implementation rejected our deliveries. The fix's test computes the
  expected value from the specification text rather than from our own signer, which is the only
  shape that could have caught it. The whole-enchilada receiver was a near-miss on top: it *did*
  decode, but only standard base64 while `GenerateSecret` emits raw-URL, so its decode failed
  silently and it matched the buggy server by accident.
- **A derived value is only as good as its derivation.** `deriveDelivery` nested webhook inside the
  streamability branch, so sources without a `Subscribe` channel derived poll-only. Webhook goes out
  through the registry, not the source. Wrong from the day it was written in #1416 and invisible
  until `events/subscribe` started enforcing the array.

**Endpoint verification changed what every subscribe-driven row needs (#1444 onwards).** Four
things, each of which cost a round-trip:

- **The wired `events-webhook` scenario subscribes to `https://conformance.invalid/mcp-events/…`**,
  a placeholder that never resolves, because it grades subscribe semantics rather than delivery.
  With verification on by default every subscribe failed and the scenario fell from 22/23 to 1, for
  a day, with CI green because the suite is `INFO` (#1446). kitchen-sink now allowlists that origin
  under `--conformance-events`. Run `make testconf-events` after touching anything on the subscribe
  path.
- **`events-webhook-delivery` runs under `--conformance-events` again** (#1457). From #1434 until
  then, that mode enforced https and refused the harness's `http://127.0.0.1` receiver, so the
  scenario graded nothing and could only be run by hand against plain `--serve`. The receiver now
  gets in through `events_conformance_allow_callback_origin` after the SSRF rows are graded.
- **`testconf-events` serves the receiver over https.** `conf-events.sh` makes a CA with openssl,
  exports `EVENTS_RECEIVER_CA_DIR` for the suite and passes `--conformance-ca` to kitchen-sink, so
  `verification-required-before-delivery` grades the well-known document path. If the delivery
  rows go untestable with a TLS error, check that both sides got the same CA.
- **Probe callbacks answer the challenge before misbehaving** (suite `80d6528`, #1439). A 410 probe
  that also refused the challenge was never subscribed by a server that verifies synchronously.
  The same change made `verification-failure-error` gradeable, and fixed
  `retry-regenerates-signature`, which flapped against mcpkit's 500 ms first retry because
  `webhook-timestamp` is whole seconds.
- **The TTL durability rows need three fixture controls** (#1443, suite `77c10e0`): a restart that
  rebuilds the server over the same store, a generation counter, and a subscription-state lookup
  that sees suspended subscriptions. The generation pair is what makes a restart detectable against
  both a stateful server (the session dies) and a stateless one (the same connection starts reaching
  the new build); waiting for the session to die only works on the first. Wiring the GC row turned
  up a library bug: suspended no-expiry subscriptions were never garbage-collected.

**Upstream requires 41 fixture tools and declares none of them machine-readably.** `slow_compute`,
`test_error_handling`, `test_reconnection`, the whole `test_input_required_result_*` family. The
only documentation is prose in `examples/servers/typescript/README.md`; there is no `requiredTools`
in `types.ts` and no manifest. So an SDK author implementing conformance reads someone else's
reference server, reverse-engineers each tool's behaviour from scenario source, then discovers by
running which checks went untestable.

Events was the only scenario set requiring none, which is why so many of its rows were
unmeasurable. It now has five controls and is the worked example for the convention in
`examples/CONVENTIONS.md` § Conformance fixtures. The idea worth proposing upstream, with that as
evidence: scenarios declare their fixture prerequisites the way they declare check ids, which
collates into a manifest and supports a `fixture-check --url` command telling an implementer which
tools they are missing and which checks each would unblock.

Flip to a gate once the spec text stabilises. The numbers no longer block it.

**Grading someone else's server: `make conf-events-remote`** (#1535). The mission needs the suites
green against a second implementation, and the one to hand, `metronome-mcp.fly.dev`, sits behind
OAuth while the runner has no way to send a token. The target builds `ext/auth/cmd/mcp-auth-proxy`
into a scratch dir, which logs in (DCR, PKCE, and a headless click through metronome's demo consent
page) and forwards loopback requests with the token added. `EVENTS_REMOTE_URL` points it elsewhere.
It runs four scenarios: `events-webhook-delivery` needs the server to reach the harness's loopback
receiver, which a remote server cannot. Rows that need the `events_conformance_*` controls report
untestable against anything but kitchen-sink; that is the fixture-prerequisite gap above, seen from
the other side. Two things metronome taught that the proxy now absorbs: it matches redirect URIs
exactly (fixed in `OAuthTokenSource`, `ext/auth/NOTES.md`), and a crash restarts it with every
client and token forgotten, so the proxy logs in from scratch on any 401 and the script reports
how many times it had to.

**metronome, 2026-10-15** (#1535). It crashes on `events/poll`, `events/stream` and
`events/subscribe` for `metronome.tick` when `arguments` omits `periodSeconds`, which its schema
does not require, and that crash is the restart the re-logins were absorbing. Grade it in two
passes: the default run reports the crash as red rows, then
`EVENTS_ARGUMENTS='{"metronome.tick":{"periodSeconds":1}}' make conf-events-remote` grades the rest
(discovery 10/13, poll 29/31, push 12/19, webhook 22/25). Two more divergences account for every
other violated row: the sketch's `-32011` where SEP-3415 says `-32023`, and no `eventsListChanged`
on `subscriptions/listen`. The per-row causes are in the fork yaml's header. Before the fork's
`guardScenario`, a crash mid-scenario printed "runner exited 1" and nothing else.

**metronome, 2026-10-16.** All three findings above are fixed upstream: `periodSeconds` now
declares `"default": 60` and an empty or absent `arguments` polls cleanly, `-32023` is answered,
and `eventsListChanged` is honoured. With `periodSeconds: 1` it scores discovery 12/13, poll 30/31,
push 13/20, webhook 23/26, and every non-pass row is untestable from outside (no type lacking a
mode, one principal, no anonymous probe, no diagnostic controls) rather than a violation. A default
run still shows poll 23/31, because 60s ticks never land inside the window and the occurrence rows
go untestable. That is the suite's timing, not a server defect. metronome only answers `events/*`
on the 2026-07-28 wire: over 2025-11-25 it declares no events extension and `events/poll` gets `-32601`.

**The client suite against a client nobody here wrote, 2026-10-16.** mcporter has no Events code,
the TypeScript SDK's support is only a proposal (typescript-sdk 2945), and the fork's
`examples/clients/typescript/events-client.ts` is the suite's own example. evdock
(loveaihq/evdock @ `213d08b`, sketch issue 10) is hand-written against SEP-3415 and webhook-only.
Driven by a small adapter (`server add` the harness URL, `serve` on a free port, `subscribe` each
`conformance.*` type with `--callback-base`) it scores events-client-webhook 2/2 and
events-client-no-extension 1/1 on 2026-07-28; poll, push and 2025-11-25 do not apply. Without
`serve` both webhook rows go red, so the rows do grade it. The adapter was not committed. Results on
#1535.

---

## Agent discovery suite

`testconf-agents`, stage 8k, `INFO`. Drives `examples/agents/discovery --conformance-agents` against
`feat/agents-conformance-suite` on the fork, checked out at `../conf-agents` (`make
conf-agents-setup`). The scenarios are `sep-9998-agents-discovery` and
`sep-9998-agents-list-changed`. Take the counts from the suite's note in `local-suites.yaml`.

**The number is a placeholder, and on purpose.** agents-wg#22 is a proposal in the Agents WG
repository, so it has no PR in `modelcontextprotocol/modelcontextprotocol` and therefore no SEP
number. The traceability gates only accept numeric ids, as the MCP Events suite found out with its
`sep-9999` placeholder, so this suite uses `sep-9998` (9999 is taken by that history). Rename by
script when the proposal gets a spec PR, the way #1502 renamed the events ids.

**It runs with `--force`.** The runner picks scenarios by spec version, and an extension that isn't
on the spec timeline is selected for none of them, so without `--force` the runner quietly runs
nothing.

**One run per credential limits what it can grade.** The harness holds a single identity, so the
rules that compare two authorization contexts (the per-caller intersection, "membership grants no
extra permission", `cacheScope: private` unless safe for everyone) and step-up are declared and
excluded rather than graded. The hidden-agent rows still work with one caller, because the fixture
reports which agent is hidden from an anonymous one (`billing-agent`, already gated on
`billing:read`), so nothing is added just for the suite.

**It treats `ttlMs` as required**, because both results are `CacheableResult` and the draft schema
makes `ttlMs` a required number. The fixture sets `TTLMs`, so it passes. An mcpkit server that leaves
`Config.TTLMs` nil omits the field and fails those two rows, and so do the core list methods by
default. That is tracked separately rather than worked around here.

---

## `traceability.json` is generated against the reference SDK, not against us

`src/seps/traceability.json` upstream maps, per SEP, which declared check IDs are emitted when the
suite runs **against the TypeScript reference SDK**. It feeds plan.modelcontextprotocol.io, and
`AGENTS.md` says the traceability workflow refreshes it by PR.

Running `tsx src/index.ts traceability --results <dir>` locally rewrites that file from whatever
results directory you point at. Point it at one suite's output, which is the only kind we produce,
and every other SEP in the file flips to `untested` and `source` becomes `null`. During the SEP-2640
refresh this produced a 1281-line diff that looked like a legitimate regeneration and would have
been a destructive change to someone else's data.

Run it to read the numbers, then `git checkout -- src/seps/traceability.json` before committing.
The local run is still the right way to confirm a yaml edit parses and that the untested count
matches what a header claims.

## Two things about `check-conformance-stale` that cost runs

**It compares the working tree to HEAD**, which its own target comment says and which reads
backwards the first time you hit it. Regenerate `CONFORMANCE.md` and the gate goes *red*, because
the file now differs from the committed one. The flow is `make refresh-conformance`, commit, then
the gate agrees. Two confused runs before reading the target.

**Its verdict depends on sibling worktrees it does not control.** It rebuilds `dist/` in whatever
`../conf-upstream-main` currently has checked out and renders from that. A worktree parked on a
feature branch silently answers a different question: an unmerged SEP-2640 branch there reported
sep-2243 drift that did not exist. `make -C conformance sync-conformance` exists to catch exactly
this (dirty trees, behind-origin branches) and needs `uv`, which is why nobody had run it.

## Generated artifacts

`CONFORMANCE.md` is regenerated by `make refresh-conformance` (driver
`scripts/refresh-conformance.sh`, renderer `tools/conformance-report`) and gated on every PR by
`make check-conformance-stale`.

**Badges are generated, not hand-edited.** `refresh-conformance` emits
`docs/site/static/conformance/badge.json`, covered by the staleness gate. The pages build computes
the coverage badge into the site output, and the OpenSSF Scorecard workflow feeds its own badge via
`publish_results`.

Also note `scripts/check-local-suites` drift case D (#584): a YAML status can diverge from the
actual testall run result without warning.

**A red suite leaves a *stale* report, not a red one.** `make -C conformance test` ends with
`testconf-upstream-audit` then `refresh-conformance`, but make aborts on the first failing suite and
those two targets run last — so the committed reports keep describing the previous green run. Both
report targets are self-contained (they build and spawn their own testserver/testclient), so
regenerate them directly rather than re-running the umbrella:

```bash
make refresh-conformance                      # CONFORMANCE.md + badge.json
make -C conformance testconf-upstream-audit   # UPSTREAM_AUDIT.md
```

**`refresh-conformance` reads whatever `../conf-upstream-main` has checked out.** Another session
may have it on a branch, and then every upstream link in `CONFORMANCE.md` moves to that commit. The
header comment names the commit the committed file came from. Point `MCPCONFORMANCE_BASE_PATH` at a
detached worktree of that commit (with `npm ci` in it), and the diff covers only your own rows.

`check-conformance-stale` compares the **working tree to HEAD**, so it stays red until the
regenerated files are committed. Expected, not a failure.

**Two inputs are regenerated by none of that.** `known-gaps.yaml` is hand-maintained and supplies
`UPSTREAM_AUDIT.md`'s tracking notes: when upstream fixes an issue the verdicts flip to `pass` on
their own, but the notes stay until the entries are deleted. Eight rows carried a "tracked:
conformance issue 424" note against green scenarios that way. `client-check-counts.json` needs
`CONF_CLIENT_UPDATE_COUNTS=1 make testconf-client` (see § The thin-shadow failure class); a bare run
only warns that coverage grew.

---

## Upstream watch

- **SEP-2243 param-presence checks**: upstream PR 325 activates the two currently-pending server
  checks. Prep is #1111, where `cmd/testserver` needs an x-mcp-header-annotated tool. Note the *server*
  has no custom param-header validation at all today, only Mcp-Method / Mcp-Name routing headers;
  the machinery is client-side only.
- **Fail-closed on missing Mcp-Method** was disputed in upstream issue 323 (still open, quiet
  since 2026-05-31), because the TypeScript SDK client did not send the header, so a strict server
  failed every SDK-backed scenario. Both official SDK clients send `Mcp-Method` and `Mcp-Name` now
  (TS `streamableHttp.ts`, Python `mcp/shared/message.py`), and the thread's maintainer view was that
  a missing MUST header is a FAILURE. mcpkit is fail-closed on both wires on 2026-07-28 since #1570;
  `testconf-stateless` stayed 30/0. A client that still omits the headers is the thing to fix.
  Disputed tests are still excluded from tier scoring.
- **DPoP** (SEP-1932, still draft): the client leg passes (`auth/dpop`, `auth/dpop-nonce`), since
  `cmd/testclient` gives those two scenarios an `OAuthTokenSource.DPoPKey`. The server leg, upstream
  PR 395 with 527 to 529 stacked on it, is not merged and not wired yet. `JWTValidator` has the
  validation it grades (`JWTConfig.DPoP`), so wire it as an `INFO` suite against `cmd/testserver`
  once it lands. The AS leg (merged PR 396) grades authorization servers, which is oneauth's
  surface, not mcpkit's (#803).
- **SEP-2350 server scope-challenge** (upstream PR 481) was `CONFLICTING` as of 2026-09-07, waiting
  on its author. `testconf-scope-challenge` tracks its head `992406b` and is green at 17/17. Flip
  the target from INFO to gating once it lands on upstream `main`.
- **go-sdk#1248** proposes upstreaming request-time scope challenges to the official Go SDK, so
  mcpkit is not the only Go implementation that can pass 481. Filed 2026-09-07. go-sdk requires a
  `proposal` issue carrying a maintainer's `proposal-accepted` label and open at least a week, so
  **do not send the PR before 2026-09-14**. Two questions are open in it: `auth.RequireBearerToken`
  is generic `net/http` middleware running before JSON-RPC dispatch, so a per-request scope callback
  cannot see the tool name unless the caller parses the body, and the maintainers may prefer to
  track `typescript-sdk` PR 1624's API shape rather than diverge from it.

## The elicitation suite needs a streamable test server

`make testconf-elicitation` starts no fixture. It grades whatever answers at `SERVER_URL`, which
defaults to `:8080`. Point it at `cmd/testserver` started with `STREAMABLE=1`. Without that variable
the test server serves SSE, and the TS client fails with `missing sessionId` before any scenario
runs:

    STREAMABLE=1 PORT=18096 go run ./cmd/testserver &
    SERVER_URL=http://localhost:18096/mcp make testconf-elicitation

## npm conformance pin

`scripts/ci.sh`, `scripts/conformance-test.sh` and `scripts/conformance-auth-test.sh` run
`npx -y $CONF_PKG`. `MCP_CONFORMANCE_VERSION` overrides the version. Unpinned, a release published
mid-afternoon broke every CI run that evening (0.2.0, #1797).

To bump it, run the new version against `cmd/testserver` with `--expected-failures
conformance/baseline.yml` before changing the default. Two things 0.2.0 brought:

- A SHOULD that warns now counts as an unexpected failure. The summary line still says the
  scenario passed, so read the "Unexpected failures" list, not the ✓ marks.
- Some checks call diagnostic tools by name. A missing tool grades "not testable", and that
  counts as a failure. `cmd/testserver/conformance_stateless.go` holds the SEP-2575 ones.

## Groups client scenarios

`testconf-groups` also runs two client scenarios from the fork against `cmd/testclient` (#1726).
`groups-client-unadvertised` fails on any `groups/*` sent to a server without the extension.
`groups-client-cycle` serves alpha, beta, alpha and a self-loop, and fails past 5 fetches of one
group. The driver checks nothing itself. `groups.Client` refuses to send to an unadvertised
server, and `Walk` stops at a group it already fetched, so the suite grades the library.

`conf-groups.sh` holds each scenario's expected check count. They stay out of
`client-check-counts.json`, because `conf-client.sh --update` rewrites that file from the upstream
run alone and would drop them.

The client scenarios register as extension scenarios, so the runner skips them on
`--spec-version draft` unless `--force` is passed.

Upstream PR 638 proposes all three groups scenarios from the fork branch `feat/groups-extension`,
cut from upstream main. It stays a draft until the SEP has a number, and then the IDs get renamed.
`feat/groups-conformance` keeps the fork-era helper names, and mcpkit's suite still reads it.
