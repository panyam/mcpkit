#!/usr/bin/env python3
"""Did the tag-triggered workflows actually run for this release?

A release that triggers no workflows looks exactly like a release whose
workflows all passed: green repo, published tag, nothing red anywhere. That is
how v0.4.0 through v0.6.0 shipped with `publish-images.yml` never having run
once and `vulncheck.yml` only ever firing on its weekly schedule. `make
tag-push` sent 20 refs in a single `git push`, and GitHub raises no push event
for a tag push that large, so both `tags: ['v*']` triggers were inert (#1412).

#1411 split the push, so the mechanism works now. This is the detector for the
next time it stops working, in whatever new way.

The workflow list is derived from the tree rather than hardcoded: any workflow
whose `on.push.tags` filter matches the version being checked is in scope, so a
third tag-triggered workflow is covered the day it is added.

A second mode, --check-restore, needs no network. A tag points at a tree with
the in-repo `replace` lines stripped (#1488), so a tag-triggered workflow that
builds Go from that checkout fetches siblings at a version the proxy may not
serve yet, with no go.sum entries for them. Every such workflow (one that runs
actions/setup-go) has to call `scripts/release-replaces.sh restore` first.
publish-npm-rooms.yml didn't, and v0.8.8's npm publish failed on it.

--wait SECONDS keeps polling while any workflow is pending or has not shown
up yet, so the release path can run it straight after the push and block until
there is an answer (#1414). A failed workflow ends the wait at once.
`scripts/release-publish.sh` runs it before it creates the GitHub Release.

Usage:
    scripts/check_release_workflows.py v0.6.0          # check a released tag
    scripts/check_release_workflows.py --wait 1200 v0.6.0  # poll until every verdict is final
    scripts/check_release_workflows.py --check-restore # CI: tag workflows restore replaces
    scripts/check_release_workflows.py --selftest      # gate the checker itself
"""
from __future__ import annotations

import fnmatch
import json
import os
import subprocess
import sys
import time

import yaml

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
WORKFLOW_DIR = os.path.join(ROOT, ".github", "workflows")
REPO = "panyam/mcpkit"

OK, FAILED, PENDING, MISSING = "ok", "failed", "pending", "missing"


def tag_triggered_workflows(sources: dict[str, str], tag: str) -> list[str]:
    """Which of these workflows claim to fire on `tag`.

    `sources` maps a workflow filename to its YAML text. A workflow qualifies
    when the `on.push.tags` filter matches the tag and no pattern under
    `on.push.tags-ignore` does. A `!` pattern in `tags` excludes the tags it
    matches, as on GitHub.
    """
    matched = []
    for name, text in sources.items():
        doc = yaml.safe_load(text) or {}
        # `on` unquoted is the YAML 1.1 boolean True, so both spellings appear
        # in the wild and the same file can switch between them on a reformat.
        triggers = doc.get("on", doc.get(True)) or {}
        push = triggers.get("push") if isinstance(triggers, dict) else None
        if not isinstance(push, dict):
            continue
        if any(fnmatch.fnmatch(tag, p) for p in as_patterns(push.get("tags-ignore"))):
            continue
        hit = False
        for p in as_patterns(push.get("tags")):
            if p.startswith("!"):
                hit = hit and not fnmatch.fnmatch(tag, p[1:])
            elif fnmatch.fnmatch(tag, p):
                hit = True
        if hit:
            matched.append(name)
    return sorted(matched)


RESTORE_CALL = "scripts/release-replaces.sh restore"


def missing_restore(sources: dict[str, str]) -> list[str]:
    """Tag-triggered workflows that set up Go without restoring the replaces.

    Any version tag stands in for the release; the question is only whether
    the workflow fires on one.
    """
    return [
        name
        for name in tag_triggered_workflows(sources, "v0.0.0")
        if "actions/setup-go" in sources[name] and RESTORE_CALL not in sources[name]
    ]


def as_patterns(value) -> list[str]:
    """A `tags:` filter is a list, but a single pattern may be written bare."""
    if value is None:
        return []
    return [value] if isinstance(value, str) else list(value)


def assess_runs(runs: list[dict], tag: str) -> tuple[str, str]:
    """Reduce a workflow's run list to a verdict about `tag`.

    Returns one of OK / FAILED / PENDING / MISSING plus a line of detail. A run
    counts as being about the tag when its `head_branch` is the tag name, which
    is what GitHub reports for a tag push and for a dispatch against a tag ref.
    """
    mine = [r for r in runs if r.get("head_branch") == tag]
    if not mine:
        return MISSING, f"no run against {tag} among the last {len(runs)}"

    # A dispatch counts. It is a legitimate way to cover a release, and it is
    # how #1391 was closed, so refusing it would report a covered release as a
    # gap. The event is printed so a human can see it took a hand to get there.
    events = ",".join(sorted({r.get("event", "?") for r in mine}))
    if any(r.get("conclusion") == "success" for r in mine):
        return OK, f"{len(mine)} run(s) via {events}"
    if any(r.get("status") != "completed" for r in mine):
        return PENDING, f"still running via {events}"
    worst = ",".join(sorted({str(r.get("conclusion")) for r in mine}))
    return FAILED, f"{len(mine)} run(s) via {events}, concluded {worst}"


POLL_SECONDS = 30


def wait_for_verdicts(workflows, tag, fetch, timeout, sleep=time.sleep, now=time.monotonic, log=print):
    """Assess every workflow, re-polling while any is PENDING or MISSING.

    A run can take a minute to appear after the push and several more to
    finish, so straight after a release both are expected and neither is an
    answer yet. FAILED is final and ends the wait. Returns {workflow: (status,
    detail)} as of the last poll.
    """
    deadline = now() + timeout
    while True:
        verdicts = {w: assess_runs(fetch(w), tag) for w in workflows}
        statuses = {v[0] for v in verdicts.values()}
        if FAILED in statuses or statuses <= {OK} or now() >= deadline:
            return verdicts
        waiting = sorted(w for w, v in verdicts.items() if v[0] in (PENDING, MISSING))
        log(f"  waiting on {', '.join(waiting)}")
        sleep(min(POLL_SECONDS, max(0.0, deadline - now())))


def run(status, conclusion=None, tag="v1.0.0"):
    return {"event": "push", "head_branch": tag, "status": status, "conclusion": conclusion}


# Each case is (label, per-poll run lists per workflow, timeout, expected
# statuses, expected poll count). Time moves only when the fake sleep runs.
SELFTEST_WAIT = [
    (
        "pending then green: waits, then reports ok",
        {"a.yml": [[run("in_progress")], [run("completed", "success")]]},
        600, {"a.yml": OK}, 2,
    ),
    (
        "not registered yet, then green: missing is not final while waiting",
        {"a.yml": [[], [], [run("completed", "success")]]},
        600, {"a.yml": OK}, 3,
    ),
    (
        "a failure ends the wait though another is still pending",
        {"a.yml": [[run("completed", "failure")]], "b.yml": [[run("in_progress")]]},
        600, {"a.yml": FAILED, "b.yml": PENDING}, 1,
    ),
    (
        "never fires: missing once the timeout passes",
        {"a.yml": [[]]},
        60, {"a.yml": MISSING}, 3,
    ),
]


def selftest_wait() -> int:
    failures = 0
    for label, polls, timeout, expected, expected_polls in SELFTEST_WAIT:
        clock = [0.0]
        count = {w: 0 for w in polls}

        def fetch(w):
            seq = polls[w]
            out = seq[min(count[w], len(seq) - 1)]
            count[w] += 1
            return out

        def sleep(d):
            clock[0] += d

        got = wait_for_verdicts(
            sorted(polls), "v1.0.0", fetch, timeout, sleep, lambda: clock[0], log=lambda _: None
        )
        statuses = {w: v[0] for w, v in got.items()}
        n = max(count.values())
        if statuses != expected or n != expected_polls:
            failures += 1
            print(f"selftest: {label}\n  expected {expected} in {expected_polls} poll(s), got {statuses} in {n}")
    return failures


# Cases that pin down both halves. The YAML ones are regression guards as much
# as tests: `on:` is the single nastiest key in the GitHub Actions schema,
# because YAML 1.1 reads a bare `on` as the boolean True and pyyaml duly hands
# back a dict keyed by True rather than by the string. A checker that looks up
# "on" finds nothing and reports every workflow as untriggered, which is the
# same all-clear it would print if the workflows were genuinely fine.
#
# (label, sources, tag, expected)
SELFTEST_DISCOVERY = [
    (
        "tags: ['v*'] matches a version tag",
        {"vulncheck.yml": "on:\n  push:\n    tags: ['v*']\n"},
        "v0.6.0",
        ["vulncheck.yml"],
    ),
    (
        "a ! pattern excludes a prerelease tag",
        {"vulncheck.yml": "on:\n  push:\n    tags: ['v*', '!v*-*']\n"},
        "v0.6.0-dev.1",
        [],
    ),
    (
        "a ! pattern leaves a release tag in",
        {"vulncheck.yml": "on:\n  push:\n    tags: ['v*', '!v*-*']\n"},
        "v0.6.0",
        ["vulncheck.yml"],
    ),
    (
        "quoted 'on' key, same answer",
        {"vulncheck.yml": "'on':\n  push:\n    tags: ['v*']\n"},
        "v0.6.0",
        ["vulncheck.yml"],
    ),
    (
        "schedule and dispatch only, no tag trigger",
        {"scorecard.yml": "on:\n  schedule:\n    - cron: '30 2 * * 1'\n  workflow_dispatch:\n"},
        "v0.6.0",
        [],
    ),
    (
        "push to branches is not a tag trigger",
        {"test.yml": "on:\n  push:\n    branches: [main]\n  pull_request:\n"},
        "v0.6.0",
        [],
    ),
    (
        "a tag filter that does not match the version is out of scope",
        {"demo.yml": "on:\n  push:\n    tags: ['demo-*']\n"},
        "v0.6.0",
        [],
    ),
    (
        "tags-ignore wins over a matching tags pattern",
        {"pub.yml": "on:\n  push:\n    tags: ['v*']\n    tags-ignore: ['v*-b*']\n"},
        "v0.7.0-b1",
        [],
    ),
    (
        "two in scope, sorted",
        {
            "publish-images.yml": "on:\n  push:\n    tags: ['v*']\n",
            "vulncheck.yml": "on:\n  schedule:\n    - cron: '30 6 * * 1'\n  push:\n    tags: ['v*']\n",
        },
        "v0.6.0",
        ["publish-images.yml", "vulncheck.yml"],
    ),
]

# (label, runs, tag, expected status)
SELFTEST_RUNS = [
    (
        "a successful push run against the tag",
        [{"event": "push", "head_branch": "v0.6.0", "status": "completed", "conclusion": "success"}],
        "v0.6.0",
        OK,
    ),
    (
        "a manual dispatch against the tag ref still counts",
        [{"event": "workflow_dispatch", "head_branch": "v0.6.0", "status": "completed", "conclusion": "success"}],
        "v0.6.0",
        OK,
    ),
    (
        "fired and failed is not missing, and is not ok either",
        [{"event": "push", "head_branch": "v0.6.0", "status": "completed", "conclusion": "failure"}],
        "v0.6.0",
        FAILED,
    ),
    (
        "still running",
        [{"event": "push", "head_branch": "v0.6.0", "status": "in_progress", "conclusion": None}],
        "v0.6.0",
        PENDING,
    ),
    (
        "the v0.6.0 case: runs exist, none of them about the tag",
        [
            {"event": "schedule", "head_branch": "main", "status": "completed", "conclusion": "success"},
            {"event": "workflow_dispatch", "head_branch": "main", "status": "completed", "conclusion": "success"},
        ],
        "v0.6.0",
        MISSING,
    ),
    (
        "a run against a different tag does not count",
        [{"event": "push", "head_branch": "v0.5.2", "status": "completed", "conclusion": "success"}],
        "v0.6.0",
        MISSING,
    ),
    (
        "no runs at all",
        [],
        "v0.6.0",
        MISSING,
    ),
    (
        "one success is enough when an earlier attempt failed",
        [
            {"event": "push", "head_branch": "v0.6.0", "status": "completed", "conclusion": "success"},
            {"event": "push", "head_branch": "v0.6.0", "status": "completed", "conclusion": "failure"},
        ],
        "v0.6.0",
        OK,
    ),
]


# (label, sources, expected)
SELFTEST_RESTORE = [
    (
        "a tag workflow that sets up Go and restores passes",
        {"v.yml": "on:\n  push:\n    tags: ['v*']\njobs:\n  a:\n    steps:\n      - run: bash scripts/release-replaces.sh restore\n      - uses: actions/setup-go@v7\n"},
        [],
    ),
    (
        "the v0.8.8 case: a tag workflow sets up Go and never restores",
        {"npm.yml": "on:\n  push:\n    tags: ['v*']\njobs:\n  a:\n    steps:\n      - uses: actions/setup-go@v7\n"},
        ["npm.yml"],
    ),
    (
        "a tag workflow without Go needs no restore",
        {"img.yml": "on:\n  push:\n    tags: ['v*']\njobs:\n  a:\n    steps:\n      - uses: docker/build-push-action@v7\n"},
        [],
    ),
    (
        "a Go workflow that never fires on a tag needs no restore",
        {"test.yml": "on:\n  push:\n    branches: [main]\njobs:\n  a:\n    steps:\n      - uses: actions/setup-go@v7\n"},
        [],
    ),
]


def selftest() -> int:
    failures = 0
    for label, sources, expected in SELFTEST_RESTORE:
        got = missing_restore(sources)
        if got != expected:
            failures += 1
            print(f"selftest: {label}\n  expected {expected}, got {got}")
    for label, sources, tag, expected in SELFTEST_DISCOVERY:
        got = tag_triggered_workflows(sources, tag)
        if got != expected:
            failures += 1
            print(f"selftest: {label}\n  expected {expected}, got {got}")
    for label, runs, tag, expected in SELFTEST_RUNS:
        got, _ = assess_runs(runs, tag)
        if got != expected:
            failures += 1
            print(f"selftest: {label}\n  expected {expected}, got {got}")
    failures += selftest_wait()
    total = len(SELFTEST_RESTORE) + len(SELFTEST_DISCOVERY) + len(SELFTEST_RUNS) + len(SELFTEST_WAIT)
    print(f"selftest: {total - failures}/{total} cases pass")
    return 1 if failures else 0


def read_workflows() -> dict[str, str]:
    sources = {}
    for fn in sorted(os.listdir(WORKFLOW_DIR)):
        if fn.endswith((".yml", ".yaml")):
            with open(os.path.join(WORKFLOW_DIR, fn), encoding="utf-8") as fh:
                sources[fn] = fh.read()
    return sources


def fetch_runs(workflow: str) -> list[dict]:
    out = subprocess.run(
        ["gh", "api", f"repos/{REPO}/actions/workflows/{workflow}/runs?per_page=100"],
        capture_output=True,
        text=True,
    )
    if out.returncode != 0:
        print(f"check-release-workflows: cannot read runs for {workflow}")
        print(f"  {out.stderr.strip()}")
        return []
    return json.loads(out.stdout).get("workflow_runs", [])


def main() -> int:
    if "--selftest" in sys.argv:
        return selftest()
    if "--check-restore" in sys.argv:
        missing = missing_restore(read_workflows())
        for name in missing:
            print(f"check-release-workflows: {name} fires on a tag and sets up Go, but never runs")
            print(f"  `{RESTORE_CALL}`. The tag's tree has no in-repo replaces (#1488).")
        if missing:
            return 1
        print("check-release-workflows: every tag workflow that builds Go restores the replaces")
        return 0

    argv = sys.argv[1:]
    timeout = 0.0
    if "--wait" in argv:
        i = argv.index("--wait")
        try:
            timeout = float(argv[i + 1])
        except (IndexError, ValueError):
            print("check-release-workflows: --wait needs a number of seconds")
            return 2
        del argv[i : i + 2]
    args = [a for a in argv if not a.startswith("-")]
    if len(args) != 1:
        print(__doc__)
        return 2
    tag = args[0]

    workflows = tag_triggered_workflows(read_workflows(), tag)
    if not workflows:
        print(f"check-release-workflows: no workflow claims to fire on {tag}")
        return 1

    bad = 0
    verdicts = wait_for_verdicts(workflows, tag, fetch_runs, timeout)
    for workflow in workflows:
        status, detail = verdicts[workflow]
        print(f"  {status:<8} {workflow:<22} {detail}")
        if status != OK:
            bad += 1

    if bad:
        print()
        print(f"check-release-workflows: {bad} of {len(workflows)} did not run green against {tag}.")
        print("  A tag whose workflows never fired looks identical to one whose")
        print("  workflows all passed. Check the push that created the tag: a")
        print("  large multi-ref push raises no push event at all (#1412).")
        return 1

    print(f"check-release-workflows: ok ({len(workflows)} workflow(s) ran green against {tag})")
    return 0


if __name__ == "__main__":
    sys.exit(main())
