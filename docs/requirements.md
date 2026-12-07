# searxng-cli: System Requirements

Status: **approved** 2026-12-05 (decisions D1–D8 as recommended; TOON output added as O-5/O-6). Companion documents: [architecture.md](architecture.md), [implementation-plan.md](implementation-plan.md).

## 1. Purpose

`searxng` is a single-binary CLI that lets coding agents (and people) search a SearXNG instance and read web pages. The two things that matter most:

1. **Progressive context disclosure:** the agent pulls in only what it needs, a little at a time (titles → snippets → page outline → one section), instead of whole result lists or whole pages.
2. **Accurate, citable results:** every result and page carries the facts needed to judge and cite it (final URL, title, date, which engines found it, partial failures), and nothing is silently stale.

This fork (`Emerging-Technology-Ventures/searxng-cli`, upstream `github.com/RustyRaptor/searxng-cli`) adds the features identified when comparing it with `ihor-sokoliuk/mcp-searxng` and `unbraind/searxng-cli`, and makes it the reference project for ETV's Go standard.

## 2. Scope

**In scope:** search features, page reading features, output formats, an opt-in persistent cache, an instance health check, the development toolchain (TDD + static analysis), CI, a Gitea template repo and a Go development standard.

**Out of scope:** an MCP server front-end; JavaScript rendering or browser automation; OCR; anti-bot solvers (FlareSolverr etc.); merging different-language copies of the same page (only identical URLs after normalization are merged); interactive setup wizards, history or bookmarks.

## 3. Functional requirements

IDs are referenced by tests and commits. **Must** = this release; **Should** = this release unless it slips; **Could** = later.

### 3.1 Search (`searxng search`)

| ID | Requirement | Priority |
|---|---|---|
| S-1 | Each result keeps `title`, `url`, `content`, `publishedDate` (as today) **plus** `engines` (list), `score` and `category` when SearXNG supplies them. | Must |
| S-2 | `--categories LIST` and `--engines LIST` pass through to SearXNG (e.g. `science`, `it`, `news`; `google,bing`). | Must |
| S-3 | `--pages N` (1–5) fetches N consecutive result pages starting at `--page`, merges them in page order and removes duplicate URLs before applying `--limit`. Partial page failures are reported, not fatal; if all pages fail, the command fails. | Must |
| S-4 | Duplicate detection uses a normalized URL: lowercase scheme and host, no fragment, no default port, trailing `/` removed, tracking parameters (`utm_*`, `fbclid`, `gclid`) removed. The first occurrence is kept and gets the union of `engines`. | Must |
| S-5 | `--detail full` adds SearXNG's `answers`, `infoboxes` (title, content, urls only), `suggestions`, `corrections` and `number_of_results`. Default `--detail compact` omits them. | Must |
| S-6 | `--fields LIST` limits each result to the named fields (e.g. `title,url`), for a cheap first scan. | Must |
| S-7 | `engine_errors` (SearXNG `unresponsive_engines`) is always present, as today. | Must (existing) |
| S-8 | `--time-range` also accepts `week`. | Should |

### 3.2 Reading (`searxng read`)

| ID | Requirement | Priority |
|---|---|---|
| R-1 | Output includes `url` = **final URL after redirects**, `requested_url`, `title`, `byline`, `site_name`, `published` / `modified` (RFC 3339, when known), `canonical_url` (from `<link rel=canonical>`), `content_type`, `chars_total`. | Must |
| R-2 | HTML is rendered as Markdown that keeps structure: headings as `#`..`######`, list items as `- ` / `1. `, links as `[text](absolute-url)`, tables as Markdown tables, code blocks fenced. | Must |
| R-3 | `--outline` returns only the heading list: index, level, text, character offset and length of each section. No body text. | Must |
| R-4 | `--section X` returns one section (from its heading to the next heading of the same or higher level). `X` is an outline index or a case-insensitive heading text match; an ambiguous or missing match is an error listing the candidates. | Must |
| R-5 | `--offset N` starts output at character N (Unicode code points). When output is truncated, `next_offset` gives the value for the next call. | Must |
| R-6 | Content types: HTML/XHTML → Markdown; `text/*` (plain, markdown, csv, xml, yaml) → as text; JSON → pretty-printed; **PDF → extracted text** (no OCR); anything else (images, archives, octet-stream, media) → error `unsupported content type <type>`, **never raw bytes**. A body declared as PDF must start with `%PDF-`. | Must |
| R-7 | When article extraction fails, the fallback uses the `<main>` element, or the `<article>` elements (all of them, not only the first), or the cleaned `<body>`. | Must |
| R-8 | PDF limits: input ≤ 8 MB (existing body limit), at most 500 pages; scanned/image-only or encrypted PDFs give a clear error. | Must |

### 3.3 Output

| ID | Requirement | Priority |
|---|---|---|
| O-1 | Default output is **compact** single-line JSON; `--pretty` gives the current indented form. | Must |
| O-2 | `--format lines` gives a token-light text format: one header line, then per result one line `n<TAB>title<TAB>url<TAB>meta` and an indented snippet line. For `read`, the Markdown text with a short header. | Must |
| O-3 | `--output FILE` keeps today's guarantees (atomic, mode 0600, no symlinks) for every format. | Must (existing) |
| O-4 | Errors stay JSON on stderr with exit 1. `--strict` makes an empty result list exit **2**. Default behaviour for empty results is unchanged (exit 0). | Must |
| O-5 | `--format toon` writes [TOON](https://github.com/toon-format/spec) (Token-Oriented Object Notation, spec **v4.4**) for `search`, `read`, `read --outline`, `doctor`, `engines` and `cache status`. It encodes the same data as the JSON output (decoding it gives the JSON document back, apart from the two rules below). So the agent reads the field names once instead of on every result, search results and outlines **always use TOON's tabular form** (`results[N]{title,url,…}:` then one row per result): every row has the same keys, a missing value is `null`, and `engines` is one space-separated string (`"google bing"`). Works with `--fields`, `--output`, `--detail` and the cache label (C-5). | Must |
| O-6 | `SEARXNG_FORMAT` (`json`, `toon`, `lines`) sets the default format for the environment, e.g. `toon` for agents in `~/.claude/settings.json`; `--format` on the command line wins. Errors on stderr stay JSON whatever the format, so failures are parsed one way. | Should |

### 3.4 Persistent cache (opt-in)

| ID | Requirement | Priority |
|---|---|---|
| C-1 | **Disabled by default.** Enabled per call with `--cache`, or for the environment with `SEARXNG_CACHE=1`. `--no-cache` always wins. | Must |
| C-2 | Stores successful `search` and `read` results under `$XDG_CACHE_HOME/searxng-cli/` (fallback `~/.cache/searxng-cli/`), directory 0700, files 0600, written atomically. | Must |
| C-3 | Key = SHA-256 of command, instance URL and all parameters that change the upstream request. Output-only flags (`--format`, `--fields`, `--pretty`, `--section`, `--offset`, `--outline`) don't change the key, so reading another section of a cached page doesn't refetch it. | Must |
| C-4 | Entries expire after `--cache-ttl` (default **1h**, maximum 7 days). Expired entries are never returned. | Must |
| C-5 | Cached output is labelled: `"cache":{"hit":true,"stored_at":"<RFC 3339>"}` (JSON and TOON) or a header note (lines). | Must |
| C-6 | Results with engine failures, partial page failures or errors are **not** cached. | Must |
| C-7 | Size cap (default 100 MB); the oldest entries are removed when exceeded. `searxng cache status` and `searxng cache clear` manage it. | Must |

### 3.5 Instance health

| ID | Requirement | Priority |
|---|---|---|
| H-1 | `searxng doctor` checks: URL valid, instance reachable, JSON format enabled (detects the HTTP 403 case), `/config` readable (instance version, number of enabled engines, categories), and a test search with its `engine_errors`. Output is JSON with one entry per check and an overall `ok`. Exit 0 if all checks pass, 1 otherwise. | Must |
| H-2 | `searxng engines [--category C]` lists enabled engines and categories from `/config`, so agents can choose `--engines` / `--categories` values. | Should |

### 3.6 Agent skill

| ID | Requirement | Priority |
|---|---|---|
| K-1 | `skills/searxng/SKILL.md` teaches the progressive workflow: scan titles (`--fields title,url`, TOON or lines for the fewest tokens), widen with snippets, check `engines`/`score`/`engine_errors`, `read --outline`, then `--section`/`--offset`, and cite `url` (final). Stays under ~80 lines. | Must |

## 4. Non-functional requirements

| ID | Requirement |
|---|---|
| N-1 | One static binary (`CGO_ENABLED=0`), no runtime dependencies, Linux amd64/arm64. Built with `go build ./cmd/searxng` so `go install …/cmd/searxng@<version>` names the binary `searxng`. |
| N-2 | **Backward compatible** command lines: every existing command and flag keeps working. Output changes are additive except O-1 (compact JSON) and R-1 (`url` becomes the final URL); both are listed in the changelog. |
| N-3 | Security: existing protections stay (HTTP(S) only, no credentials in URLs, 30 s timeout, 10 redirects, 8 MB body limit, errors without response bodies). Page and snippet text are untrusted data. New: cache files private (C-2); PDF parsing bounded (R-8). |
| N-4 | Performance: `--pages N` fetches pages concurrently (max 5). A cached hit answers without network access. |
| N-5 | Dependencies: standard library first; each new module needs a reason in the PR. Planned additions: one PDF text library, and `github.com/toon-format/toon-go` v1.0.1 for O-5 (the official TOON implementation: MIT, no dependencies of its own, targets spec v4.4 and runs the spec's conformance tests). |
| N-6 | Toolchain: Go **1.27.4** or later (go1.27.3 is affected by GO-2026-6859 in `net/http`, found by `govulncheck` on 2026-12-04). |

## 5. Quality requirements (development process)

| ID | Requirement |
|---|---|
| Q-1 | **Test-driven development** following the Superpowers `test-driven-development` skill: no production code without a failing test first; watch it fail for the right reason; minimal code to pass; refactor only when green. Exceptions (config, generated code) are listed in the PR. |
| Q-2 | Tests use real local HTTP servers (`httptest`) and temp dirs, no external network, no secrets (as today). |
| Q-3 | `make check` must pass before every commit to `main`, and runs in CI: `gofmt -l` (no output), `goimports -l` (no output), `go vet ./...`, `staticcheck ./...`, `govulncheck ./...`, `go test ./...`, `go test -race ./...` (in a container with cgo), coverage ≥ **85 %** (today: 85.7 %). |
| Q-4 | Analyzer versions are pinned in the repo, so a person gets the same results as CI and agents. |
| Q-5 | Every requirement ID above has at least one test that names it (`// S-3`) or a documented manual check. |

## 6. Deliverables

1. Feature release of the fork (all **Must** items), README, CHANGELOG, updated skill; `agent-config` updated to build the new version.
2. **Go development standard**: what the repo already does + TDD + the five analyzers, as the starting point for future Go projects (wiki page + `docs/` in the template).
3. **Gitea template repo** `Emerging-Technology-Ventures/go-template` with that standard pre-wired.

## 7. Decisions

Decided 2026-12-05: **all as recommended**. In review, TOON output was added (O-5, O-6).

| # | Question | Decision |
|---|---|---|
| D1 | `read` output: should `url` become the final URL (with `requested_url` added), or stay the requested URL with a new `final_url`? | `url` = final URL: agents cite `url`, so it should be the right one. |
| D2 | Compact JSON by default (O-1)? | Yes; `--pretty` for people. |
| D3 | PDF: pure-Go library (`github.com/ledongthuc/pdf`, keeps the single static binary, weaker on unusual PDFs) or call `pdftotext` if installed? | Pure Go; `pdftotext` as a Could. |
| D4 | Exit code 2 on empty results only with `--strict` (O-4)? | Yes, opt-in. |
| D5 | CI runner: Gitea Actions is enabled, but the only runner found is `keenai-runner` on raven (KeenAI prototype). Register a shared ETV runner, reuse that one, or local `make check` only for now? | Local `make check` + workflow file now; register a shared runner as a separate, approved step. |
| D6 | Send the changes upstream to `github.com/RustyRaptor/searxng-cli` as PRs? | Yes, once released here. |
| D7 | Names: template repo `go-template`; wiki page `home/etv-intranet/development/go-standard`. | As listed. |
| D8 | Enable the Superpowers plugin for all agents through `agent-config` (today it is only enabled for one project)? | Yes, user scope via `agent-config`. |
