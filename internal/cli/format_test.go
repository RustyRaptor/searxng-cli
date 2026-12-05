package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/toon-format/toon-go"
)

// run runs args and returns stdout, failing the test on a non-zero exit.
func run(t *testing.T, args ...string) string {
	t.Helper()
	var out, errs bytes.Buffer
	if code := Run(args, &out, &errs); code != 0 {
		t.Fatalf("%v: exit %d: %s", args, code, errs.String())
	}
	return out.String()
}

// O-1: compact JSON costs agents fewer tokens. Fails if the default output
// spans several lines or is not valid JSON.
func TestDefaultJSONIsSingleLine(t *testing.T) {
	s, _ := searxServer(t, fullResponse)
	out := run(t, "--url", s.URL, "search", "go")
	if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") || !json.Valid([]byte(out)) {
		t.Errorf("not single-line JSON: %q", out)
	}
}

// O-1: people still get readable JSON. Fails if --pretty does not indent.
func TestPrettyIndents(t *testing.T) {
	s, _ := searxServer(t, fullResponse)
	out := run(t, "--url", s.URL, "search", "go", "--pretty")
	if !strings.Contains(out, "\n  \"query\": \"go\"") {
		t.Errorf("not indented: %q", out)
	}
}

// S-6: a titles-and-URLs scan is the cheapest first look.
// Fails if other result fields remain or the requested ones are missing.
func TestFieldsLimitsResultKeys(t *testing.T) {
	s, _ := searxServer(t, fullResponse)
	var got map[string]any
	if err := json.Unmarshal([]byte(run(t, "--url", s.URL, "search", "go", "--fields", "title, url")), &got); err != nil {
		t.Fatal(err)
	}
	r := firstResult(t, got)
	if len(r) != 2 || r["title"] != "Go" || r["url"] != "https://go.dev/" {
		t.Errorf("result = %v", r)
	}
}

// S-6: a typo must not silently return nothing. Fails if an unknown field
// is accepted or the error does not list the valid fields.
func TestUnknownFieldIsError(t *testing.T) {
	var out, errs bytes.Buffer
	if code := Run([]string{"--url", "http://127.0.0.1:9", "search", "go", "--fields", "title,snippet"}, &out, &errs); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(errs.String(), "snippet") || !strings.Contains(errs.String(), "publishedDate") {
		t.Errorf("stderr = %s", errs.String())
	}
}

const twoResults = `{"results":[
 {"title":"Go","url":"https://go.dev/","content":"The Go language","publishedDate":"2026-11-01T00:00:00","engines":["google","bing"],"score":4.5,"category":"general"},
 {"title":"Tour, of Go","url":"https://go.dev/tour","content":"Learn Go","score":1,"category":"general"}
],"unresponsive_engines":[["brave","timeout"]]}`

// O-5: TOON's tabular form names the fields once, not per result.
// Fails if results are not one header line plus one row each.
func TestTOONSearchResultsAreTabular(t *testing.T) {
	s, _ := searxServer(t, twoResults)
	out := run(t, "--url", s.URL, "search", "go", "--format", "toon")
	if !strings.HasPrefix(out, "query: go\n") {
		t.Errorf("does not start with the query:\n%s", out)
	}
	if !strings.Contains(out, "results[2]{title,url,content,publishedDate,engines,score,category}:\n") {
		t.Errorf("no tabular header:\n%s", out)
	}
}

// O-5: rows must all have the same fields for the tabular form.
// Fails if a missing value is not written as null.
func TestTOONMissingFieldIsNull(t *testing.T) {
	s, _ := searxServer(t, twoResults)
	out := run(t, "--url", s.URL, "search", "go", "--format", "toon")
	if !strings.Contains(out, `"Tour, of Go","https://go.dev/tour",Learn Go,null,null,1,general`) {
		t.Errorf("second row:\n%s", out)
	}
}

// O-5: a list inside a row would break the tabular form.
// Fails if engines is not one space-separated value.
func TestTOONEnginesJoined(t *testing.T) {
	s, _ := searxServer(t, twoResults)
	out := run(t, "--url", s.URL, "search", "go", "--format", "toon")
	if !strings.Contains(out, ",google bing,4.5,general\n") {
		t.Errorf("engines not joined:\n%s", out)
	}
}

// O-5: TOON carries the same data as JSON. Decoding it (strict mode)
// must give the JSON document, apart from the two tabular rules.
// Fails if any value is lost or changed.
func TestTOONDecodesToJSONDocument(t *testing.T) {
	s, _ := searxServer(t, twoResults)
	var want map[string]any
	if err := json.Unmarshal([]byte(run(t, "--url", s.URL, "search", "go")), &want); err != nil {
		t.Fatal(err)
	}
	for _, r := range want["results"].([]any) {
		m := r.(map[string]any)
		for _, k := range []string{"title", "url", "content", "publishedDate", "engines", "score", "category"} {
			if _, ok := m[k]; !ok {
				m[k] = nil
			}
		}
		if e, ok := m["engines"].([]any); ok {
			parts := make([]string, len(e))
			for i, v := range e {
				parts[i] = v.(string)
			}
			m["engines"] = strings.Join(parts, " ")
		}
	}
	decoded, err := toon.DecodeString(run(t, "--url", s.URL, "search", "go", "--format", "toon"), toon.WithStrictMode(true))
	if err != nil {
		t.Fatal(err)
	}
	gotJSON, _ := json.Marshal(decoded)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Errorf("decoded TOON differs\n got %s\nwant %s", gotJSON, wantJSON)
	}
}

// O-5: outlines are uniform rows too. Fails if not tabular.
func TestTOONReadOutlineIsTabular(t *testing.T) {
	s := typedServer(t, "text/markdown", []byte(markdownDoc))
	out := run(t, "read", s.URL, "--outline", "--format", "toon")
	if !strings.Contains(out, "outline[3]{index,level,text,offset,length}:\n  1,1,Guide,0,") {
		t.Errorf("outline:\n%s", out)
	}
}

// O-5, S-6: field selection applies to TOON as well.
// Fails if unselected columns appear.
func TestTOONWithFields(t *testing.T) {
	s, _ := searxServer(t, twoResults)
	out := run(t, "--url", s.URL, "search", "go", "--format", "toon", "--fields", "title,url")
	if !strings.Contains(out, "results[2]{title,url}:\n  Go,\"https://go.dev/\"\n") {
		t.Errorf("fields:\n%s", out)
	}
}

// O-2: the lines format is the cheapest to read: a header, then one line
// per result with an indented snippet. Fails on any deviation from it.
func TestLinesFormatSearch(t *testing.T) {
	s, _ := searxServer(t, twoResults)
	out := run(t, "--url", s.URL, "search", "go", "--format", "lines")
	want := "# go | page 1 | 2 results | engine_errors: brave timeout\n" +
		"1\tGo\thttps://go.dev/\tengines=google,bing score=4.5 date=2026-11-01T00:00:00\n" +
		"  The Go language\n" +
		"2\tTour, of Go\thttps://go.dev/tour\tscore=1\n" +
		"  Learn Go\n"
	if out != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
	if got := run(t, "--url", s.URL, "search", "go", "--format", "lines", "--fields", "title,url"); !strings.HasSuffix(got, "2\tTour, of Go\thttps://go.dev/tour\n") {
		t.Errorf("with --fields:\n%s", got)
	}
}

// O-2: read in lines format is the Markdown text under a short header
// that keeps the citation facts. Fails if the header lacks the URL,
// title or continuation offset, or the text is altered.
func TestLinesFormatRead(t *testing.T) {
	s := typedServer(t, "text/markdown", []byte(markdownDoc))
	out := run(t, "read", s.URL, "--format", "lines", "--max-chars", "20")
	want := "# " + s.URL + " | 81 chars | next_offset 20\n\n" + markdownDoc[:20] + "\n"
	if out != want {
		t.Errorf("got\n%q\nwant\n%q", out, want)
	}
	outline := run(t, "read", s.URL, "--format", "lines", "--outline")
	if !strings.HasSuffix(outline, "1\t1\tGuide\t0\t81\n2\t2\tInstall\t17\t32\n3\t2\tUsage\t49\t32\n") {
		t.Errorf("outline:\n%s", outline)
	}
}

// O-6: agents set their preferred format once, in the environment.
// Fails if SEARXNG_FORMAT is ignored.
func TestFormatFromEnv(t *testing.T) {
	s, _ := searxServer(t, twoResults)
	t.Setenv("SEARXNG_FORMAT", "toon")
	if out := run(t, "--url", s.URL, "search", "go"); !strings.HasPrefix(out, "query: go\n") {
		t.Errorf("not TOON:\n%s", out)
	}
}

// O-6: the command line is more specific than the environment.
// Fails if --format does not override SEARXNG_FORMAT.
func TestFormatFlagBeatsEnv(t *testing.T) {
	s, _ := searxServer(t, twoResults)
	t.Setenv("SEARXNG_FORMAT", "toon")
	if out := run(t, "--url", s.URL, "search", "go", "--format", "json"); !json.Valid([]byte(out)) {
		t.Errorf("not JSON:\n%s", out)
	}
}

// O-6: a misspelt format must not silently fall back to JSON.
// Fails if an unknown format from the flag or environment is accepted.
func TestUnknownFormatIsError(t *testing.T) {
	var out, errs bytes.Buffer
	if code := Run([]string{"--url", "http://127.0.0.1:9", "search", "go", "--format", "yaml"}, &out, &errs); code != 1 || !strings.Contains(errs.String(), "json, toon or lines") {
		t.Errorf("--format yaml: exit %d: %s", code, errs.String())
	}
	t.Setenv("SEARXNG_FORMAT", "xml")
	errs.Reset()
	if code := Run([]string{"--url", "http://127.0.0.1:9", "search", "go"}, &out, &errs); code != 1 || !strings.Contains(errs.String(), "SEARXNG_FORMAT") {
		t.Errorf("SEARXNG_FORMAT=xml: exit %d: %s", code, errs.String())
	}
}

// O-6: failures are parsed one way whatever the output format.
// Fails if an error in TOON mode is not JSON on stderr.
func TestErrorsStayJSONInTOONMode(t *testing.T) {
	s := typedServer(t, "image/png", []byte("png"))
	var out, errs bytes.Buffer
	if code := Run([]string{"read", s.URL, "--format", "toon"}, &out, &errs); code != 1 {
		t.Fatalf("exit %d", code)
	}
	var e map[string]string
	if err := json.Unmarshal(errs.Bytes(), &e); err != nil || !strings.Contains(e["error"], "unsupported content type") {
		t.Errorf("stderr = %q", errs.String())
	}
}

// O-3: --output writes whichever format was chosen, privately.
// Fails if the file is JSON when TOON was requested or the file is not 0600.
func TestOutputFileUsesFormat(t *testing.T) {
	s, _ := searxServer(t, twoResults)
	path := t.TempDir() + "/r.toon"
	run(t, "--url", s.URL, "search", "go", "--format", "toon", "--output", path)
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), "query: go\n") {
		t.Errorf("file = %q, %v", data, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %o", info.Mode().Perm())
	}
}
