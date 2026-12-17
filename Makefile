# MCPKit Makefile

# Sub-modules that get tagged alongside the root module. Every importable
# sub-module (its own go.mod, `require`s the root) needs a tag here so
# downstream can `go get <module>@vX.Y.Z` — `replace` directives are ignored
# by non-main modules. ext/tasks, ext/skills, stores/redis, and the
# experimental events modules were added once they shipped their own go.mod.
#
# The agent SDK is not here and not in this repo: it was extracted to
# github.com/panyam/chakra. See VERSIONING.md.
# These lists and REPORT_DIR reach the recipe scripts through the environment.
# SUB_MODS_TO_TAG here is the authoritative one, as CLAUDE.md says; no script
# may grow a second copy.
export RUNNER := make
export SUB_MODS_TO_TAG SUB_MODS_ALL REPORT_DIR

SUB_MODS_TO_TAG := \
	ext/auth ext/otel ext/ui ext/tasks ext/skills ext/protomcp \
	stores/redis \
	experimental/ext/agents experimental/ext/agents/clients/go \
	experimental/ext/groups \
	experimental/ext/events \
	experimental/ext/events/stores/memory experimental/ext/events/stores/gorm experimental/ext/events/stores/redis \
	experimental/ext/events/clients/go \
	experimental/ext/protogen \
	experimental/ext/rooms experimental/ext/rooms/massrelay \
	experimental/integrations/roomsevents \
	cmd/testclient cmd/common cmd/mcpskills \
	examples/mcpskills-walkthrough \
	tests/e2e tests/keycloak


# Conformance test orchestration lives in `conformance/Makefile`.
# Per-suite MCPCONFORMANCE_*_PATH vars are documented there.
MCPKIT_DIR := $(abspath $(dir $(firstword $(MAKEFILE_LIST))))

# =============================================================================
# Build & test
# =============================================================================

build: ## Build all packages
	go build ./...

test: ## Run unit tests
	go test ./... -count=1 -timeout 30s

test-wasm: ## Run the js/wasm-only server tests under node (RunWorker, #1711)
	@bash scripts/go-test-wasm.sh server -run 'TestRunWorker' .

test-web-examples: ## Load every browser-ready example page in Chromium and call a tool (needs node + pnpm, #1712)
	@bash scripts/test-web-examples.sh

test-race: ## Run unit tests with race detector
	go test -race ./... -count=1 -timeout 60s

test-v: ## Run unit tests with verbose output
	go test ./... -count=1 -timeout 30s -v

cover: ## Run tests with coverage summary (root module only)
	go test -cover ./... -count=1 -timeout 30s

cover-html: ## Run tests with coverage and generate HTML report (root module only)
	@mkdir -p $(REPORT_DIR)
	go test -coverprofile=$(REPORT_DIR)/coverage.out ./... -count=1 -timeout 120s
	go tool cover -html=$(REPORT_DIR)/coverage.out -o $(REPORT_DIR)/coverage.html
	@echo "Coverage report: $(REPORT_DIR)/coverage.html"

cover-func: ## Show per-function coverage sorted by lowest (root module only)
	@mkdir -p $(REPORT_DIR)
	go test -coverprofile=$(REPORT_DIR)/coverage.out ./... -count=1 -timeout 30s
	go tool cover -func=$(REPORT_DIR)/coverage.out | sort -k3 -n | head -30

cover-all: ## Run coverage across root + all sub-modules, generate per-module HTML reports
	@./scripts/cover-all.sh

smoke: ## Run smoke tests (starts test servers, tests both transports via curl)
	bash scripts/smoke-test.sh

smoke-wire: ## Boot each --wire example and assert wire selection took effect (issue 824)
	bash scripts/smoke-wire.sh

verify-dual: ## Run each auto-drivable example walkthrough on both wires; assert behavioral parity (issue 478)
	bash scripts/verify-dual.sh

# Conformance shims — actual logic lives in conformance/Makefile.

testconfall: ## Run base + auth conformance only (delegates to conformance/Makefile)
	$(MAKE) -C conformance test

testconf: ## Run MCP conformance test suite (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf

testconfauth: ## Run MCP Auth conformance suite (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconfauth

testconf-client: ## Run full client conformance suite — core + auth + extensions (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-client

testconf-tasks: ## Run MCP Tasks v1 conformance (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-tasks

testconf-tasks-v2: ## Run SEP-2663 tasks conformance — upstream + mcpkit-local sentinel (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-tasks-v2

testconf-mrtr: ## Run SEP-2322 MRTR conformance — upstream + mcpkit-local sentinel (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-mrtr

testconf-file-inputs: ## Run SEP-2356 file-inputs conformance — fork-based (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-file-inputs

testconf-auth-server: ## Run server-side auth conformance — fork-based, RFC 9728 + RFC 8414 (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-auth-server

testconf-elicitation: ## Run SEP-1036 elicitation conformance (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-elicitation

testconf-skills: ## Run SEP-2640 skills conformance — upstream main (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-skills

testconf-events: ## Run MCP Events conformance — fork-based, informational (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-events

testconf-events-client: ## Run MCP Events client conformance — fork-based, informational (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-events-client

testconf-agents: ## Run agent discovery conformance (agents-wg#22), fork-based and informational (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-agents

conf-agents-setup: ## Create the agents suite checkout if missing (delegates to conformance/Makefile)
	$(MAKE) -C conformance conf-agents-setup

testconf-groups: ## Run groups extension conformance (progressive-disclosure-wg PR 19), fork-based (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-groups

conf-skills-setup: ## Create the skills suite checkout if missing (delegates to conformance/Makefile)
	$(MAKE) -C conformance conf-skills-setup

conf-groups-setup: ## Create the groups suite checkout if missing (delegates to conformance/Makefile)
	$(MAKE) -C conformance conf-groups-setup

conf-events-setup: ## Create the two events suite checkouts if missing (delegates to conformance/Makefile)
	$(MAKE) -C conformance conf-events-setup

conf-pending-setup: ## Create the file-inputs and auth-server suite checkout if missing (delegates to conformance/Makefile)
	$(MAKE) -C conformance conf-pending-setup

exercise-wire: ## Mission #1552 exercise: session vs stateless parity rows plus testconf, testconf-stateless, testconf-agents
	@bash scripts/exercise-wire.sh

exercise-disclosure: ## Mission #1701 exercise: testconf-skills, the SEP-2640 client scenarios, then examples/disclosure's plain and groups checks on both wires
	@bash scripts/exercise-disclosure.sh

exercise-aipage: ## Mission #1683 exercise: an agent drives a player's page in examples/rooms/lanternfall
	@bash scripts/exercise-aipage.sh

exercise-web-examples: ## Mission #1710 exercise: each wasm-ready example's scenario natively and under wasm, then its browser page build
	@bash scripts/exercise-web-examples.sh

exercise-events: ## Mission #1508 exercise: events server + Go client against the SEP-3415 suites, one table
	@bash scripts/exercise-events.sh

exercise-server-card: ## Mission #1737 exercise: kitchen-sink's Server Card read before connecting, then checked against the live server on each wire
	@bash scripts/exercise-server-card.sh

conf-events-remote: ## Grade another events server (EVENTS_REMOTE_URL, default metronome) through an OAuth proxy, informational
	@bash conformance/scripts/conf-events-remote.sh

testconf-stateless: ## Run SEP-2575 stateless conformance — drives examples/stateless (delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-stateless

testconf-upstream-audit: ## Audit mcpkit against modelcontextprotocol/conformance@main → conformance/UPSTREAM_AUDIT.md (informational; delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-upstream-audit

testconf-external-checker: ## Grade the mcpkit CLIENT against the external stateless-draft checker (live network, not a CI gate; delegates to conformance/Makefile)
	$(MAKE) -C conformance testconf-external-checker

refresh-conformance: ## Regenerate CONFORMANCE.md from upstream tier-check + traceability (delegates to conformance/Makefile)
	$(MAKE) -C conformance refresh-conformance

check-conformance-stale: check-local-suites-stale ## Fail if CONFORMANCE.md is stale relative to current testserver + upstream (CI gate)
	$(MAKE) -C conformance check-conformance-stale

check-local-suites-stale: ## CI gate — fail if conformance/local-suites.yaml drifts from the Makefile (cases A/B/C)
	uv run scripts/check_local_suites.py

check-examples-build: ## CI gate — every module under examples/ compiles and vets, test files included
	./scripts/check-examples-build.sh

check-example-tests-listed: ## CI gate — every example module with tests is run by test-examples or its own CI job (#1431)
	@python3 scripts/check_example_tests_listed.py

check-dep-consistency: ## CI gate — fail if a third-party dep is pinned at 2+ versions across published modules
	python3 scripts/check_dep_consistency.py

check-tagged-modules: ## CI gate — every module in SUB_MODS_TO_TAG builds and vets against main, and its tests run here unless another job runs them (#1486)
	@bash scripts/check-tagged-modules.sh

check-tag-set: ## CI gate — fail if a module outside examples/ and docs/ is missing from SUB_MODS_TO_TAG (#1319)
	python3 scripts/check_tag_set.py

check-dependabot-dirs: ## CI gate — fail if a directory in .github/dependabot.yml no longer exists
	python3 scripts/check_dependabot_dirs.py

update-dep-baseline: ## Accept the current dependency divergence as the new baseline
	python3 scripts/check_dep_consistency.py --update-baseline

dep-sweep: ## Repo-wide dependency sweep (usage: make dep-sweep MODE=patch|minor); see scripts/dep-sweep.sh
	bash scripts/dep-sweep.sh $(or $(MODE),minor)

check-snippets: ## CI gate — fail if docs/GETTING_STARTED.md Go snippets drift from examples/getting-started/ (issue 853)
	go run ./tools/check-snippets

check-auth-markers: ## Fail if an AUTH_SPEC_COVERAGE.md clause lacks its inline ext/auth marker (issue 504)
	go run ./tools/check-auth-markers

refresh-apps-compat-report: ## Regenerate conformance/apps/COMPAT.md from umbrella tracking issue (#533). Uses gh CLI.
	./scripts/refresh-apps-compat-report.sh

check-apps-compat-stale: refresh-apps-compat-report ## Fail if conformance/apps/COMPAT.md is stale relative to umbrella #533 (CI gate)
	@./scripts/check-apps-compat-stale.sh



test-auth: ## Run auth sub-module tests
	@bash scripts/test-auth.sh

test-otel: ## Run SEP-414 ext/otel adapter sub-module tests
	@bash scripts/test-otel.sh

test-otel-example: ## Run the examples/otel/stdout smoke test
	@bash scripts/test-otel-example.sh

test-ui: ## Run UI extension sub-module tests
	@bash ext/ui/scripts/test.sh

test-skills: ## Run skills extension sub-module tests (SEP-2640, experimental)
	cd ext/skills && go test ./... -count=1 -timeout 30s

test-mcpskills: ## Run cmd/mcpskills CLI smoke tests (SEP-2640)
	cd cmd/mcpskills && go test ./... -count=1 -timeout 60s

build-mcpskills: ## Build the mcpskills CLI binary into ./bin/mcpskills
	@mkdir -p bin
	cd cmd/mcpskills && go build -o ../../bin/mcpskills .
	@echo "wrote bin/mcpskills"

test-mcpskills-walkthrough: ## Run the mcpskills CLI walkthrough non-interactively as a CI smoke test
	cd examples/mcpskills-walkthrough && go run . --non-interactive

build-bridge: ## Compile mcp-app-bridge.ts → .js (delegates to ext/ui)
	@bash ext/ui/scripts/build-bridge.sh

test-protogen: ## Run protogen sub-module tests + e2e example
	@bash scripts/test-protogen.sh

test-e2e: ## Run all E2E tests (auth, apps — no Docker)
	@bash scripts/test-e2e.sh

test-experimental: ## Run all experimental POC tests
	@./scripts/test-experimental.sh

test-examples: ## Run every infra-free example test (delegates to examples/Makefile)
	$(MAKE) -C examples test

lgtm: ## Start goapplib's shared Grafana stack and load the mcpkit dashboards (examples/Makefile has lgtm-up/down/status/network)
	@bash scripts/lgtm.sh dashboards

test-experimental-events: ## Run experimental ext/events library tests
	@bash experimental/scripts/test-events.sh

test-experimental-events-clients-go: ## Run experimental ext/events Go client SDK tests
	@bash experimental/scripts/test-events-clients-go.sh

test-experimental-events-stores-gorm: ## Run experimental ext/events GORM stores (sqlite + inmemory; no Docker required)
	@bash experimental/scripts/test-events-stores-gorm.sh

test-experimental-events-stores-gorm-pg: ## Run experimental ext/events GORM stores against a real Postgres container (Docker)
	$(MAKE) -C experimental test-events-stores-gorm-pg

test-experimental-events-stores-redis: ## Run experimental ext/events Redis pubsub Emitter (miniredis; no Docker required)
	@bash experimental/scripts/test-events-stores-redis.sh

test-experimental-events-stores-redis-real: ## Run experimental ext/events Redis pubsub Emitter against a real Redis container (Docker)
	$(MAKE) -C experimental test-events-stores-redis-real

test-experimental-events-discord: ## Run experimental events Discord example tests
	@bash experimental/scripts/test-events-discord.sh

test-experimental-events-telegram: ## Run experimental events Telegram example tests
	@bash experimental/scripts/test-events-telegram.sh

test-experimental-rooms: ## Run experimental ext/rooms room bridge tests
	@bash experimental/scripts/test-rooms.sh

test-experimental-rooms-massrelay: ## Run the room bridge over a real massrelay relay (embedded and WebSocket)
	@bash experimental/scripts/test-rooms-massrelay.sh

test-experimental-roomsevents: ## Run the room bridge's events and the stdio channel front end (integrations/roomsevents)
	@bash experimental/scripts/test-roomsevents.sh

test-experimental-rooms-ts: ## Run the TypeScript page client against the Go room bridge on a real relay (needs pnpm)
	@bash experimental/scripts/test-rooms-ts.sh

test-apps-playwright: ## Run ext-apps Playwright tests against testserver (needs Node.js + Playwright). EXAMPLE=<name> picks a fixture.
	uv run scripts/apps_playwright_test.py

test-apps-playwright-docker: ## Same as test-apps-playwright but inside upstream's playwright Docker image — CI-identical baselines
	uv run scripts/apps_playwright_test.py --docker

test-apps-playwright-all: ## Sweep every registered compat fixture sequentially. Exits non-zero if any fail.
	uv run scripts/apps_playwright_test.py --all

test-apps-playwright-docker-all: ## --all + --docker. The canonical visual gate across all 21 compat fixtures.
	uv run scripts/apps_playwright_test.py --docker --all

refresh-visual-gallery: ## Regenerate the side-by-side baselines gallery (mcpkit vs upstream PNGs with bordered-box diff regions). Manual; run after a successful docker-all + commit the regenerated artifacts.
	uv run scripts/apps_visual_gallery.py
	@echo "Gallery refreshed. Commit docs/site/content/conformance/apps/visual-gallery/ + docs/site/static/conformance/apps/visual-gallery/."

release-audit-apps: ## Release-time apps/compat audit umbrella — fully end-to-end: refresh ext-apps clone → docker-all (parity + visual gate) → regenerate gallery → commit + push the gallery → ghdeploy. Single command for "release-time, just do everything."
	@bash scripts/release-audit-apps.sh

demo-app: ## Browse a compat fixture interactively. Default: mcpkit-Go server + basic-host (no LLM needed). basic-host runs on :8080; open it manually (or pass OPEN=1 to auto-open). Override with RENDERER=mcpjam for wire inspection. Usage: make demo-app EXAMPLE=<name>.
	EXAMPLE=$(EXAMPLE) SERVER=$${SERVER:-go} RENDERER=$${RENDERER:-basic-host} OPEN=$(OPEN) uv run scripts/apps_demo.py

demo-upstream: ## Browse the upstream TS reference server instead of the Go fixture. Same axes as demo-app. Use this for SKIP examples (lazy-auth-server, video-resource-server, qr-server, say-server) that have no Go drop-in. Usage: make demo-upstream EXAMPLE=<name>.
	EXAMPLE=$(EXAMPLE) SERVER=upstream RENDERER=$${RENDERER:-basic-host} OPEN=$(OPEN) uv run scripts/apps_demo.py

testkcl: ## Run Keycloak auth interop tests (requires Docker, run upkcl first)
	cd tests/keycloak && go test ./... -count=1 -timeout 120s -v

REPORT_DIR := tests/reports

testall: ## Run ALL tests (starts Keycloak if needed) + per-stage HTML reports
	@REPORT_DIR=$(REPORT_DIR) bash scripts/testall.sh

testkcl-auto: ## Start Keycloak if needed, run interop tests, stop after
	@bash scripts/testkcl-auto.sh

test-report: ## Generate HTML report with per-stage collapsible logs
	@REPORT_DIR=$(REPORT_DIR) bash scripts/test-report.sh "$(STAGES)"

# =============================================================================
# Keycloak (for interop tests)
# =============================================================================

KC_IMAGE ?= quay.io/keycloak/keycloak:26.0
KC_PORT ?= 8180
KC_CONTAINER ?= mcpkit-keycloak
KC_REALM ?= mcpkit-test

upkcl: ## Start Keycloak container for interop tests (skips if already healthy)
	@bash scripts/keycloak-up.sh

downkcl: ## Stop Keycloak container
	docker rm -f $(KC_CONTAINER) 2>/dev/null || true

kcllogs: ## View Keycloak container logs
	docker logs -f $(KC_CONTAINER)

vet: ## Run go vet
	go vet ./...

lint: ## Run staticcheck (install: go install honnef.co/go/tools/cmd/staticcheck@latest)
	staticcheck ./...

# =============================================================================
# Security audit
# =============================================================================

# `govulncheck ./...` is module-scoped and does NOT descend into nested modules,
# so the root scan alone left every published sub-module unscanned. Mirrors the
# `just vulncheck` recipe; examples stay out of scope.
vulncheck: ## Check dependencies for known vulnerabilities (root + published sub-modules)
	@./scripts/vulncheck-all.sh

seccheck: ## Run gosec security scanner (install: go install github.com/securego/gosec/v2/cmd/gosec@latest)
	gosec -quiet -severity=medium ./...

secrets: ## Scan for accidentally committed secrets (install: go install github.com/gitleaks/gitleaks/v8@latest)
	gitleaks detect --source . --config .gitleaks.toml -v

verify-submodule-deps: ## Verify sub-module go.mod files reference a real root version (not v0.0.0)
	@bash scripts/verify-submodule-deps.sh

verify-submodule-deps-resolve: ## Same, plus confirm every pinned version exists in the module proxy (network)
	@bash scripts/verify-submodule-deps.sh --resolve

audit: vulncheck verify-submodule-deps ## Full security audit: dependency vulns + code patterns + secrets
	@echo ""
	@echo "=== gosec (informational) ==="
	@gosec -quiet -severity=high ./... || true
	@echo ""
	@echo "=== gitleaks ==="
	@bash scripts/audit-gitleaks.sh
	@echo ""
	@echo "=== Race detection ==="
	go test -race ./... -count=1 -timeout 60s
	@echo ""
	@echo "=== Audit complete ==="

# =============================================================================
# CI (what GitHub Actions runs)
# =============================================================================

# Each job in .github/workflows/test.yml sets up tools and runs one ci-<group>, named after the
# job. make ci runs every group (scripts/ci.sh, panyam/ci-actions local-ci).
CI_GROUPS := test test-auth examples-build examples-test tagged-modules release-rehearsal test-ui \
	test-events test-rooms test-agents apps-any-frontend rooms-aipage web-examples \
	conformance-report apps-compat-report

ci: ## Run every CI group, the same commands GitHub's Test workflow runs
	@bash scripts/ci.sh all

$(addprefix ci-,$(CI_GROUPS)): ## Run one CI group (scripts/ci.sh)
	@bash scripts/ci.sh $(@:ci-%=%)

ci-full: test-race vet lint audit ## Full CI: race detection, vet, lint, security audit

# =============================================================================
# Development
# =============================================================================

serve: ## Start test server (SSE transport, default)
	go run ./cmd/testserver

serve-streamable: ## Start test server (Streamable HTTP transport)
	STREAMABLE=1 go run ./cmd/testserver

serve-both: ## Start test server (both transports)
	BOTH=1 go run ./cmd/testserver

tidy: ## Run go mod tidy on root module only
	go mod tidy

# All sub-modules with their own go.mod (root excluded — handled separately).
# Dynamically discovered so new examples / sub-packages are picked up
# automatically by tidy-all. bump-root iterates the same list but skips
# modules that don't `require` the root (see its guard below).
SUB_MODS_ALL := $(shell find . -name go.mod -not -path '*/node_modules/*' -not -path './go.mod' | sed 's|^\./||;s|/go.mod$$||' | sort)

tidy-all: ## Run go mod tidy across root + every sub-module
	@./scripts/tidy-all.sh

bump-root: ## Update sub-modules to require a specific root version (usage: make bump-root V=v0.1.22)
	@V="$(V)" MAKE="$(MAKE)" ./scripts/bump-root.sh

# =============================================================================
# Docs site (issue 508 — GitHub Pages)
# =============================================================================

collect-walkthroughs: ## Manually mirror every examples/.../bundle/ (with a sibling walkthrough.trace.json) into docs/site/dist/docs/walkthroughs/<example-path>/. Normally runs automatically as a tail step of docs/site/Makefile's `build`.
	uv run scripts/collect_walkthroughs.py

ghbuild: ## Build docs/site/ into docs/site/dist/docs (mirrors what CI ships to gh-pages). Includes walkthrough bundles via the build tail.
	@bash docs/site/scripts/build.sh

ghserve: ## Run the docs site dev server on :8085 with live rebuild
	$(MAKE) -C docs/site run

ghdeploy: ## Build + force-push docs/site/dist/docs to the gh-pages branch (one-shot manual deploy)
	@bash docs/site/scripts/gh-pages.sh

# =============================================================================
# Release
# =============================================================================

tag: ## Tag root + all sub-modules (usage: make tag V=v0.0.11)
	@V="$(V)" ./scripts/tag-all.sh

# The push order is load-bearing (#1391, #1488); scripts/tag-push.sh says why.
tag-push: ## Tag and push in one step (usage: make tag-push V=v0.0.11)
	@$(MAKE) tag V=$(V)
	@V="$(V)" ./scripts/tag-push.sh

# devci runs this after a green run on main, in a worktree detached at that commit. It tags
# the next patch version without a GitHub release; `dagbump publish` makes the release later.
# The flags are in dagbump's README, "Staged releases".
tag-next:
	go run github.com/panyam/devloop/cmd/dagbump@v0.8.4 release --next-patch --no-github-release --allow-lagging --branch $(LOCAL_CI_BRANCH)

# ---------------------------------------------------------------------------
# Agent SDK release (STAGED, not part of a protocol release, not run today)
#

# =============================================================================
# Setup
# =============================================================================

setup-tools: ## Install development tools
	@./scripts/setup-tools.sh

setup-hooks: hooks ## Install git hooks (local-ci's pre-push runs make prepush; pre-commit rejects compiled binaries)
	@./scripts/setup-hooks.sh

hooks: ## Install local-ci's pre-push hook, which runs make prepush, or make ci when the repo's CI_MODE is local
	scripts/local-ci install-hook

prepush: ## What the pre-push hook runs while CI runs on GitHub: sub-module go.mod checks and the core module tests
	@bash scripts/pre-push-hook.sh

check-no-binaries: ## CI gate — fail if any tracked file is a compiled executable
	@./scripts/check-no-binaries.sh

check-ext-isolation: ## CI gate — fail if one extension module requires another (C4)
	@./scripts/check-ext-isolation.sh

check-recipe-complexity: ## CI gate — fail if a Makefile/justfile recipe holds a shell script instead of calling one (C8)
	@./scripts/check_recipe_complexity.py --selftest
	@./scripts/check_recipe_complexity.py

# The release-workflow checker imports PyYAML. uv installs it from
# pyproject.toml; CI's test job has no uv step, and its runner's python3
# already ships PyYAML, so fall back to that.
RELEASE_WF_PY := $(if $(shell command -v uv 2>/dev/null),uv run,python3)

check-release-workflows: ## Release step — fail if a tag-triggered workflow never ran for V (usage: make check-release-workflows V=v0.6.0)
	@$(RELEASE_WF_PY) scripts/check_release_workflows.py --selftest
	@$(RELEASE_WF_PY) scripts/check_release_workflows.py $(V)

release-publish: ## Release step — wait for the tag's workflows, check every command installs, then create the GitHub Release (usage: make release-publish V=v0.8.21) (#1414)
	@RELEASE_WF_PY="$(RELEASE_WF_PY)" bash scripts/release-publish.sh $(V)

check-install: ## Release step — go install every command the tagged modules ship, at V, from an empty module (usage: make check-install V=v0.8.8)
	@bash scripts/check-install.sh $(V)

rehearse-release: ## CI gate — clone, bump, tag (replaces stripped) and go install every command at a fake version, publishing nothing (#1488)
	@bash scripts/release-replaces_selftest.sh
	@bash scripts/release-rehearsal.sh

check-release-workflows-selftest: ## CI gate — exercise the release-workflow checker without touching the network
	@$(RELEASE_WF_PY) scripts/check_release_workflows.py --selftest
	@$(RELEASE_WF_PY) scripts/check_release_workflows.py --check-restore
	@bash scripts/release-publish_selftest.sh

check-conf-fixture-guards: ## CI gate — self-test the conformance fixture guards (held port, dead fixture, stale suite checkout) in conformance/scripts/_common.sh
	@bash conformance/scripts/_common_selftest.sh

check-rooms-ts-version: ## CI gate — @panyam/mcpkit-rooms's version matches the rooms module's mcpkit pin (bump-root sets both), plus the script's self-test
	@bash scripts/rooms-ts-version.sh check
	@bash scripts/rooms-ts-version_selftest.sh

check-kcl-guards: ## CI gate — self-test the Keycloak suite's guards (held port refused, KEYCLOAK_REQUIRED fails instead of skipping)
	@bash scripts/testkcl-guards_selftest.sh

bump-pins-selftest: ## CI gate — bump-root repoints root and tagged-sibling pins, and leaves untagged examples' sibling pins alone
	@bash scripts/bump-pins-selftest.sh

setup: setup-tools setup-hooks ## Full development setup

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-18s\033[0m %s\n", $$1, $$2}'

.PHONY: build test test-wasm test-web-examples test-examples lgtm test-race test-v cover cover-html cover-func cover-all test-auth test-ui test-skills test-mcpskills build-mcpskills test-mcpskills-walkthrough test-protogen test-e2e test-experimental test-apps-playwright test-apps-playwright-docker test-apps-playwright-all test-apps-playwright-docker-all refresh-visual-gallery release-audit-apps demo-app demo-upstream testkcl testkcl-auto testall test-report smoke smoke-wire verify-dual testconfall testconf testconfauth testconf-client testconf-tasks testconf-tasks-v2 testconf-mrtr testconf-file-inputs testconf-auth-server testconf-elicitation testconf-skills testconf-events testconf-events-client conf-events-setup conf-pending-setup testconf-agents conf-agents-setup testconf-groups conf-groups-setup conf-skills-setup exercise-aipage exercise-events exercise-web-examples exercise-wire exercise-disclosure exercise-server-card conf-events-remote testconf-stateless testconf-upstream-audit testconf-external-checker refresh-conformance check-conformance-stale check-local-suites-stale check-conf-fixture-guards check-kcl-guards check-rooms-ts-version check-snippets check-examples-build check-example-tests-listed check-dep-consistency check-tagged-modules check-tag-set check-dependabot-dirs update-dep-baseline dep-sweep check-auth-markers refresh-apps-compat-report check-apps-compat-stale vet lint vulncheck seccheck secrets verify-submodule-deps verify-submodule-deps-resolve audit ci $(addprefix ci-,$(CI_GROUPS)) ci-full serve serve-streamable serve-both tidy tidy-all bump-root collect-walkthroughs ghbuild ghserve ghdeploy tag tag-push tag-next check-install hooks prepush release-publish rehearse-release setup-tools setup-hooks setup upkcl downkcl kcllogs build-bridge help
.DEFAULT_GOAL := help
