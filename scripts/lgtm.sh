#!/usr/bin/env bash
# make lgtm and friends for the examples (#1775): one shared local Grafana stack, goapplib's
# grafana/otel-lgtm container, for every goapplib-based app on this machine.
#
#   scripts/lgtm.sh dashboards   start the stack if needed, load examples/lgtm/dashboards into folder mcpkit
#   scripts/lgtm.sh up|down|status
#   scripts/lgtm.sh network      connect the stack to the mcpkit Docker network, for compose examples
#
# The lgtm script ships in github.com/panyam/goapplib/telemetry. `go mod download` puts that module
# in the cache without adding it to any go.mod, so the library never depends on goapplib.
set -euo pipefail

LGTM_TELEMETRY_VERSION=${LGTM_TELEMETRY_VERSION:-v0.8.38}
root=$(cd "$(dirname "$0")/.." && pwd)

dir=$(GOFLAGS= go mod download -json "github.com/panyam/goapplib/telemetry@$LGTM_TELEMETRY_VERSION" |
  python3 -I -c 'import json, sys; print(json.load(sys.stdin)["Dir"])')
lgtm="$dir/lgtm/lgtm"
[ -f "$lgtm" ] || { echo "lgtm.sh: no lgtm script in $dir" >&2; exit 1; }

case ${1:-dashboards} in
  dashboards) sh "$lgtm" dashboards mcpkit "$root/examples/lgtm/dashboards" ;;
  up | down | status) sh "$lgtm" "$1" ;;
  network)
    # Compose examples send to the collector by container name on the mcpkit network.
    name=${LGTM_NAME:-goapplib-lgtm}
    sh "$lgtm" up >/dev/null
    # Compose creates the network and labels it. One made here would lack the labels, and Compose
    # would then refuse it, so the stack starts first.
    docker network inspect mcpkit >/dev/null 2>&1 ||
      { echo "lgtm.sh: no mcpkit network yet; start the compose stack first, then rerun" >&2; exit 1; }
    if docker network inspect mcpkit -f '{{range .Containers}}{{.Name}} {{end}}' | grep -qw "$name"; then
      echo "lgtm.sh: $name is already on the mcpkit network"
    else
      docker network connect --alias mcpkit-otel-collector mcpkit "$name"
      echo "lgtm.sh: connected $name to the mcpkit network as mcpkit-otel-collector"
    fi
    ;;
  *) echo "usage: scripts/lgtm.sh [dashboards|up|down|status|network]" >&2; exit 2 ;;
esac
