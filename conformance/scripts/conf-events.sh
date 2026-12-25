#!/usr/bin/env bash
# MCP Events conformance — informational (exit 0 regardless of check results).
# Drives examples/events/kitchen-sink via the fork's scenario runner.
#
# INFO rather than a gate because MCP Events is SEP-3415, still a draft
# (modelcontextprotocol/modelcontextprotocol#3415). The rows quote the SEP at a
# pinned commit (#1502), so a red run after the SEP moves can mean the text
# changed rather than that mcpkit regressed. Flip this to a gate once the SEP
# is accepted.
#
# EVENTS_PORT picks the fixture's port and refuses if it is held. Unset, the
# script takes the first free port from 18101, so two sessions on one machine
# can run this at once (#1534).
#
# Runner-agnostic: the Makefile + justfile `testconf-events` recipes call this
# directly. REPO_ROOT + MCPCONFORMANCE_EVENTS_PATH resolve via _common.sh
# (path-defaults.sh); override the latter via env.
set -u
. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/_common.sh"

require_conf_dir MCPCONFORMANCE_EVENTS_PATH \
    "Run 'make conf-events-setup' to create it, or set MCPCONFORMANCE_EVENTS_PATH=<path-to-clone>." \
    "Default expects the feat/events-conformance-suite branch checked out at ../conf-events."
build_conf_dist MCPCONFORMANCE_EVENTS_PATH

(cd "${REPO_ROOT}/examples/events/kitchen-sink" && go build -o kitchen-sink-events .)

if [ -n "${EVENTS_PORT:-}" ]; then
    PORT="${EVENTS_PORT}"
    require_port_free "${PORT}"
else
    PORT=$(first_free_port 18101) || exit 1
fi

OUT=$(mktemp -d -t conf-events.XXXXXX)
echo "Spawning fixture on :${PORT}, scratch dir $OUT"

# The suite serves its webhook receiver over https when EVENTS_RECEIVER_CA_DIR
# holds a CA, and the fixture has to trust that CA before it starts. So the CA
# is made here, before either side runs, and the suite reuses it. Over https
# the receiver's well-known document counts, so its verification row is graded.
# If openssl fails, both sides fall back to the http receiver.
CA_DIR="$OUT/ca"
CA_ARGS=""
mkdir -p "$CA_DIR"
if openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 \
    -subj "/CN=mcpkit events conformance CA" \
    -addext "basicConstraints=critical,CA:TRUE" \
    -addext "keyUsage=critical,keyCertSign,cRLSign" \
    -keyout "$CA_DIR/ca-key.pem" -out "$CA_DIR/ca.pem" > "$OUT/openssl.log" 2>&1; then
    export EVENTS_RECEIVER_CA_DIR="$CA_DIR"
    CA_ARGS="--conformance-ca=$CA_DIR/ca.pem"
else
    echo "openssl could not make the receiver CA, so the receiver stays on http (see $OUT/openssl.log)"
fi

# The synthetic feeders are left at their defaults. They emit on a 2-4s
# cadence, which is what gives the EventOccurrence checks something real to
# grade; a silent fixture reports them untestable instead, which is correct but
# tells us less.
# --conformance-events registers the diagnostic control tools and the
# poll-and-push-only event type. Without it several rows describe conditions a
# healthy server never produces during a run — an upstream failure, a retention
# gap, a delivery mode a type does not offer — and report untestable, which the
# suite renders red. The flag is off by default because kitchen-sink is a
# published example first; see examples/CONVENTIONS.md § Conformance fixtures.
"${REPO_ROOT}/examples/events/kitchen-sink/kitchen-sink-events" \
    --serve -addr=":${PORT}" --conformance-events ${CA_ARGS:+"$CA_ARGS"} \
    > "$OUT/server.log" 2>&1 &
PID=$!
for i in 1 2 3 4 5 6 7 8 9 10; do
    curl -sf -o /dev/null -X OPTIONS "http://localhost:${PORT}/mcp" && break
    sleep 0.3
done
require_fixture_alive "$PID" "$OUT/server.log"

# All five scenarios. events-webhook-delivery needs the harness to be the
# receiver, on loopback, which the fixture's SSRF guards refuse. The scenario
# grades that refusal first, then calls events_conformance_allow_callback_origin
# for its receiver's origin alone and subscribes again (#1457). Before that
# control existed the scenario was left out, because the only way in was
# lifting the guards wholesale, which parks the SSRF rows red.
EVENTS_SCENARIOS="events-discovery events-poll events-push events-webhook events-webhook-delivery"
RC=0
for S in ${EVENTS_SCENARIOS}; do
    # events-push watches an idle heartbeat to grade the cadence rows, so it
    # needs longer than the runner's default or those rows report untestable.
    # events-webhook-delivery waits out the server's retry schedule (~30s).
    TIMEOUT_ARGS=""
    [ "${S}" = "events-push" ] && TIMEOUT_ARGS="--timeout 60000"
    [ "${S}" = "events-webhook-delivery" ] && TIMEOUT_ARGS="--timeout 90000"
    # shellcheck disable=SC2086 # deliberate word-splitting: empty means no flag
    (cd "${MCPCONFORMANCE_EVENTS_PATH}" && \
        node dist/index.js server \
            --url "http://localhost:${PORT}/mcp" \
            --scenario "${S}" \
            ${TIMEOUT_ARGS} \
            -o "$OUT/checks-${S}" > "$OUT/runner-${S}.log" 2>&1)
    SRC=$?
    SUMMARY=$(grep -E "Passed:" "$OUT/runner-${S}.log" | tail -1 | sed 's/\x1b\[[0-9;]*m//g')
    echo "  ${S}: ${SUMMARY:-runner exited ${SRC} (see $OUT/runner-${S}.log)}"
    [ ${SRC} -ne 0 ] && RC=${SRC}
done

kill $PID 2>/dev/null
wait $PID 2>/dev/null

if [ $RC -ne 0 ]; then
    echo "==================================================================="
    echo "testconf-events: INFORMATIONAL — a runner invocation exited $RC (artifacts in $OUT)"
    echo "This suite is INFO status in conformance/local-suites.yaml."
    echo "events-discovery and events-poll are green; issue 1380 closed the"
    echo "divergences they used to report. The push and webhook scenarios are"
    echo "expected to report these, tracked in issue 1425:"
    echo "  - push notifications carry no subscriptionId in _meta, so a client"
    echo "    running two subscriptions cannot tell which one an event is for."
    echo "  - events/subscribe accepts an http:// delivery.url, where the"
    echo "    document requires -32602."
    echo "  - events/unsubscribe answers success for a key that was never"
    echo "    subscribed, so a typo reads as a successful teardown."
    echo "Exiting 0 so the umbrella reaches refresh-conformance. See issue 1374."
    echo "==================================================================="
    for S in ${EVENTS_SCENARIOS}; do
        echo "--- ${S} ---"; tail -20 "$OUT/runner-${S}.log" 2>/dev/null
    done
fi
exit 0
