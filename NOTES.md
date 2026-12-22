# NOTES — repo-wide lore

Internal, never published. The rules in `CLAUDE.md` point here for their history. Package lore
lives in each package's `NOTES.md`; conformance lore in `conformance/NOTES.md`; releases in
`RELEASING.md`.

## GitHub token scopes

**Creating a branch that carries workflow files needs `workflow` scope**, even when no commit on it
touches `.github/`. Creating a ref counts every workflow on that ref as "created". Without the scope
the push is rejected with "refusing to allow a Personal Access Token to create or update workflow
… without `workflow` scope". Pushing to an existing branch works without it, and so does pushing
tags. A release push therefore succeeds, and the *first* push of a new branch fails (#1405).

A fine-grained token can only reach repos in its owner's account. It gets 403 on
`modelcontextprotocol/*` writes, even on a PR you authored. `RELEASING.md` lists the permissions
release work needs.

Pushing to a URL leaves no remote-tracking ref, so a bare `--force-with-lease` after a rebase is
refused. Name the sha you expect: `--force-with-lease=<branch>:<old-sha>`.

## Stacked PRs

A PR whose base is not `main` gets no CI. Verify locally. Then retarget to main after the base
merges, or push an empty commit to fire checks. GitHub's `Closes #N` only fires on a merge to the
**default** branch, so carry it on the PR that reaches main.

Two branches that both append tests to the end of one file re-conflict at every cross merge. Land
the shared base before branching the second consumer.

**Upstream, a fork PR cannot stack on another fork PR.** The base must be a branch in the upstream
repo, and we have no push there. So conformance PR 541 bases on `main`, carries all of PR 521's
commits, and says "review #521 first" with a compare link in its body.

## A commit message can close an issue across a line break

A title ending in "closed" and a body starting with "#1683" read to GitHub as "closed #1683".
Merging the PR closed the mission. Keep a closing word (close, fix, resolve and their forms) away
from the end of a line when the next line starts with an issue number. Check the mission is still
open after a merge.

## Compiled binaries

A bare `go build` in a module directory drops an executable named after the directory, with no
extension. `git add -A` then sweeps it into an unrelated commit. Nine accumulated this way. A
`git filter-repo` purge took `.git` from 466 MB to 23 MB. Two layers now gate it, and both detect by
**magic bytes, not filename**:

- local-ci's pre-commit and pre-push hooks, installed by `make hooks`
- `scripts/local-ci check-binaries`, whole-tree, in `scripts/ci.sh`. This one is the actual gate.

`HANDOFF.md` and `HANDOFF_*.md` are gitignored for the same `git add -A` reason.

## Makefiles and justfiles dispatch

Constraint C8 has the rule. Nearly every directory carries both a `Makefile` and a `justfile`. In
`examples/` they must stay name-and-behavior identical (`examples/CONVENTIONS.md` §6). Inline logic
therefore gets written twice, in two escaping dialects, and maintained in neither. `just
clean-backends` became a byte-identical copy of `just clean`: it wiped the events volumes while
promising to wipe `docker/backends` (#1396).

The root justfile is partial. 72 Makefile targets had no twin as of 2026-10-22, and nothing gates
its parity. Keep the Makefile complete. Bringing the justfile up to it is open to whoever wants it.

The sweep is done, and `scripts/recipe-complexity-allowed.txt` is empty. Any entry that appears
there is a new decision. The gate tests its own precision: `$(if ...)` in a Makefile is a function,
not a script.

## `SUB_MODS_TO_TAG` is parsed, not just expanded

`scripts/check_dep_consistency.py` reads the list out of the `Makefile` with a regex. The parser
expects the backslash-continued form, so the list's *shape* matters. The justfile used to carry a
second copy that no recipe referenced. Deleting it as dead broke that gate with
`SUB_MODS_TO_TAG not found in justfile`. Before removing a variable from a build file, grep the
whole tree, not only the recipes. A Python script reading a Makefile does not look like a reference.

`scripts/verify-submodule-deps.sh` enforces two policies, protocol and non-library. The agent policy
left with the agent SDK, which now lives in [chakra](https://github.com/panyam/chakra).

## `gofmt -w` on a glob

The tree is not gofmt-clean. `gofmt -w pkg/*.go` rewrites pre-existing drift alongside your file,
and `git add -A` sweeps it into the commit. It happened twice in one session, 36 files then 9. Both
were caught only by reading `git status` before pushing. Format the files you edited, by name.

## `-race` in CI

CI runs `-race` only in the rooms jobs. `test-rooms-massrelay.sh` runs that module fully under
`-race` since servicekit v0.1.10 fixed its `OnClose` race. roomsevents runs under it too. A client
race in `Close` (#1614) first showed there; the root `test` job never runs `-race`. The other
experimental scripts don't either. The events bridge shipped a test-helper race that failed 5 runs
in 6 under `-race` and never showed in CI. After touching anything concurrent, run `go test -race`
on the package a few times by hand.

## Experimental modules report `[setup failed]` from the root

`go test ./experimental/ext/rooms/` from the repo root reports `[setup failed]`, which reads like a
flaky failure. The experimental modules are separate modules. Run `go test` inside the module
directory, or through its `make test-experimental-*` target.

## A mutation that breaks the build reads as a pass

A red-before-green runner that greps for `--- FAIL` reports a broken build as "no test went red".
Check for `build failed` too. It hid two mutations in #1613 until a direct run showed the build
error.

## `check-dep-consistency` wants `--prune-baseline`

The CI error text suggests `--update-baseline`. That flag also accepts any *new* divergence
silently, which defeats the baseline. `--prune-baseline` only drops entries that stopped diverging.
A cross-module `go mod tidy` sweep converges pins as a side effect, so this gate fires on dependency
bumps that look unrelated to it.

## CodeQL and allocation sizes

CodeQL rejects `make(T, len(a)+len(b))` as an allocation size that may overflow. Capacity is a hint,
and the map or slice grows anyway. Size from one operand.

## Grading chakra's host exercise against your tree

Mission #1580's exercise is chakra's `make host-exercise`. chakra's `go.mod` files `replace` mcpkit
with a sibling checkout, and that checkout may not be the tree you changed. To grade your own tree,
clone chakra somewhere temporary and point every mcpkit `replace` in its `go.mod` files at your
checkout.

## The wire exercise outlived its mission

#1552 (`mission_wire_2026_07_28`) closed 2026-11-09. `make exercise-wire` still guards the wire. It
runs the session-vs-stateless parity rows (`TestWireParity` in `server/` and
`experimental/ext/agents`), then `testconf testconf-stateless testconf-agents`. Those rows are the
only cross-wire check anywhere. Each upstream suite grades one wire on its own fixture: `testconf` on
`cmd/testserver` sessions, `testconf-stateless` on the cart example. #1352, #1355 and the #1637 gaps
all shipped with every suite green.

## pnpm release age and Dependabot

pnpm 12 refuses any package version under a day old (`minimumReleaseAge`), and the lockfile check
fails `pnpm install`. Dependabot PRs get no CI here, because local-ci runs only from the pre-push
hook. So #1782 merged a vite bump 16 hours after rolldown 1.5.1 came out, and every JS step on
`main` and every PR failed until the version aged in. `dependabot.yml` now waits 2 days
(`cooldown`) before it proposes an npm version. Run `make ci` on a Dependabot branch before merging
it anyway. Don't add a third-party package to `minimumReleaseAgeExclude`; only our own packages are
there.

## Local govulncheck

`govulncheck` grades the standard library of the Go that runs it. CI's setup-go reads the root
`go.mod` `toolchain` line, and a local run uses the installed Go. Run it as
`GOTOOLCHAIN=<toolchain from go.mod> make vulncheck` to see what CI sees (#1758).

## A pre-push that runs `make ci` inline

The pre-push hook queues a run on `local-ci-serve` and gives the enqueue call 5 seconds. When the
server is busy, the call times out and the hook runs all of `make ci` inside `git push`, about 20
minutes. The server may still queue the run, so the SHA runs twice. If a push hangs on
`local-ci.sh --sha`, stop the push and push again once `devci status` answers quickly.
