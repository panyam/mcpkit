#!/usr/bin/env bash
# protogen sub-module tests. Runner-agnostic. examples/protogen/bookservice runs on
# protokit's protoc-gen-mcp now, so protogen has no e2e of its own (panyam/protokit#37).
set -eu
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT/experimental/ext/protogen" && go test ./... -count=1 -timeout 30s
