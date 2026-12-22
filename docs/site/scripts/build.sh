#!/usr/bin/env bash
# docs/site: build the site to dist/docs/ (purges stale output first). Runner-agnostic.
set -eu
DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$DIR"
echo "Building mcpkit docs site..."
rm -rf dist
MCPKIT_DOCS_ENV=production go run . -build
test -f dist/docs/static/css/main.css || { echo "static assets missing from the build" >&2; exit 1; }
(cd ../.. && uv run scripts/collect_walkthroughs.py)
bash ../../scripts/collect_web_examples.sh "$DIR/dist/docs/try"
