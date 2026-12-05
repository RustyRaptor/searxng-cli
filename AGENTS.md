# AGENTS.md: searxng-cli

Rules for every agent (and person) changing this repo. Design: `docs/requirements.md`, `docs/architecture.md`, `docs/implementation-plan.md`.

## Test-driven development (required)

Follow the Superpowers `test-driven-development` skill:

1. **RED:** write one test for one behaviour. Run it and confirm it fails *for the expected reason* (feature missing, not a typo or compile error elsewhere).
2. **GREEN:** write the minimal code that makes it pass. Run the **whole** suite (`make test`).
3. **REFACTOR:** only while green.

No production code without a failing test first; code written before its test is deleted, not adapted. A test that passes straight away is testing existing behaviour: rewrite it. Exceptions (configuration, generated files, docs) are listed in the PR.

## Before every commit

```sh
make check   # gofmt, goimports, go vet, staticcheck, govulncheck, tests, race, coverage >= 85 %
```

- `make fmt` fixes formatting. Never disable a staticcheck check without a comment in `staticcheck.conf` saying why.
- Tests use `httptest` servers and temp dirs only: no external network, no secrets.
- Tests and commits name the requirement IDs they cover (`// R-3`, `R-3: read --outline`).
- Tool versions are pinned in `tools/go.mod`; run them with `go tool -modfile=tools/go.mod <tool>`. Bump them on purpose, in their own commit.

## Workflow

One branch and PR per phase into `main` (Gitea `Emerging-Technology-Ventures/searxng-cli`). Each PR states the requirement IDs covered, the `make check` result, and anything skipped. GitHub (`upstream`) is the original project.
