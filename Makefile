# One command per check. `make check` runs everything CI runs.
# Analyzer versions are pinned in tools/go.mod (run via `go tool -modfile`).

GO        ?= go
TOOL      := $(GO) tool -modfile=tools/go.mod
PKGS      := ./...
COVER_MIN ?= 85
GO_IMAGE  ?= docker.io/library/golang:1.27.4
BIN       ?= bin/searxng
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
MAIN      ?= ./cmd/searxng
# Go files of this module (tools/ has none; testdata is skipped by gofmt/goimports via find).
GOFILES    = $(shell find . -name '*.go' -not -path './.git/*' -not -path '*/testdata/*')

.PHONY: help fmt lint vuln test race cover check build clean

help: ## List targets
	@grep -E '^[a-z]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-7s %s\n", $$1, $$2}'

fmt: ## Format code (gofmt + goimports)
	gofmt -w $(GOFILES)
	$(TOOL) goimports -w $(GOFILES)

lint: ## gofmt, goimports, go vet, staticcheck (fails on any finding)
	@out="$$(gofmt -l $(GOFILES))"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi
	@out="$$($(TOOL) goimports -l $(GOFILES))"; if [ -n "$$out" ]; then echo "goimports needed:"; echo "$$out"; exit 1; fi
	$(GO) vet $(PKGS)
	$(TOOL) staticcheck $(PKGS)

vuln: ## govulncheck (known vulnerabilities in code paths that ship)
	$(TOOL) govulncheck $(PKGS)

test: ## Unit and CLI tests
	$(GO) test $(PKGS)

race: ## Tests with the race detector (in a Go container when cgo is unavailable)
	@if [ "$$($(GO) env CGO_ENABLED)" = "1" ] && command -v "$$($(GO) env CC)" >/dev/null 2>&1; then \
		echo "$(GO) test -race $(PKGS)"; $(GO) test -race $(PKGS); \
	elif command -v podman >/dev/null 2>&1; then \
		echo "no cgo here: running go test -race in $(GO_IMAGE)"; \
		podman run --rm -v "$(CURDIR):/src:Z" -v go-mod-cache:/go/pkg/mod \
			-w /src -e GOTOOLCHAIN=local $(GO_IMAGE) go test -race $(PKGS); \
	else \
		echo "race: needs cgo (a C compiler) or podman"; exit 1; \
	fi

cover: ## Coverage of internal/ (counted across packages), fails under COVER_MIN percent
	$(GO) test -coverpkg=./internal/... -coverprofile=coverage.out $(PKGS)
	@total="$$($(GO) tool cover -func=coverage.out | awk '/^total:/ {sub("%","",$$3); print $$3}')"; \
	echo "coverage: $$total% (minimum $(COVER_MIN)%)"; \
	awk -v t="$$total" -v m="$(COVER_MIN)" 'BEGIN { exit (t+0 >= m+0) ? 0 : 1 }' || { echo "coverage below $(COVER_MIN)%"; exit 1; }

check: lint vuln test race cover ## Everything CI runs

build: ## Static binary in bin/
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-X main.version=$(VERSION)" -o $(BIN) $(MAIN)

clean: ## Remove build and coverage output
	rm -rf bin coverage.out
