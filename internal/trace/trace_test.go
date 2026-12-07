// Package trace holds the requirements traceability check (Q-5).
package trace

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Q-5: every requirement ID in docs/requirements.md is named by at least
// one test, or listed with a manual check in docs/traceability.md.
// Fails when a requirement has neither, naming the uncovered IDs.
func TestEveryRequirementHasATestOrManualCheck(t *testing.T) {
	root := filepath.Join("..", "..")
	reqs, err := os.ReadFile(filepath.Join(root, "docs", "requirements.md"))
	if err != nil {
		t.Fatal(err)
	}
	ids := regexp.MustCompile(`(?m)^\| ([A-Z]-\d+) \|`).FindAllStringSubmatch(string(reqs), -1)
	if len(ids) < 40 {
		t.Fatalf("found only %d requirement IDs; table format changed?", len(ids))
	}
	var tests strings.Builder
	filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, "_test.go") {
			data, _ := os.ReadFile(path)
			tests.Write(data)
		}
		return nil
	})
	manual, _ := os.ReadFile(filepath.Join(root, "docs", "traceability.md"))
	manualIDs := regexp.MustCompile(`(?m)^\| ([A-Z]-\d+) \|`).FindAllStringSubmatch(string(manual), -1)
	var missing []string
	for _, m := range ids {
		id := m[1]
		named := regexp.MustCompile(`\b` + id + `\b`).MatchString(tests.String())
		listed := slices.ContainsFunc(manualIDs, func(x []string) bool { return x[1] == id })
		if !named && !listed {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		t.Errorf("requirements without a test or manual check: %s", strings.Join(missing, ", "))
	}
}

// K-1: the skill teaches the progressive workflow and stays short.
// Fails if it is missing, over 80 lines, or omits a step of the workflow.
func TestSkillTeachesProgressiveWorkflow(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "skills", "searxng", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	skill := string(data)
	if n := strings.Count(skill, "\n"); n > 80 {
		t.Errorf("SKILL.md has %d lines (max 80)", n)
	}
	for _, step := range []string{"--fields title,url", "--format toon", "engines", "score", "engine_errors", "--outline", "--section", "--offset", "next_offset", "--cache", "untrusted"} {
		if !strings.Contains(skill, step) {
			t.Errorf("SKILL.md does not mention %s", step)
		}
	}
}

// N-6: the toolchain stays on a release without known vulnerabilities.
// Fails if go.mod's toolchain line is removed or older than go1.27.4.
func TestToolchainPinned(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^toolchain go1\.27\.(\d+)$`).FindStringSubmatch(string(data))
	if m == nil || len(m[1]) == 1 && m[1] < "4" {
		t.Errorf("toolchain line missing or older than go1.27.4: %v", m)
	}
}
