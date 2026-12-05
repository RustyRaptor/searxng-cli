# searxng-cli: System Architecture

Status: **approved** 2026-12-05 (with TOON output added). Requirements: [requirements.md](requirements.md). Plan: [implementation-plan.md](implementation-plan.md).

## 1. Current state (upstream commit 6f86145)

| Aspect | Today |
|---|---|
| Code | One package `main`: `main.go` (~330 lines) + `main_test.go` (9 tests, 85.7 % coverage) |
| Entry point | `Run(args, stdout, stderr) int`: no globals, so tests call the CLI in-process |
| Commands | `search` (SearXNG JSON API) and `read` (fetch + Readability → text) |
| Dependencies | `codeberg.org/readeck/go-readability/v2`, `golang.org/x/net/html` |
| Safety | HTTP(S) only, credential URLs rejected, 30 s timeout, 10 redirects, 8 MB limit, private atomic `--output`, errors without bodies |
| Process | TDD (Superpowers workflow), `go test`, `go vet`, `gofmt` documented in README; podman build recipe |
| Not present | CI, pinned analyzers, `goimports`, `staticcheck`, `govulncheck`, Makefile, `cmd/` layout |

Baseline run of the analyzers on 2026-12-04:

| Tool | Result |
|---|---|
| `gofmt -l`, `goimports -l` (x/tools v0.53.0) | clean |
| `go vet` | clean |
| `staticcheck` 2026.2.2 (honnef.co/go/tools v0.8.2) | clean |
| `govulncheck` (x/vuln v1.10.0) | **1 finding**: GO-2026-6859 in `net/http`, reachable via `fetch`; fixed in go1.27.4 |
| `go test -race` | not run: needs cgo (no gcc on the dev VM); planned in a container |

## 2. Target structure

```
searxng-cli/
├── cmd/searxng/main.go         # os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
├── internal/
│   ├── cli/       # argument parsing, commands, exit codes, wiring (black-box tests live here)
│   ├── searx/     # SearXNG client: query building, multi-page fetch, merge + dedupe, /config, doctor checks
│   ├── fetch/     # safe HTTP GET: URL policy, limits, redirects → body, content type, final URL
│   ├── extract/   # content-type dispatch: HTML → Markdown, text, JSON, PDF → Document
│   ├── doc/       # Document model: Markdown text, heading index, sections, offsets, truncation
│   ├── cache/     # opt-in file cache: keys, TTL, size cap, atomic private writes
│   └── output/    # JSON (compact/pretty), TOON and lines encoders, private --output writer
├── skills/searxng/SKILL.md
├── tools/go.mod               # pinned analyzer versions (separate module)
├── Makefile                   # one command per check; `make check` = everything CI runs
├── .gitea/workflows/ci.yml
├── docs/                      # requirements, architecture, implementation plan, Go standard
└── AGENTS.md / CLAUDE.md      # agent rules for this repo (TDD + make check)
```

Dependencies point one way only: `cli` → `searx`, `fetch`, `extract`, `doc`, `cache`, `output`; `searx` and `extract` → `fetch`/`doc`; nothing imports `cli`.

```mermaid
flowchart LR
  main["cmd/searxng"] --> cli
  cli --> searx
  cli --> extract
  cli --> cache
  cli --> output
  searx --> fetch
  extract --> fetch
  extract --> doc
  cli --> doc
```

`internal/` keeps the packages private: the product is the CLI, not a library, so the internals can change without breaking anyone.

## 3. Key flows

### 3.1 Search

```mermaid
sequenceDiagram
  participant A as Agent
  participant C as cli
  participant K as cache (opt-in)
  participant S as searx
  participant X as SearXNG
  A->>C: search "q" --pages 2 --fields title,url
  C->>K: lookup(key) if --cache
  K-->>C: miss
  C->>S: Search(params)
  par page 1 and page 2
    S->>X: GET /search?format=json&pageno=1
    S->>X: GET /search?format=json&pageno=2
  end
  S-->>C: merged, deduped results + engine_errors + failed_pages
  C->>K: store (only if no failures)
  C-->>A: compact JSON / TOON / lines, only the requested fields
```

- Merge keeps page order; dedupe uses the normalized URL (S-4) and unions `engines`.
- `--limit` applies after merge/dedupe.
- `--fields` is applied in `output`, after caching, so one cached search can serve a titles-only scan and a full view.

### 3.2 Read with progressive disclosure

```mermaid
flowchart TD
  F["fetch: GET url → body, content-type, final URL"] --> T{content type}
  T -->|html| H["Readability → article node (fallback: main / all articles / body) → Markdown"]
  T -->|text/*| P["text as is"]
  T -->|json| J["pretty JSON"]
  T -->|pdf + %PDF-| D["PDF text (bounded)"]
  T -->|other| E["error: unsupported content type"]
  H & P & J & D --> M["doc.Document: text, headings[], metadata"]
  M --> V{view}
  V -->|--outline| O["headings only"]
  V -->|--section X| S["one section"]
  V -->|--offset N --max-chars M| W["window + next_offset"]
```

The `doc.Document` is the single model for every content type: Markdown text plus a heading index (`level`, `text`, `offset`, `length`). The three views are pure functions over it, so they are easy to test and the cache stores the document once.

Typical agent sequence (each step is a separate, small output):

1. `searxng search "q" --fields title,url --format toon` → pick 2–3 URLs
2. `searxng read URL --outline` → ~20 lines of headings
3. `searxng read URL --section "Installation"` → just that part (cached if `--cache`)
4. `searxng read URL --offset 12000` → continue only if needed

### 3.3 Cache (disabled by default)

| Aspect | Design |
|---|---|
| Enable | `--cache` or `SEARXNG_CACHE=1`; `--no-cache` wins |
| Location | `$XDG_CACHE_HOME/searxng-cli/` (else `~/.cache/searxng-cli/`), dir 0700, files 0600 |
| Entry | one JSON file per key: `{stored_at, ttl, kind, payload}`; written temp + rename |
| Key | SHA-256 over command, instance URL, upstream-relevant parameters (not view/format flags) |
| Expiry | `--cache-ttl` (default 1h, max 7 days), checked on read; expired = miss, and deleted |
| Size cap | 100 MB default; after a write, oldest entries are removed until under the cap |
| Not cached | errors, `engine_errors` not empty, partial page failures |
| Labelling | `cache.hit` + `cache.stored_at` in output |

## 4. Output formats

| Format | Use | Shape |
|---|---|---|
| JSON (default, compact) | agents, `jq` | one line; `--pretty` indents |
| `--format toon` | agents: fewest tokens while staying structured | TOON spec v4.4 via `github.com/toon-format/toon-go` v1.0.1. Example (real toon-go output): `query: rust async` / `engine_errors: []` / `results[2]{title,url,engines,score,publishedDate}:` then one indented, comma-separated row per result, e.g. `Tokio docs,"https://tokio.rs/",duckduckgo,1,null` |
| `--format lines` | cheapest for agents to read | header `# query page results engine_errors [cached]`, then `n⇥title⇥url⇥engines=… score=… date=…` and an indented snippet line |
| `--output FILE` | large results | any format, private atomic file; stdout shows only the path |

All encoders take the same view model, built once in `output` after `--fields` and `--detail` are applied. The TOON encoder makes two changes so the result list always gets TOON's tabular form (O-5): every row carries every selected key (a missing value becomes `null`), and `engines` is joined into one space-separated string. Without them, one result without `publishedDate` or with an `engines` array would make the encoder fall back to the longer list form. Tests decode the TOON output again with `toon-go` (strict mode) and compare it with the JSON document, so the formats cannot drift apart. The default format comes from `--format`, else `SEARXNG_FORMAT`, else JSON (O-6). Errors are always JSON on stderr.

## 5. Development toolchain architecture

| Layer | Choice | Why |
|---|---|---|
| Go version | `go.mod`: `go 1.27.0` + `toolchain go1.27.4` | the `go` command downloads the fixed toolchain automatically |
| Analyzer pins | `tools/go.mod` with `tool` directives for `staticcheck`, `goimports`, `govulncheck`; run as `go tool -modfile=tools/go.mod <tool>` | versions pinned in git, no global installs, and the tools' dependencies stay out of the product's `go.mod` (so `govulncheck` reports only what ships) |
| Task runner | `Makefile` (`fmt`, `lint`, `vuln`, `test`, `race`, `cover`, `check`, `build`) | present on every Linux box; one name per check for people, agents and CI |
| Race tests | `make race` runs `go test -race` in `docker.io/library/golang:1.27.4` via podman when cgo isn't available locally | `-race` needs cgo; keeps the dev VM unchanged |
| CI | `.gitea/workflows/ci.yml` runs `make check` in the Go container | same command as locally; needs a runner (decision D5) |
| Agents | `AGENTS.md` (+ `CLAUDE.md` importing it): TDD rules, `make check` before commit | same rules for every agent and person |

```mermaid
flowchart LR
  dev["person / agent"] -->|make check| L["gofmt · goimports · vet · staticcheck · govulncheck · test · race · cover ≥85%"]
  push["git push / PR"] --> CI["Gitea Actions: make check"]
  L --> ok{"all green?"}
  CI --> ok
  ok -->|yes| merge["merge to main"]
```

## 6. Testing architecture

| Level | Where | How |
|---|---|---|
| Unit | each `internal/*` package | table tests; HTML/PDF fixtures in `testdata/` |
| CLI (black box) | `internal/cli` | `Run(args, out, errOut)` against `httptest` servers that imitate SearXNG and web pages (as today) |
| Cache | `internal/cache` | temp dirs, injected clock (`now func() time.Time`) for TTL tests |
| Race | all packages | `make race` |
| Traceability | test names / comments | each requirement ID in at least one test (Q-5) |

No test touches the network or real SearXNG. A manual smoke test against the ETV instance is in the release checklist.

## 7. Security considerations

- Page text and snippets are untrusted; the skill says so, and the CLI never runs or follows anything in them.
- The reader can reach local network addresses (it is a local tool, not a server). This stays documented, unchanged.
- PDF parsing runs on untrusted input: bounded by body size, page count and a time limit; a parser panic is recovered and reported as an error.
- Cache: private permissions, no symlink following, atomic writes; nothing from the cache is trusted beyond JSON decoding.
- Supply chain: two new modules (PDF; TOON `toon-go`, MIT, no dependencies of its own); all versions pinned in `go.sum`; `govulncheck` in every `make check`.
