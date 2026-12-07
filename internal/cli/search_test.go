package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

const fullResponse = `{
 "query": "go", "number_of_results": 1234,
 "results": [
  {"title": "Go", "url": "https://go.dev/", "content": "The Go language", "engines": ["google", "bing"], "score": 4.5, "category": "general", "engine": "google", "positions": [1, 2], "parsed_url": ["https", "go.dev"]}
 ],
 "answers": ["Go is a programming language"],
 "infoboxes": [{"infobox": "Go (language)", "id": "https://en.wikipedia.org/wiki/Go", "content": "Go is statically typed.", "img_src": "https://x/logo.png", "urls": [{"title": "Website", "url": "https://go.dev"}], "attributes": [{"label": "Designer", "value": "Pike"}], "engine": "wikipedia"}],
 "suggestions": ["golang"], "corrections": ["go lang"],
 "unresponsive_engines": []
}`

// searxServer imitates SearXNG; it records the last query parameters.
func searxServer(t *testing.T, body string) (*httptest.Server, *url.Values) {
	t.Helper()
	var last url.Values
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s, &last
}

// runSearch runs `search` with args against s and decodes stdout.
func runSearch(t *testing.T, s *httptest.Server, args ...string) map[string]any {
	t.Helper()
	var out, errs bytes.Buffer
	if code := Run(append([]string{"--url", s.URL, "search"}, args...), &out, &errs); code != 0 {
		t.Fatalf("search %v: exit %d: %s", args, code, errs.String())
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", out.String(), err)
	}
	return got
}

func firstResult(t *testing.T, got map[string]any) map[string]any {
	t.Helper()
	results, _ := got["results"].([]any)
	if len(results) == 0 {
		t.Fatalf("no results: %v", got)
	}
	r, _ := results[0].(map[string]any)
	return r
}

// S-1: how many engines agree, and the score, tell the agent how much to
// trust a result. Fails if engines, score or category are dropped, or
// internal fields leak.
func TestSearchKeepsEnginesScoreCategory(t *testing.T) {
	s, _ := searxServer(t, fullResponse)
	r := firstResult(t, runSearch(t, s, "go"))
	engines, _ := r["engines"].([]any)
	if len(engines) != 2 || engines[0] != "google" || r["score"] != 4.5 || r["category"] != "general" {
		t.Errorf("result = %v", r)
	}
	for _, k := range []string{"engine", "positions", "parsed_url"} {
		if _, ok := r[k]; ok {
			t.Errorf("leaked %s", k)
		}
	}
}

// S-2: categories and engines steer SearXNG to the right sources.
// Fails if they are not passed through, or spaces in the lists leak.
func TestSearchPassesCategoriesAndEngines(t *testing.T) {
	s, last := searxServer(t, fullResponse)
	runSearch(t, s, "go", "--categories", "science, it", "--engines", "google,bing")
	if got := last.Get("categories"); got != "science,it" {
		t.Errorf("categories = %q", got)
	}
	if got := last.Get("engines"); got != "google,bing" {
		t.Errorf("engines = %q", got)
	}
}

// S-5: --detail full adds SearXNG's direct answers and corrections.
// Fails if any is missing or infoboxes carry images/attributes.
func TestDetailFullAddsAnswersSuggestionsCorrections(t *testing.T) {
	s, _ := searxServer(t, fullResponse)
	got := runSearch(t, s, "go", "--detail", "full")
	if a, _ := got["answers"].([]any); len(a) != 1 || a[0] != "Go is a programming language" {
		t.Errorf("answers = %v", got["answers"])
	}
	if v, _ := got["suggestions"].([]any); len(v) != 1 || v[0] != "golang" {
		t.Errorf("suggestions = %v", got["suggestions"])
	}
	if v, _ := got["corrections"].([]any); len(v) != 1 || v[0] != "go lang" {
		t.Errorf("corrections = %v", got["corrections"])
	}
	if got["number_of_results"] != float64(1234) {
		t.Errorf("number_of_results = %v", got["number_of_results"])
	}
	boxes, _ := got["infoboxes"].([]any)
	box, _ := boxes[0].(map[string]any)
	if len(boxes) != 1 || box["title"] != "Go (language)" || box["content"] != "Go is statically typed." || len(box) != 3 {
		t.Errorf("infoboxes = %v", got["infoboxes"])
	}
}

// S-5: the default stays compact. Fails if the extra blocks appear
// without --detail full, or an unknown detail level is accepted.
func TestDetailCompactOmitsThem(t *testing.T) {
	s, _ := searxServer(t, fullResponse)
	got := runSearch(t, s, "go")
	for _, k := range []string{"answers", "infoboxes", "suggestions", "corrections", "number_of_results"} {
		if _, ok := got[k]; ok {
			t.Errorf("compact output has %s", k)
		}
	}
	var out, errs bytes.Buffer
	if code := Run([]string{"--url", s.URL, "search", "go", "--detail", "everything"}, &out, &errs); code != 1 {
		t.Errorf("--detail everything: exit %d", code)
	}
}

// S-8: "week" is a SearXNG time range. Fails if it is rejected or not sent.
func TestTimeRangeWeekAccepted(t *testing.T) {
	s, last := searxServer(t, fullResponse)
	runSearch(t, s, "go", "--time-range", "week")
	if got := last.Get("time_range"); got != "week" {
		t.Errorf("time_range = %q", got)
	}
}
