#!/usr/bin/env bash
# All of CI, in one place, so GitHub's runs and local runs run the same commands
# (panyam/ci-actions local-ci). Each job in .github/workflows/test.yml sets up tools and runs one
# `make ci-<group>`, named after the job. `make ci` runs every group, one after another.
#
#   scripts/ci.sh test                 the fast gates, unit and wasm tests, vet, and the conformance suite
#   scripts/ci.sh test-auth            ext/auth and tests/e2e
#   scripts/ci.sh examples-build       every example module compiles and vets
#   scripts/ci.sh examples-test        every example test
#   scripts/ci.sh tagged-modules       every module in SUB_MODS_TO_TAG builds, vets and tests
#   scripts/ci.sh release-rehearsal    a release at a fake version in a clone, needs full history
#   scripts/ci.sh test-ui              ext/ui
#   scripts/ci.sh test-events          the experimental events modules
#   scripts/ci.sh test-rooms           the room bridge, over massrelay, roomsevents and the TS client
#   scripts/ci.sh test-agents          the experimental agents modules and the ext/ui bridge JS
#   scripts/ci.sh apps-any-frontend    four View runtimes driven in a browser
#   scripts/ci.sh rooms-aipage         an agent drives a lanternfall player's page in a browser
#   scripts/ci.sh web-examples         each browser-ready example page loads and calls a tool
#   scripts/ci.sh conformance-report   CONFORMANCE.md is fresh against its pinned upstream
#   scripts/ci.sh apps-compat-report   conformance/apps/COMPAT.md is fresh against issue 533
#   scripts/ci.sh all                  every group
#
# Each step prints `ci: <step> start`, then `ci: <step> pass|FAIL, <details>`, with its output in
# $log_dir/<step>.log. A failed step doesn't stop the others; the script exits 1 at the end. The
# run ends with one `local-ci-summary:` line, also written to $GITHUB_STEP_SUMMARY on GitHub.
# The browser groups need Chrome (or Playwright's own Chromium), pnpm and Node.
set -uo pipefail

# Pinned: an unpinned npx picks up each new release mid-CI (#1797). Bump it
# on purpose, and fix what the new release flags in the same change.
CONF_PKG="@modelcontextprotocol/conformance@${MCP_CONFORMANCE_VERSION:-0.2.0}"
cd "$(dirname "${BASH_SOURCE[0]}")/.."
# A run from a git hook inherits GIT_DIR, which would point the clones below at this repo.
# shellcheck disable=SC2046
unset $(git rev-parse --local-env-vars)

groups_all=(test test-auth examples-build examples-test tagged-modules release-rehearsal test-ui
  test-events test-rooms test-agents apps-any-frontend rooms-aipage web-examples
  conformance-report apps-compat-report)
group=${1:-all}
case " all ${groups_all[*]} " in *" $group "*) ;; *) echo "usage: $0 [all|${groups_all[*]// /|}]" >&2; exit 2 ;; esac

log_dir=${LOCAL_CI_ARTIFACTS:-$(mktemp -d)}
mkdir -p "$log_dir"
failed=0 steps=0 failed_steps=()

# step <name> <command...>: runs it with its output in $log_dir/<name>.log, and prints one line.
step() {
  local name=$1 start=$SECONDS
  shift
  steps=$((steps + 1))
  echo "ci: $name start"
  if "$@" >"$log_dir/$name.log" 2>&1; then
    echo "ci: $name pass, $((SECONDS - start))s"
  else
    echo "ci: $name FAIL, $((SECONDS - start))s. Log: $log_dir/$name.log" >&2
    { grep -E '^(FAIL|--- FAIL|panic:)' "$log_dir/$name.log" || tail -20 "$log_dir/$name.log"; } | head -20 | sed 's/^/  /' >&2
    # On GitHub the log folder goes away with the runner, so the whole log goes in the job output.
    [ -z "${GITHUB_ACTIONS:-}" ] || cat "$log_dir/$name.log" >&2
    failed=1
    failed_steps+=("$name")
  fi
}

free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }

# On GitHub, setup-browser sets CHROME_PATH to the runner's Chrome. Here, use this machine's Chrome
# the same way. Without one, the e2e scripts install Playwright's Chromium.
if [ -z "${CHROME_PATH:-}" ]; then
  for c in "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" "$(command -v google-chrome-stable || true)" "$(command -v google-chrome || true)"; do
    if [ -n "$c" ] && [ -x "$c" ]; then export CHROME_PATH=$c; break; fi
  done
fi

# --- test -----------------------------------------------------------------------------------------

# cmd/testserver on a port of its own, graded by the upstream conformance suite against
# conformance/baseline.yml.
conformance_suite() {
  local port pid rc i bin
  port=$(free_port)
  bin=$(mktemp -d)
  go build -o "$bin/testserver" ./cmd/testserver || return 1
  STREAMABLE=1 PORT=$port "$bin/testserver" >"$bin/testserver.log" 2>&1 &
  pid=$!
  for i in $(seq 1 30); do
    curl -s -o /dev/null -X POST "http://localhost:$port/mcp" \
      -H "Content-Type: application/json" \
      -H "Accept: application/json, text/event-stream" \
      -d '{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"ci","version":"0.0"}}}' \
      2>/dev/null && break
    kill -0 "$pid" 2>/dev/null || { echo "testserver exited:"; cat "$bin/testserver.log"; rm -rf "$bin"; return 1; }
    sleep 1
  done
  npx -y "$CONF_PKG" server --url "http://localhost:$port/mcp" --expected-failures conformance/baseline.yml
  rc=$?
  kill "$pid" 2>/dev/null
  wait "$pid" 2>/dev/null
  cat "$bin/testserver.log"
  rm -rf "$bin"
  return $rc
}

group_test() {
  step check-workflows scripts/local-ci check-workflows
  step check-binaries scripts/local-ci check-binaries
  step ext-isolation ./scripts/check-ext-isolation.sh
  step recipe-complexity make check-recipe-complexity
  step release-workflows-selftest make check-release-workflows-selftest
  step conf-fixture-guards make check-conf-fixture-guards
  step kcl-guards make check-kcl-guards
  step rooms-ts-version make check-rooms-ts-version
  step bump-pins-selftest make bump-pins-selftest
  step unit-tests go test ./... -v -count=1
  step wasm-tests make test-wasm
  step vet go vet ./...
  step dep-consistency python3 scripts/check_dep_consistency.py
  step tag-set python3 scripts/check_tag_set.py
  step dependabot-dirs python3 scripts/check_dependabot_dirs.py
  step conformance-suite conformance_suite
}

# --- the module and example groups ----------------------------------------------------------------

group_test_auth() {
  step auth-tests bash -c 'cd ext/auth && go test ./... -v -count=1'
  step e2e-tests bash -c 'cd tests/e2e && go test ./... -v -count=1 -timeout 60s'
}

group_test_events() {
  step events-tests bash experimental/scripts/test-events.sh
  step events-client-go-tests bash experimental/scripts/test-events-clients-go.sh
}

group_test_rooms() {
  step rooms-tests bash experimental/scripts/test-rooms.sh
  step rooms-massrelay-tests bash experimental/scripts/test-rooms-massrelay.sh
  step roomsevents-tests bash experimental/scripts/test-roomsevents.sh
  step rooms-ts-tests bash experimental/scripts/test-rooms-ts.sh
}

group_test_agents() {
  step agents-tests bash experimental/scripts/test-agents.sh
  step agents-client-go-tests bash experimental/scripts/test-agents-clients-go.sh
  step bridge-js-tests bash ext/ui/scripts/test-bridge.sh
  step bridge-build-current bash ext/ui/scripts/check-bridge.sh
}

# --- browser groups: Playwright starts the server on E2E_PORT ------------------------------------

group_apps_any_frontend() {
  step any-frontend-go-tests bash -c 'cd examples/apps/any-frontend && go test ./... -count=1'
  step any-frontend-views-current bash examples/apps/any-frontend/scripts/check-views.sh
  step any-frontend-e2e env E2E_PORT="$(free_port)" bash examples/apps/any-frontend/scripts/test-e2e.sh
}

# GitHub has no ANTHROPIC_API_KEY, so the LangGraph game master skips there. It skips here too.
group_rooms_aipage() {
  step lanternfall-go-tests bash -c 'cd examples/rooms/lanternfall && go test ./... -count=1'
  step lanternfall-web-current bash examples/rooms/lanternfall/scripts/check-web.sh
  step lanternfall-e2e env -u ANTHROPIC_API_KEY E2E_PORT="$(free_port)" bash examples/rooms/lanternfall/scripts/test-e2e.sh
}

# --- report freshness -----------------------------------------------------------------------------

# Clones modelcontextprotocol/conformance at the SHA in CONFORMANCE.md's stamp line, then
# regenerates CONFORMANCE.md against a testserver on a free port. Pinning to the stamp means the
# gate checks the committed file is reproducible from its declared inputs; bumping upstream is a
# `make refresh-conformance` and a commit (issue 498). tier-check needs a GitHub token.
conformance_fresh() {
  local SHA dir rc
  SHA="$(sed -n 's/.*upstream-conformance@\([a-f0-9]\{40\}\).*/\1/p' CONFORMANCE.md | head -1)"
  if [ -z "$SHA" ]; then
    echo "Could not extract the upstream-conformance SHA from CONFORMANCE.md's stamp line."
    echo "Run 'make refresh-conformance' locally to regenerate the file."
    return 1
  fi
  echo "Pinned upstream-conformance@$SHA"
  dir=$(mktemp -d)
  git -C "$dir" init -q &&
    git -C "$dir" fetch -q --depth 1 https://github.com/modelcontextprotocol/conformance.git "$SHA" &&
    git -C "$dir" checkout -q FETCH_HEAD || { rm -rf "$dir"; return 1; }
  GITHUB_TOKEN=${GITHUB_TOKEN:-$(gh auth token 2>/dev/null || true)} \
    MCPCONFORMANCE_BASE_PATH=$dir REFRESH_PORT=$(free_port) make check-conformance-stale
  rc=$?
  # The check regenerates both files. Put the committed copies back, so a failure leaves the tree clean.
  git checkout -- CONFORMANCE.md docs/site/static/conformance/badge.json
  rm -rf "$dir"
  return $rc
}

group_conformance_report() {
  step uv-sync uv sync
  step conformance-renderer-tests bash -c 'cd tools/conformance-report && pnpm install --frozen-lockfile && pnpm test'
  step conformance-fresh conformance_fresh
  step snippets make check-snippets
}

# The refresh reads issue 533 through gh, which uses GH_TOKEN on GitHub and gh's login here.
compat_fresh() {
  local rc
  make check-apps-compat-stale
  rc=$?
  git checkout -- conformance/apps/COMPAT.md
  return $rc
}

group_apps_compat_report() {
  step compat-renderer-tests bash -c 'cd tools/compat-reports && pnpm install --frozen-lockfile && pnpm test'
  step compat-fresh compat_fresh
}

run_group() {
  case "$1" in
    test) group_test ;;
    test-auth) group_test_auth ;;
    examples-build) step examples-build make check-examples-build ;;
    examples-test)
      step example-tests-listed make check-example-tests-listed
      step example-tests make test-examples
      ;;
    tagged-modules) step tagged-modules make check-tagged-modules ;;
    release-rehearsal) step release-rehearsal make rehearse-release ;;
    test-ui) step ui-tests bash -c 'cd ext/ui && go test ./... -v -count=1 -timeout 30s' ;;
    test-events) group_test_events ;;
    test-rooms) group_test_rooms ;;
    test-agents) group_test_agents ;;
    apps-any-frontend) group_apps_any_frontend ;;
    rooms-aipage) group_rooms_aipage ;;
    web-examples) step web-examples env E2E_PORT="$(free_port)" make test-web-examples ;;
    conformance-report) group_conformance_report ;;
    apps-compat-report) group_apps_compat_report ;;
  esac
}

echo "ci: $group (logs in $log_dir)"
if [ "$group" = all ]; then
  for g in "${groups_all[@]}"; do run_group "$g"; done
else
  run_group "$group"
fi

# make ci leaves the tracked files as it found them.
dirty=$(git status --porcelain)
if [ -n "$dirty" ]; then
  echo "ci: the run left the tree dirty:" >&2
  echo "$dirty" | sed 's/^/  /' >&2
  failed=1
  failed_steps+=("clean-tree")
fi

go_tests=$(cat "$log_dir"/*.log 2>/dev/null | grep -cE '^[[:space:]]*--- PASS' || true)
go_pkgs=$(cat "$log_dir"/*.log 2>/dev/null | grep -cE '^ok[[:space:]]' || true)
line="local-ci-summary: $group: $steps steps, $go_tests Go tests passed in $go_pkgs packages"
[ "$failed" = 0 ] || line="$line, FAILED: ${failed_steps[*]}"
echo "$line"
[ -z "${GITHUB_STEP_SUMMARY:-}" ] || echo "$line" >>"$GITHUB_STEP_SUMMARY"
exit "$failed"
