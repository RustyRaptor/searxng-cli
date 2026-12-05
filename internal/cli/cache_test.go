package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// counting serves body and counts requests.
func counting(t *testing.T, contentType, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", contentType)
		w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s, &hits
}

// isolatedCache points the cache at a fresh temp dir.
func isolatedCache(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("SEARXNG_CACHE", "")
	return dir
}

const okSearch = `{"results":[{"title":"A","url":"https://a.example/"}],"unresponsive_engines":[]}`

// C-1: without opting in, every call asks the instance.
// Fails if anything is served from a cache by default.
func TestCacheOffByDefaultMakesRequestEachTime(t *testing.T) {
	isolatedCache(t)
	s, hits := counting(t, "application/json", okSearch)
	run(t, "--url", s.URL, "search", "q")
	out := run(t, "--url", s.URL, "search", "q")
	if hits.Load() != 2 || strings.Contains(out, `"cache"`) {
		t.Errorf("hits %d, out %s", hits.Load(), out)
	}
}

// C-1: --cache and SEARXNG_CACHE=1 reuse a stored result.
// Fails if the second identical call reaches the instance.
func TestCacheFlagReusesResult(t *testing.T) {
	isolatedCache(t)
	s, hits := counting(t, "application/json", okSearch)
	run(t, "--url", s.URL, "search", "q", "--cache")
	run(t, "--url", s.URL, "search", "q", "--cache")
	t.Setenv("SEARXNG_CACHE", "1")
	run(t, "--url", s.URL, "search", "q")
	if hits.Load() != 1 {
		t.Errorf("hits %d, want 1", hits.Load())
	}
}

// C-1: --no-cache always wins. Fails if it is overridden by --cache or the env.
func TestNoCacheWins(t *testing.T) {
	isolatedCache(t)
	t.Setenv("SEARXNG_CACHE", "1")
	s, hits := counting(t, "application/json", okSearch)
	run(t, "--url", s.URL, "search", "q")
	run(t, "--url", s.URL, "search", "q", "--cache", "--no-cache")
	if hits.Load() != 2 {
		t.Errorf("hits %d, want 2", hits.Load())
	}
}

// C-3: progressive reading must not refetch the page for every view.
// Fails if outline, section, offset or format change the cache key.
func TestViewFlagsShareCacheEntry(t *testing.T) {
	isolatedCache(t)
	s, hits := counting(t, "text/markdown", markdownDoc)
	run(t, "read", s.URL, "--cache", "--outline")
	run(t, "read", s.URL, "--cache", "--section", "Install")
	run(t, "read", s.URL, "--cache", "--offset", "10", "--max-chars", "5", "--format", "toon")
	if hits.Load() != 1 {
		t.Errorf("read hits %d, want 1", hits.Load())
	}
	q, qhits := counting(t, "application/json", okSearch)
	run(t, "--url", q.URL, "search", "q", "--cache", "--fields", "title")
	run(t, "--url", q.URL, "search", "q", "--cache", "--format", "lines")
	run(t, "--url", q.URL, "search", "q", "--cache", "--limit", "5", "--pretty")
	if qhits.Load() != 1 {
		t.Errorf("search hits %d, want 1", qhits.Load())
	}
	run(t, "--url", q.URL, "search", "other query", "--cache")
	if qhits.Load() != 2 {
		t.Error("a different query was served from the cache")
	}
}

// C-4: the TTL is bounded. Fails if a TTL over 7 days or below 1s is accepted.
func TestCacheTTLMaxEnforced(t *testing.T) {
	for _, ttl := range []string{"169h", "0s", "soon"} {
		var out, errs bytes.Buffer
		if code := Run([]string{"--url", "http://127.0.0.1:9", "search", "q", "--cache", "--cache-ttl", ttl}, &out, &errs); code != 1 || !strings.Contains(errs.String(), "cache-ttl") {
			t.Errorf("--cache-ttl %s: exit %d: %s", ttl, code, errs.String())
		}
	}
}

// C-5: a cached answer says so, with its age, in every format.
// Fails if the label is missing or present on a fresh answer.
func TestCachedOutputIsLabelled(t *testing.T) {
	isolatedCache(t)
	s, _ := counting(t, "application/json", okSearch)
	first := run(t, "--url", s.URL, "search", "q", "--cache")
	var got map[string]any
	json.Unmarshal([]byte(run(t, "--url", s.URL, "search", "q", "--cache")), &got)
	label, _ := got["cache"].(map[string]any)
	if strings.Contains(first, `"cache"`) || label["hit"] != true || label["stored_at"] == nil {
		t.Errorf("first %s; second cache = %v", first, got["cache"])
	}
	if out := run(t, "--url", s.URL, "search", "q", "--cache", "--format", "lines"); !strings.Contains(strings.SplitN(out, "\n", 2)[0], "| cached ") {
		t.Errorf("lines header: %s", out)
	}
}

// C-5, O-5: the TOON output carries the same label.
// Fails if a cached TOON answer lacks cache.hit.
func TestTOONCachedLabel(t *testing.T) {
	isolatedCache(t)
	s, _ := counting(t, "text/markdown", markdownDoc)
	run(t, "read", s.URL, "--cache")
	if out := run(t, "read", s.URL, "--cache", "--format", "toon"); !strings.Contains(out, "cache:\n  hit: true\n  stored_at: ") {
		t.Errorf("toon:\n%s", out)
	}
}

// C-6: a result with engine failures is incomplete; caching it would
// hide that for an hour. Fails if it is stored.
func TestEngineErrorsNotCached(t *testing.T) {
	isolatedCache(t)
	s, hits := counting(t, "application/json", `{"results":[{"title":"A","url":"https://a/"}],"unresponsive_engines":[["bing","timeout"]]}`)
	run(t, "--url", s.URL, "search", "q", "--cache")
	run(t, "--url", s.URL, "search", "q", "--cache")
	if hits.Load() != 2 {
		t.Errorf("hits %d, want 2", hits.Load())
	}
}

// C-6: the same for a multi-page search with a failed page.
// Fails if a partial result is stored.
func TestPartialPagesNotCached(t *testing.T) {
	isolatedCache(t)
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Query().Get("pageno") == "2" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		fmt.Fprint(w, okSearch)
	}))
	defer s.Close()
	run(t, "--url", s.URL, "search", "q", "--pages", "2", "--cache")
	run(t, "--url", s.URL, "search", "q", "--pages", "2", "--cache")
	if hits.Load() != 4 {
		t.Errorf("hits %d, want 4", hits.Load())
	}
}

// C-7: `cache status` and `cache clear` manage the cache.
// Fails if status miscounts or clear leaves entries.
func TestCacheCommands(t *testing.T) {
	isolatedCache(t)
	s, _ := counting(t, "application/json", okSearch)
	run(t, "--url", s.URL, "search", "a", "--cache")
	run(t, "--url", s.URL, "search", "b", "--cache")
	var st map[string]any
	json.Unmarshal([]byte(run(t, "cache", "status")), &st)
	if st["entries"] != float64(2) || st["enabled_by_default"] != false || st["dir"] == nil {
		t.Errorf("status = %v", st)
	}
	run(t, "cache", "clear")
	json.Unmarshal([]byte(run(t, "cache", "status")), &st)
	if st["entries"] != float64(0) {
		t.Errorf("after clear = %v", st)
	}
}
