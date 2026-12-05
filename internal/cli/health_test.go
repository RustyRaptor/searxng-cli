package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const configJSON = `{"version":"2026.12.1+abc","instance_name":"test","categories":["general","it","science"],
 "engines":[
  {"name":"google","shortcut":"go","categories":["general","web"],"enabled":true,"paging":true,"time_range_support":true,"timeout":3.0},
  {"name":"github","shortcut":"gh","categories":["it","repos"],"enabled":true,"paging":false,"time_range_support":false},
  {"name":"360search","shortcut":"360so","categories":["general"],"enabled":false,"paging":true}
 ]}`

// instance imitates SearXNG's /config and /search; searchStatus 403
// imitates an instance with the JSON format disabled.
func instance(t *testing.T, searchStatus int) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(configJSON))
		case "/search":
			if searchStatus != http.StatusOK {
				w.WriteHeader(searchStatus)
				return
			}
			w.Write([]byte(`{"results":[{"title":"t","url":"https://x/"}],"unresponsive_engines":[["brave","timeout"]]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

type report struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	Engines int    `json:"engines_enabled"`
	Checks  []struct {
		Name   string `json:"name"`
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	} `json:"checks"`
}

func doctorRun(t *testing.T, base string) (report, int) {
	t.Helper()
	var out, errs bytes.Buffer
	code := Run([]string{"--url", base, "doctor"}, &out, &errs)
	var r report
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("doctor output %q (stderr %q): %v", out.String(), errs.String(), err)
	}
	return r, code
}

func check(t *testing.T, r report, name string) (bool, string) {
	t.Helper()
	for _, c := range r.Checks {
		if c.Name == name {
			return c.OK, c.Detail
		}
	}
	t.Fatalf("no check %q in %+v", name, r.Checks)
	return false, ""
}

// H-1: one command tells an agent whether search will work.
// Fails if a healthy instance is not reported healthy with its facts.
func TestDoctorAllChecksPass(t *testing.T) {
	r, code := doctorRun(t, instance(t, http.StatusOK).URL)
	if code != 0 || !r.OK || r.Version != "2026.12.1+abc" || r.Engines != 2 {
		t.Errorf("exit %d, report %+v", code, r)
	}
	for _, name := range []string{"url", "reachable", "config", "json_search"} {
		if ok, detail := check(t, r, name); !ok {
			t.Errorf("%s failed: %s", name, detail)
		}
	}
	if _, detail := check(t, r, "json_search"); !strings.Contains(detail, "brave") {
		t.Errorf("json_search detail lacks engine errors: %s", detail)
	}
}

// H-1: the most common setup mistake is JSON output disabled (HTTP 403).
// Fails if it is not identified with the fix.
func TestDoctorDetectsJSONDisabled403(t *testing.T) {
	r, code := doctorRun(t, instance(t, http.StatusForbidden).URL)
	ok, detail := check(t, r, "json_search")
	if code != 1 || r.OK || ok || !strings.Contains(detail, "search.formats") {
		t.Errorf("exit %d ok %v detail %q", code, r.OK, detail)
	}
}

// H-1: an unreachable instance fails early and clearly.
// Fails if it is reported healthy or later checks are attempted.
func TestDoctorUnreachable(t *testing.T) {
	s := instance(t, http.StatusOK)
	base := s.URL
	s.Close()
	r, code := doctorRun(t, base)
	if ok, _ := check(t, r, "reachable"); ok || code != 1 || r.OK {
		t.Errorf("exit %d report %+v", code, r)
	}
	if _, detail := check(t, r, "json_search"); detail != "skipped" {
		t.Errorf("json_search detail %q, want skipped", detail)
	}
}

// H-2: agents choose --engines/--categories from what the instance has.
// Fails if disabled engines are listed or the category filter is ignored.
func TestEnginesListsFromConfig(t *testing.T) {
	s := instance(t, http.StatusOK)
	var all struct {
		Categories []string         `json:"categories"`
		Engines    []map[string]any `json:"engines"`
	}
	if err := json.Unmarshal([]byte(run(t, "--url", s.URL, "engines")), &all); err != nil {
		t.Fatal(err)
	}
	if len(all.Engines) != 2 || all.Engines[0]["name"] != "github" || len(all.Categories) != 3 {
		t.Errorf("engines = %+v", all)
	}
	var it struct {
		Engines []map[string]any `json:"engines"`
	}
	json.Unmarshal([]byte(run(t, "--url", s.URL, "engines", "--category", "it")), &it)
	if len(it.Engines) != 1 || it.Engines[0]["name"] != "github" || it.Engines[0]["shortcut"] != "gh" {
		t.Errorf("--category it = %+v", it.Engines)
	}
}

// O-4: scripts can opt in to treating "no results" as a failure.
// Fails if --strict with no results does not exit 2 (with the output).
func TestStrictEmptyResultsExit2(t *testing.T) {
	s, _ := searxServer(t, `{"results":[],"unresponsive_engines":[]}`)
	var out, errs bytes.Buffer
	if code := Run([]string{"--url", s.URL, "search", "q", "--strict"}, &out, &errs); code != 2 || !json.Valid(out.Bytes()) {
		t.Errorf("exit %d, stdout %q", code, out.String())
	}
}

// O-4: without --strict, empty results are a normal answer.
// Fails if the default exit code for no results is not 0.
func TestEmptyResultsExit0ByDefault(t *testing.T) {
	s, _ := searxServer(t, `{"results":[],"unresponsive_engines":[]}`)
	var out, errs bytes.Buffer
	if code := Run([]string{"--url", s.URL, "search", "q"}, &out, &errs); code != 0 {
		t.Errorf("exit %d", code)
	}
}

// H-1, H-2, O-5: the verdict comes first, rows start with the name, and
// no column repeats the same value on every row.
// Fails if doctor/engines TOON is ordered alphabetically or lists "enabled".
func TestTOONHealthAndEnginesKeyOrder(t *testing.T) {
	s := instance(t, http.StatusOK)
	out := run(t, "--url", s.URL, "doctor", "--format", "toon")
	if !strings.HasPrefix(out, "ok: true\n") || !strings.Contains(out, "checks[4]{name,ok,detail}:") {
		t.Errorf("doctor:\n%s", out)
	}
	out = run(t, "--url", s.URL, "engines", "--format", "toon")
	if !strings.Contains(out, "engines[2]{name,shortcut,categories,paging,time_range_support}:") {
		t.Errorf("engines:\n%s", out)
	}
}
