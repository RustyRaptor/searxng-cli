# Requirements traceability

`internal/trace` (`make test`) checks that every requirement ID in [requirements.md](requirements.md) is either named by a test (`// R-3`) or listed below with a manual check. Find a requirement's tests with `grep -rn 'R-3' internal/`.

## Requirements verified by a manual or structural check

| ID | Requirement | How it is checked |
|---|---|---|
| N-1 | Static binary built from `./cmd/searxng` | `make build && file bin/searxng` reports "statically linked"; `CGO_ENABLED=0` is set in the Makefile `build` target and in the agent-config install script. |
| N-5 | Standard library first; each new module justified | PR review: `go.mod` lists 4 direct dependencies (readability, x/net, ledongthuc/pdf, toon-go), each justified in its PR (#4 baseline, #6 PDF, #9 TOON). `govulncheck` runs in `make check`. |
| Q-1 | Test-driven development | Each PR lists its tests and states where a test passed straight away (characterisation guards) and how a real RED was obtained. |
| Q-2 | Tests use `httptest` and temp dirs only | Review: no test reads a network address other than `127.0.0.1` from `httptest` (or a closed local port); `internal/cli/main_test.go` isolates `SEARXNG_*` and the cache directory. |
| Q-3 | `make check` before every merge, also in CI | `make check` output in each PR; `.gitea/workflows/ci.yml` runs it once a runner with label `etv-go` exists. |
| Q-4 | Analyzer versions pinned | `tools/go.mod` pins staticcheck, goimports and govulncheck; `make` runs them with `go tool -modfile=tools/go.mod`. |
