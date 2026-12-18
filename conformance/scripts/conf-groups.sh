#!/usr/bin/env bash
# Groups extension conformance (progressive-disclosure-wg PR 19, #1708).
# Drives examples/disclosure through the fork's `groups` server scenario,
# and cmd/testclient through its two client scenarios (#1726). Each runs on
# both wires: the draft (stateless) wire, which extension scenarios run on by
# default, and 2025-11-25 (session) with --force.
#
# The script exits 1 on any FAILURE row, so `make exercise-disclosure` sees a
# regression. testall runs it as an info stage, the way it runs the other
# fork-sourced suites: the scenario lives on panyam/mcpconformance until the
# WG draft settles, and its check IDs use a groups- prefix until the SEP has a
# number.
#
# Runner-agnostic: the Makefile + justfile `testconf-groups` recipes call this
# directly. REPO_ROOT + MCPCONFORMANCE_GROUPS_PATH resolve via _common.sh
# (path-defaults.sh); override the latter via env.
set -u
. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/_common.sh"

require_conf_dir MCPCONFORMANCE_GROUPS_PATH \
    "Run 'make conf-groups-setup' to create it, or set MCPCONFORMANCE_GROUPS_PATH=<path-to-clone>." \
    "Default expects the feat/groups-conformance branch checked out at ../conf-groups."
build_conf_dist MCPCONFORMANCE_GROUPS_PATH

PORT="${GROUPS_PORT:-18098}"
BIN_DIR=$(mktemp -d -t conf-groups-bin.XXXXXX)
(cd "${REPO_ROOT}/examples/disclosure" && go build -o "${BIN_DIR}/disclosure" .) || exit 1

OUT=$(mktemp -d -t conf-groups.XXXXXX)
echo "Spawning examples/disclosure on :${PORT}, scratch dir $OUT"
require_port_free "${PORT}"
"${BIN_DIR}/disclosure" --serve --addr=":${PORT}" > "$OUT/server.log" 2>&1 &
PID=$!
trap 'kill $PID 2>/dev/null; wait $PID 2>/dev/null' EXIT

for i in $(seq 1 30); do
    curl -sf -o /dev/null -X OPTIONS "http://localhost:${PORT}/mcp" && break
    sleep 0.3
done
require_fixture_alive "$PID" "$OUT/server.log"

# The scenario is registered in the pending suite, since the everything-server
# does not implement the extension, so it runs by exact name.
for wire in stateless session; do
    args=""
    [ "$wire" = session ] && args="--spec-version 2025-11-25 --force"
    # shellcheck disable=SC2086
    (cd "${MCPCONFORMANCE_GROUPS_PATH}" && \
        node dist/index.js server \
            --url "http://localhost:${PORT}/mcp" \
            --scenario groups $args \
            -o "$OUT/checks-$wire" >> "$OUT/runner.log" 2>&1)
done

# Client scenarios: the runner is the server, and cmd/testclient is the
# client under test (#1726). Each name carries the checks a passing run
# emits. Fewer means the client never reached the part under test. These
# stay out of client-check-counts.json, since conf-client.sh rewrites that
# file from the upstream run alone.
CLIENT_SCENARIOS="groups-client-unadvertised:1 groups-client-cycle:2"
(cd "${REPO_ROOT}/cmd/testclient" && go build -buildvcs=false -o "${BIN_DIR}/testclient" .) || exit 1
CLIENT_FAILS=0; CLIENT_PASSES=0; CLIENT_WANT=0
for wire in stateless session; do
    args="--spec-version draft --force"
    [ "$wire" = session ] && args="--spec-version 2025-11-25 --force"
    for entry in $CLIENT_SCENARIOS; do
        s=${entry%%:*}; want=${entry##*:}
        dir="$OUT/client-$wire-$s"
        # shellcheck disable=SC2086
        (cd "${MCPCONFORMANCE_GROUPS_PATH}" && \
            node dist/index.js client \
                --command "${BIN_DIR}/testclient" \
                --scenario "$s" $args \
                -o "$dir" </dev/null >> "$OUT/runner.log" 2>&1)
        rc=$?
        CHECKS=$(find "$dir" -name checks.json 2>/dev/null)
        # shellcheck disable=SC2086
        f=$(cat $CHECKS /dev/null | grep -c '"status": "FAILURE"'); p=$(cat $CHECKS /dev/null | grep -c '"status": "SUCCESS"')
        CLIENT_PASSES=$((CLIENT_PASSES+p)); CLIENT_WANT=$((CLIENT_WANT+want))
        if [ "$rc" -ne 0 ] || [ "$f" -gt 0 ] || [ "$p" -lt "$want" ]; then
            echo "testconf-groups: client $s on $wire: $p pass (want $want) / $f fail, exit $rc"
            CLIENT_FAILS=$((CLIENT_FAILS+1))
        fi
    done
done

FAILS=0; PASSES=0; SKIPS=0; WARNS=0; SUMMARY=""
for wire in stateless session; do
    CHECKS=$(find "$OUT/checks-$wire" -name checks.json 2>/dev/null)
    if [ -z "$CHECKS" ]; then
        echo "testconf-groups: the runner produced no checks.json on the $wire wire"
        tail -30 "$OUT/runner.log"
        exit 1
    fi
    # shellcheck disable=SC2086
    f=$(cat $CHECKS | grep -c '"status": "FAILURE"'); p=$(cat $CHECKS | grep -c '"status": "SUCCESS"')
    # shellcheck disable=SC2086
    s=$(cat $CHECKS | grep -c '"status": "SKIPPED"'); w=$(cat $CHECKS | grep -c '"status": "WARNING"')
    FAILS=$((FAILS+f)); PASSES=$((PASSES+p)); SKIPS=$((SKIPS+s)); WARNS=$((WARNS+w))
    SUMMARY="$SUMMARY $wire $p/$((p+f+w))"
done
SUMMARY="$SUMMARY, client $CLIENT_PASSES/$CLIENT_WANT"
echo "testconf-groups: $PASSES pass / $FAILS fail / $WARNS warn / $SKIPS skip,$SUMMARY (artifacts: $OUT)"

if [ "$CLIENT_FAILS" -gt 0 ]; then
    echo "$CLIENT_FAILS client scenario run(s) failed; see $OUT/client-*"
    grep -h -B 4 '"status": "FAILURE"' "$OUT"/client-*/*/checks.json "$OUT"/client-*/checks.json 2>/dev/null | head -40
    exit 1
fi

if [ "$FAILS" -gt 0 ]; then
    echo "Unexpected FAILURE rows:"
    grep -h -B 4 '"status": "FAILURE"' "$OUT"/checks-*/*/checks.json "$OUT"/checks-*/checks.json 2>/dev/null | head -80
    exit 1
fi
