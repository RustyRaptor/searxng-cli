# Changelog

## v0.2.0 (2026-12-05), ETV fork

First release of the ETV fork (Gitea `Emerging-Technology-Ventures/searxng-cli`), built test-first against [docs/requirements.md](docs/requirements.md). Requirement IDs in brackets.

### Behaviour changes
- **JSON output is one line by default** [O-1]. Use `--pretty` for the old indented form.
- **`read` reports `url` as the final URL after redirects** [R-1]. The address you asked for is in `requested_url`.

### Search
- Results keep `engines`, `score` and `category` [S-1].
- `--categories`, `--engines` [S-2], `--time-range week` [S-8].
- `--pages 1..5`: pages fetched concurrently, merged, `failed_pages` reported [S-3, N-4].
- Duplicates merged by normalized URL with the union of engines [S-4].
- `--detail full`: answers, infoboxes, suggestions, corrections, number_of_results [S-5].
- `--fields` limits the result keys [S-6].
- `--strict` exits 2 on zero results [O-4].

### Reading
- Markdown output with headings, lists, tables, fenced code, absolute links. Heading wrappers from GitHub and Wikipedia are kept [R-2].
- Citation metadata: `title`, `byline`, `site_name`, `published`, `modified`, `canonical_url`, `content_type`, `chars_total` [R-1].
- `--outline`, `--section X`, `--offset N` with `next_offset` [R-3, R-4, R-5].
- Content types: text, Markdown, CSV, XML and YAML unchanged; JSON pretty-printed; binary types rejected instead of returned as text [R-6].
- PDF text per page with rebuilt word spacing; limits and clear errors for encrypted and scanned PDFs [R-6, R-8].
- Fallback to `<main>`, then all `<article>`s, then `<body>` [R-7].

### Output
- `--format toon` (TOON spec v4.4, tabular results and outlines) and `--format lines` [O-5, O-2].
- `SEARXNG_FORMAT` sets the default format [O-6].

### New commands
- Opt-in persistent cache: `--cache`, `SEARXNG_CACHE=1`, `--no-cache`, `--cache-ttl`, `cache status`, `cache clear` [C-1 … C-7].
- `doctor` checks an instance [H-1]; `engines` lists its enabled engines [H-2].

### Development
- Go 1.27.4 toolchain (fixes GO-2026-6859), `cmd/` + `internal/` layout.
- `make check` runs gofmt, goimports, vet, staticcheck, govulncheck, tests, race and coverage ≥ 85 %, with pinned tools.
- Gitea CI workflow; requirement traceability test.

## Upstream history

Before the fork: see [github.com/RustyRaptor/searxng-cli](https://github.com/RustyRaptor/searxng-cli) up to commit `6f86145`.
