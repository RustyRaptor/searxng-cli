package cli

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"
)

// pagedServer serves three results per page ("p<page>r<i>"); pages listed
// in fail return HTTP 500. It records the requested page numbers.
func pagedServer(t *testing.T, fail ...int) (*httptest.Server, func() []int) {
	t.Helper()
	var mu sync.Mutex
	var got []int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("pageno"))
		mu.Lock()
		got = append(got, page)
		mu.Unlock()
		for _, f := range fail {
			if f == page {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
		}
		fmt.Fprintf(w, `{"results":[{"title":"p%[1]dr1","url":"https://x/%[1]d/1"},{"title":"p%[1]dr2","url":"https://x/%[1]d/2"},{"title":"p%[1]dr3","url":"https://x/%[1]d/3"}],"unresponsive_engines":[]}`, page)
	}))
	t.Cleanup(s.Close)
	return s, func() []int { mu.Lock(); defer mu.Unlock(); return append([]int(nil), got...) }
}

func titles(t *testing.T, got map[string]any) []string {
	t.Helper()
	results, _ := got["results"].([]any)
	var out []string
	for _, r := range results {
		m, _ := r.(map[string]any)
		out = append(out, fmt.Sprint(m["title"]))
	}
	return out
}

// S-3: one call can cover several result pages, in page order.
// Fails if the wrong pages are requested or results are out of order.
func TestPagesFetchesConsecutivePages(t *testing.T) {
	s, requested := pagedServer(t)
	got := runSearch(t, s, "q", "--page", "2", "--pages", "3", "--limit", "100")
	if fmt.Sprint(titles(t, got)) != "[p2r1 p2r2 p2r3 p3r1 p3r2 p3r3 p4r1 p4r2 p4r3]" {
		t.Errorf("titles = %v", titles(t, got))
	}
	if len(requested()) != 3 {
		t.Errorf("requested pages %v", requested())
	}
	if got["pages"] != float64(3) {
		t.Errorf("pages = %v", got["pages"])
	}
}

// S-3: one failed page should not hide the others, but must be visible.
// Fails if a page failure aborts the search or goes unreported.
func TestPagesPartialFailureReported(t *testing.T) {
	s, _ := pagedServer(t, 2)
	got := runSearch(t, s, "q", "--pages", "3", "--limit", "100")
	if fmt.Sprint(titles(t, got)) != "[p1r1 p1r2 p1r3 p3r1 p3r2 p3r3]" {
		t.Errorf("titles = %v", titles(t, got))
	}
	failed, _ := got["failed_pages"].([]any)
	f, _ := failed[0].(map[string]any)
	if len(failed) != 1 || f["page"] != float64(2) || f["error"] != "HTTP 500" {
		t.Errorf("failed_pages = %v", got["failed_pages"])
	}
}

// S-3: if nothing came back, it is an error, not an empty answer.
// Fails if all pages failing exits 0.
func TestPagesAllFailIsError(t *testing.T) {
	s, _ := pagedServer(t, 1, 2)
	var out, errs bytes.Buffer
	if code := Run([]string{"--url", s.URL, "search", "q", "--pages", "2"}, &out, &errs); code != 1 {
		t.Errorf("exit %d: %s", code, out.String())
	}
	if !bytes.Contains(errs.Bytes(), []byte("HTTP 500")) {
		t.Errorf("stderr = %s", errs.String())
	}
}

// S-3: --limit counts merged, deduplicated results.
// Fails if the limit is applied per page.
func TestLimitAppliesAfterMerge(t *testing.T) {
	s, _ := pagedServer(t)
	got := runSearch(t, s, "q", "--pages", "2", "--limit", "4")
	if fmt.Sprint(titles(t, got)) != "[p1r1 p1r2 p1r3 p2r1]" {
		t.Errorf("titles = %v", titles(t, got))
	}
}

// S-3: duplicates across pages are merged (S-4). Fails if the same URL
// on two pages appears twice.
func TestPagesDedupeAcrossPages(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"results":[{"title":"page %s","url":"https://same.example/","engines":["e%s"]}]}`, r.URL.Query().Get("pageno"), r.URL.Query().Get("pageno"))
	}))
	defer s.Close()
	got := runSearch(t, s, "q", "--pages", "2")
	if fmt.Sprint(titles(t, got)) != "[page 1]" {
		t.Errorf("titles = %v", titles(t, got))
	}
}

// S-3: --pages is bounded. Fails if 0 or 6 pages are accepted.
func TestPagesOutOfRangeRejected(t *testing.T) {
	for _, n := range []string{"0", "6"} {
		var out, errs bytes.Buffer
		if code := Run([]string{"--url", "http://127.0.0.1:9", "search", "q", "--pages", n}, &out, &errs); code != 1 {
			t.Errorf("--pages %s: exit %d", n, code)
		}
	}
}

// N-4: pages are fetched concurrently. The server answers only once all
// three requests are in flight. Fails if pages are fetched one by one.
func TestPagesFetchedConcurrently(t *testing.T) {
	var arrived sync.WaitGroup
	arrived.Add(3)
	all := make(chan struct{})
	go func() { arrived.Wait(); close(all) }()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived.Done()
		select {
		case <-all:
			fmt.Fprint(w, `{"results":[]}`)
		case <-time.After(2 * time.Second):
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer s.Close()
	got := runSearch(t, s, "q", "--pages", "3")
	if _, failed := got["failed_pages"]; failed {
		t.Errorf("pages were not concurrent: %v", got["failed_pages"])
	}
}
