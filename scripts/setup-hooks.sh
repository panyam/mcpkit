#!/usr/bin/env bash
# Installs the opt-in pre-commit hook. `make setup-hooks` runs `make hooks`
# first, which installs local-ci's pre-push hook; that hook runs
# scripts/pre-push-hook.sh through `make prepush`. Both are bypassable with
# --no-verify, so neither is the real gate — check-no-binaries.sh in CI is.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

for hook in pre-commit; do
    cp "scripts/$hook-hook.sh" ".git/hooks/$hook"
    chmod +x ".git/hooks/$hook"
    echo "Installed .git/hooks/$hook -> scripts/$hook-hook.sh"
done
