# examples/Makefile — test orchestration for the examples tree.
#
# The repo Makefile delegates here via `make test-examples` (-> `make -C
# examples test`). Mirrors conformance/Makefile: one `test` umbrella plus
# per-example targets, each runnable directly from this directory.
#
# Every target here is infra-free (no Docker/live services) so `test` runs in
# CI as-is. Examples that need containers or credentials to exercise fully
# (auth/keycloak, whole-enchilada stacks) are covered by their own suites, not
# this umbrella.
#
# The events/discord and events/telegram example tests moved here from
# experimental/Makefile (they test example apps, not the experimental library);
# experimental/Makefile keeps the old target names as aliases so testall and CI
# scripts keep working.

EXAMPLES_DIR := $(abspath $(dir $(lastword $(MAKEFILE_LIST))))

.PHONY: test help \
  test-skills \
  test-common test-otel-stdout test-protogen \
  test-events-kitchen-sink test-events-discord test-events-telegram \
  test-whole-enchilada-event-server test-whole-enchilada-gen-compose \
  test-agents-discovery test-disclosure test-getting-started

test: test-skills \
      test-common test-otel-stdout test-protogen \
      test-events-kitchen-sink test-events-discord test-events-telegram \
      test-whole-enchilada-event-server test-whole-enchilada-gen-compose \
      test-agents-discovery test-disclosure test-getting-started ## Run every infra-free example test



test-skills: ## skills (SEP-2640 security harness)
	cd $(EXAMPLES_DIR)/skills && go test ./... -count=1 -timeout 60s

test-common: ## common (shared example helpers + otel setup)
	cd $(EXAMPLES_DIR)/common && go test ./... -count=1 -timeout 60s

test-otel-stdout: ## otel/stdout smoke
	cd $(EXAMPLES_DIR)/otel/stdout && go test ./... -count=1 -timeout 60s

test-protogen: ## protogen/bookservice
	cd $(EXAMPLES_DIR)/protogen/bookservice && go test ./... -count=1 -timeout 60s

test-disclosure: ## disclosure (200-tool fixture, plain-client checks on both wires)
	cd $(EXAMPLES_DIR)/disclosure && go test ./... -count=1 -timeout 60s

test-getting-started: ## getting-started (Get Started scenario on each wire, natively and under js/wasm)
	cd $(EXAMPLES_DIR)/getting-started && go test ./... -count=1 -timeout 60s
	@bash $(EXAMPLES_DIR)/../scripts/go-test-wasm.sh $(EXAMPLES_DIR)/getting-started -timeout 120s ./server

test-agents-discovery: ## agents/discovery (walkthrough claims, both wires)
	cd $(EXAMPLES_DIR)/agents/discovery && go test ./... -count=1 -timeout 60s

test-events-kitchen-sink: ## events/kitchen-sink
	cd $(EXAMPLES_DIR)/events/kitchen-sink && go test ./... -count=1 -timeout 60s

test-whole-enchilada-event-server: ## whole-enchilada/events/event-server
	cd $(EXAMPLES_DIR)/whole-enchilada/events/event-server && go test ./... -count=1 -timeout 60s

test-whole-enchilada-gen-compose: ## whole-enchilada/events/tools/gen-compose
	cd $(EXAMPLES_DIR)/whole-enchilada/events/tools/gen-compose && go test ./... -count=1 -timeout 60s

test-events-discord: ## events/discord (runner-agnostic script, shared with the justfile)
	@bash $(EXAMPLES_DIR)/../experimental/scripts/test-events-discord.sh

test-events-telegram: ## events/telegram
	@bash $(EXAMPLES_DIR)/../experimental/scripts/test-events-telegram.sh

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-34s\033[0m %s\n", $$1, $$2}'

# The shared local Grafana stack (goapplib's grafana/otel-lgtm) and mcpkit's dashboards (#1775).
# Not part of `test`: these need Docker.
.PHONY: lgtm lgtm-up lgtm-down lgtm-status lgtm-network
lgtm: ## Start the shared Grafana stack if needed, and load the mcpkit dashboards into its folder mcpkit
	@bash $(EXAMPLES_DIR)/../scripts/lgtm.sh dashboards
lgtm-up: ## Start the shared Grafana stack (Grafana :3000, OTLP :4317 gRPC, :4318 HTTP)
	@bash $(EXAMPLES_DIR)/../scripts/lgtm.sh up
lgtm-down: ## Stop the shared Grafana stack; its data stays in its volume
	@bash $(EXAMPLES_DIR)/../scripts/lgtm.sh down
lgtm-status: ## Say whether the shared Grafana stack is running, and its URLs
	@bash $(EXAMPLES_DIR)/../scripts/lgtm.sh status
lgtm-network: ## Put the stack on the mcpkit network as mcpkit-otel-collector, for compose examples
	@bash $(EXAMPLES_DIR)/../scripts/lgtm.sh network
