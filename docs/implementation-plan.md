# searxng-cli: Implementation Plan

Status: **approved** 2026-12-05 (decisions as recommended; TOON added to P7). Requirements: [requirements.md](requirements.md). Architecture: [architecture.md](architecture.md).

## 1. Ground rules

- **TDD per the Superpowers `test-driven-development` skill** (v7.0.2): for every behaviour, write one failing test, run it and confirm it fails *for the expected reason*, write the minimal code to pass, run the **whole** suite, then refactor while green. Code written before its test is deleted, not adapted.
- Exceptions (allowed by the skill: configuration and generated files): Makefile, `tools/go.mod`, CI workflow, docs. Each PR lists its exceptions.
- **`make check` green before every commit** on a feature branch is pushed: gofmt, goimports, vet, staticcheck, govulncheck, tests, race (container), coverage ≥ 85 %.
- One branch + PR per phase into `main` of `Emerging-Technology-Ventures/searxng-cli`. Commit messages reference requirement IDs (e.g. `R-3: read --outline`).
- Each phase ends with: full `make check` output in the PR, the requirement IDs covered, and anything skipped stated plainly.

## 2. Phases

| Phase | Content | Requirements | TDD? |
|---|---|---|---|
| P0 | Toolchain and quality gates | N-6, Q-3, Q-4 | config (exception) |
| P1 | Restructure into `cmd/` + `internal/` | N-1, N-2 | refactor under existing tests |
| P2 | Reader correctness | R-1, R-2, R-6 (non-PDF), R-7 | yes |
| P3 | Progressive reading | R-3, R-4, R-5 | yes |
| P4 | PDF | R-6 (PDF), R-8 | yes |
| P5 | Search signals and filters | S-1, S-2, S-5, S-8 | yes |
| P6 | Multi-page + dedupe | S-3, S-4, N-4 | yes |
| P7 | Output formats (JSON, TOON, lines) | O-1, O-2, O-3, O-5, O-6, S-6 | yes |
| P8 | Health and exit codes | H-1, H-2, O-4 | yes |
| P9 | Persistent cache (opt-in) | C-1 … C-7 | yes |
| P10 | Docs, skill, release | K-1, N-2, Q-5 | docs + traceability test |
| P11 | Go standard + template repo | deliverables 2 and 3 | template's own `make check` |

### P0: toolchain and quality gates

1. `go.mod`: add `toolchain go1.27.4` (fixes GO-2026-6859). Re-run `govulncheck` → clean.
2. `tools/go.mod` (separate module) with `tool` entries: `honnef.co/go/tools/cmd/staticcheck` v0.8.2, `golang.org/x/tools/cmd/goimports` v0.53.0, `golang.org/x/vuln/cmd/govulncheck` v1.10.0. (Verified 2026-12-04: `go tool -modfile=tools/go.mod staticcheck ./...` works.)
3. `Makefile` targets:

   | Target | Runs |
   |---|---|
   | `fmt` | `gofmt -w` + `goimports -w` |
   | `lint` | fail if `gofmt -l` or `goimports -l` print anything; `go vet ./...`; `staticcheck ./...` |
   | `vuln` | `govulncheck ./...` |
   | `test` | `go test ./...` |
   | `race` | `go test -race ./...`, in a `golang:1.27.4` podman container when cgo is unavailable |
   | `cover` | `go test -coverprofile`; fail under 85 % |
   | `check` | `lint vuln test race cover` |
   | `build` | `CGO_ENABLED=0 go build -trimpath -o bin/searxng ./cmd/searxng` (`.` until P1) |

4. `staticcheck.conf`: default checks (`all` minus style checks that conflict with gofmt, if any show up); no blanket ignores.
5. `.gitea/workflows/ci.yml`: on push and PR, container `golang:1.27.4`, run `make check` (stays queued until a runner exists: decision D5).
6. `AGENTS.md` (TDD rules, `make check`, requirement IDs in tests) and `CLAUDE.md` containing `@AGENTS.md`.
7. Verify: `make check` green; record the output in the PR.

### P1: restructure (refactor, no behaviour change)

Move code into the packages in the architecture, one package at a time, running the full suite after each move. `main_test.go` becomes `internal/cli/cli_test.go` unchanged in content. `cmd/searxng/main.go` is a 3-line wrapper. README build commands updated. Done when all 9 existing tests pass, coverage ≥ 85 %, `make check` green.

### P2 – P9: features

For each requirement, the first failing tests to write (names are the planned Go test names):

| Req | First RED tests |
|---|---|
| R-1 | `TestReadReportsFinalURLAfterRedirect`, `TestReadIncludesTitleBylineAndPublished`, `TestReadIncludesCanonicalURL` |
| R-2 | `TestRenderHeadingsAsMarkdown`, `TestRenderOrderedAndUnorderedLists`, `TestRenderTableAsMarkdownTable`, `TestRenderCodeBlockFenced` |
| R-6 | `TestReadRejectsBinaryContentType`, `TestReadPrettyPrintsJSON`, `TestReadReturnsPlainTextAsIs`, `TestReadRejectsPDFWithoutSignature` |
| R-7 | `TestFallbackKeepsAllArticles`, `TestFallbackPrefersMain` |
| R-3 | `TestOutlineListsHeadingsWithOffsets`, `TestOutlineOmitsBody` |
| R-4 | `TestSectionByIndex`, `TestSectionByHeadingText`, `TestSectionStopsAtSameLevelHeading`, `TestSectionAmbiguousListsCandidates` |
| R-5 | `TestOffsetWindowAndNextOffset`, `TestOffsetCountsCodePoints`, `TestNoNextOffsetAtEnd` |
| R-6/R-8 | `TestReadExtractsPDFText`, `TestReadRejectsEncryptedPDF`, `TestPDFPageLimit`, `TestPDFParserPanicIsError` |
| S-1 | `TestSearchKeepsEnginesScoreCategory` |
| S-2 | `TestSearchPassesCategoriesAndEngines` |
| S-5 | `TestDetailFullAddsAnswersSuggestionsCorrections`, `TestDetailCompactOmitsThem` |
| S-8 | `TestTimeRangeWeekAccepted` |
| S-3 | `TestPagesFetchesConsecutivePages`, `TestPagesPartialFailureReported`, `TestPagesAllFailIsError`, `TestLimitAppliesAfterMerge` |
| S-4 | `TestDedupeNormalizesURL`, `TestDedupeUnionsEngines`, `TestDedupeStripsTrackingParams` |
| O-1 | `TestDefaultJSONIsSingleLine`, `TestPrettyIndents` |
| O-2 | `TestLinesFormatSearch`, `TestLinesFormatRead` |
| O-5 | `TestTOONSearchResultsAreTabular`, `TestTOONMissingFieldIsNull`, `TestTOONEnginesJoined`, `TestTOONDecodesToJSONDocument`, `TestTOONReadOutlineIsTabular`, `TestTOONWithFields`, `TestTOONCachedLabel` |
| O-6 | `TestFormatFromEnv`, `TestFormatFlagBeatsEnv`, `TestUnknownFormatIsError`, `TestErrorsStayJSONInTOONMode` |
| S-6 | `TestFieldsLimitsResultKeys`, `TestUnknownFieldIsError` |
| O-4 | `TestStrictEmptyResultsExit2`, `TestEmptyResultsExit0ByDefault` |
| H-1 | `TestDoctorAllChecksPass`, `TestDoctorDetectsJSONDisabled403`, `TestDoctorUnreachable` |
| H-2 | `TestEnginesListsFromConfig` |
| C-1 | `TestCacheOffByDefaultMakesRequestEachTime`, `TestCacheFlagReusesResult`, `TestNoCacheWins` |
| C-2 | `TestCacheFilesArePrivate`, `TestCacheRefusesSymlinkDir` |
| C-3 | `TestViewFlagsShareCacheEntry` |
| C-4 | `TestCacheEntryExpires` (injected clock), `TestCacheTTLMaxEnforced` |
| C-5 | `TestCachedOutputIsLabelled` |
| C-6 | `TestEngineErrorsNotCached`, `TestPartialPagesNotCached` |
| C-7 | `TestCacheEvictsOldestOverCap`, `TestCacheClear`, `TestCacheStatus` |

Order inside each phase: tests for the happy path first, then errors and edge cases. If a test passes immediately, it is testing existing behaviour and gets rewritten.

### P10: docs, skill, release

- README: new flags, output formats, cache, doctor; build/install via `./cmd/searxng`; "Development" section pointing to `make check` and the Go standard.
- `skills/searxng/SKILL.md`: progressive workflow (K-1).
- `CHANGELOG.md`: added features; behaviour changes O-1 and R-1 called out.
- Traceability check: a small test that fails if a requirement ID in `docs/requirements.md` has no test mentioning it (Q-5).
- Tag `v0.2.0`. Manual smoke test against the ETV SearXNG instance (search, `--pages 2`, read outline/section, PDF, doctor, cache on/off).
- `agent-config`: change `searxng.commit` and the build URL to this fork, `chezmoi apply` on claude-ops, verify `searxng --version`.

### P11: Go standard and template repo

1. **Go development standard** (`docs/go-standard.md` in the template + wiki page, decision D7), covering:
   - what this repo already did well: single static binary, no globals (`Run(args, out, errOut)` makes the CLI testable), real `httptest` servers instead of mocks, private atomic file writes, bounded HTTP (timeout, redirects, size), errors without leaking bodies or credentials, dependency pins in `go.sum`, podman build recipe;
   - TDD per the Superpowers skill;
   - the five analyzers, their pinned versions and how to bump them;
   - layout (`cmd/` + `internal/`), Makefile targets, coverage floor, CI, `AGENTS.md`.
2. **`Emerging-Technology-Ventures/go-template`** (Gitea "template repository"): `cmd/app/main.go`, `internal/app` with one example test, `tools/go.mod`, `Makefile`, `staticcheck.conf`, `.gitea/workflows/ci.yml`, `AGENTS.md` + `CLAUDE.md`, `docs/` (standard + empty requirements/architecture/plan templates), `.gitignore`, README. A `.gitea/template` file makes Gitea replace the module path and names when a repo is created from it. Its own `make check` must pass.
3. Central `agent-config` `AGENTS.md`: one line "Go projects start from `go-template` and follow the Go standard" (link).
4. Verify: create a throwaway repo from the template, clone, `make check` green, then archive it (not delete).

## 3. Risks

| Risk | Mitigation |
|---|---|
| TOON spec is a working draft (v4.4) and may change | Pin `toon-go` v1.0.1; round-trip tests decode our output in strict mode; bump on purpose, never automatically |
| PDF text extraction quality varies | Fixtures from real PDFs; clear errors; `pdftotext` fallback as a later option (D3) |
| Readability output differs between sites; Markdown rendering is heuristic | Fixture-based tests for headings/lists/tables; fallback chain (R-7) |
| SearXNG `/config` shape differs between versions | `doctor` and `engines` tolerate missing fields; tests with two fixture versions |
| No CI runner yet | `make check` is the gate; CI file ready for when a runner exists |
| Output change (compact JSON, `url` = final) surprises existing users | Changelog + `--pretty`; `requested_url` kept |
| Divergence from upstream | Keep `upstream` remote; offer PRs (D6) |

## 4. Estimate

About 2–3 working sessions for P0–P10 and one for P11, depending on review rounds. Each phase is a PR you can review on your phone in Gitea.
