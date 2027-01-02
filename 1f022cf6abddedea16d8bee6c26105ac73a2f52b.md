# ❌ make ci failed at 1f022cf6abdd

| | |
|-|-|
| Commit | [1f022cf6abdd](https://github.com/panyam/mcpkit/commit/1f022cf6abddedea16d8bee6c26105ac73a2f52b) |
| Branch | `main` |
| Machine | Srirams-MacBook-Pro |
| Finished | 2026-12-18 11:38 UTC |
| Took | 1194s |
| Summary | all: 47 steps, 2337 Go tests passed in 68 packages, FAILED: events-tests |

## Steps

| Step | Result | Details |
|-|-|-|
| check-workflows | pass | 0s |
| no-binaries | pass | 30s |
| ext-isolation | pass | 2s |
| recipe-complexity | pass | 1s |
| release-workflows-selftest | pass | 2s |
| conf-fixture-guards | pass | 3s |
| kcl-guards | pass | 7s |
| rooms-ts-version | pass | 1s |
| bump-pins-selftest | pass | 0s |
| unit-tests | pass | 20s |
| wasm-tests | pass | 2s |
| vet | pass | 0s |
| dep-consistency | pass | 0s |
| tag-set | pass | 1s |
| dependabot-dirs | pass | 0s |
| conformance-suite | pass | 5s |
| auth-tests | pass | 5s |
| e2e-tests | pass | 5s |
| examples-build | pass | 152s |
| example-tests-listed | pass | 1s |
| example-tests | pass | 53s |
| tagged-modules | pass | 62s |
| release-rehearsal | pass | 297s |
| ui-tests | pass | 5s |
| events-tests | FAIL | 17s. Log: /Users/sri/.cache/local-ci/serve/artifacts/panyam_mcpkit/853-1f022cf6abdd/events-tests.log |
| events-client-go-tests | pass | 30s |
| rooms-tests | pass | 45s |
| rooms-massrelay-tests | pass | 47s |
| roomsevents-tests | pass | 24s |
| rooms-ts-tests | pass | 71s |
| agents-tests | pass | 4s |
| agents-client-go-tests | pass | 8s |
| bridge-js-tests | pass | 33s |
| bridge-build-current | pass | 2s |
| any-frontend-go-tests | pass | 6s |
| any-frontend-views-current | pass | 3s |
| any-frontend-e2e | pass | 30s |
| lanternfall-go-tests | pass | 9s |
| lanternfall-web-current | pass | 5s |
| lanternfall-e2e | pass | 38s |
| web-examples | pass | 142s |
| uv-sync | pass | 0s |
| conformance-renderer-tests | pass | 2s |
| conformance-fresh | pass | 20s |
| snippets | pass | 1s |
| compat-renderer-tests | pass | 1s |
| compat-fresh | pass | 1s |

## Last 50 lines of the log

~~~~text
  --- FAIL: TestWebhookRetry_ElapsedCap (0.12s)
  FAIL
  FAIL	github.com/panyam/mcpkit/experimental/ext/events	11.558s
  FAIL
ci: events-client-go-tests start
ci: events-client-go-tests pass, 30s
ci: rooms-tests start
ci: rooms-tests pass, 45s
ci: rooms-massrelay-tests start
ci: rooms-massrelay-tests pass, 47s
ci: roomsevents-tests start
ci: roomsevents-tests pass, 24s
ci: rooms-ts-tests start
ci: rooms-ts-tests pass, 71s
ci: agents-tests start
ci: agents-tests pass, 4s
ci: agents-client-go-tests start
ci: agents-client-go-tests pass, 8s
ci: bridge-js-tests start
ci: bridge-js-tests pass, 33s
ci: bridge-build-current start
ci: bridge-build-current pass, 2s
ci: any-frontend-go-tests start
ci: any-frontend-go-tests pass, 6s
ci: any-frontend-views-current start
ci: any-frontend-views-current pass, 3s
ci: any-frontend-e2e start
ci: any-frontend-e2e pass, 30s
ci: lanternfall-go-tests start
ci: lanternfall-go-tests pass, 9s
ci: lanternfall-web-current start
ci: lanternfall-web-current pass, 5s
ci: lanternfall-e2e start
ci: lanternfall-e2e pass, 38s
ci: web-examples start
ci: web-examples pass, 142s
ci: uv-sync start
ci: uv-sync pass, 0s
ci: conformance-renderer-tests start
ci: conformance-renderer-tests pass, 2s
ci: conformance-fresh start
ci: conformance-fresh pass, 20s
ci: snippets start
ci: snippets pass, 1s
ci: compat-renderer-tests start
ci: compat-renderer-tests pass, 1s
ci: compat-fresh start
ci: compat-fresh pass, 1s
local-ci-summary: all: 47 steps, 2337 Go tests passed in 68 packages, FAILED: events-tests
make: *** [ci] Error 1
~~~~
