package searx

import (
	"reflect"
	"testing"
)

// S-4: the same page reached through different URL spellings is one source.
// Fails if case, default port, fragment, trailing slash or tracking
// parameters make duplicates look different.
func TestDedupeNormalizesURL(t *testing.T) {
	same := []string{
		"https://example.com/a",
		"HTTPS://Example.COM:443/a/",
		"https://example.com/a#section",
		"https://example.com/a?utm_source=news&utm_medium=email",
	}
	for _, u := range same[1:] {
		if NormalizeURL(u) != NormalizeURL(same[0]) {
			t.Errorf("%q → %q, want %q", u, NormalizeURL(u), NormalizeURL(same[0]))
		}
	}
	if NormalizeURL("https://example.com/a?id=1") == NormalizeURL("https://example.com/a?id=2") {
		t.Error("different query parameters merged")
	}
	if NormalizeURL("http://example.com/a") == NormalizeURL("https://example.com/a") {
		t.Error("http and https merged")
	}
}

// S-4: tracking parameters go, real parameters stay (in a stable order).
// Fails if fbclid/gclid/utm_* survive or other parameters are lost.
func TestDedupeStripsTrackingParams(t *testing.T) {
	got := NormalizeURL("https://example.com/p?b=2&fbclid=x&a=1&gclid=y&utm_campaign=z")
	if got != "https://example.com/p?a=1&b=2" {
		t.Errorf("got %q", got)
	}
}

// S-4: when two results are the same page, keep the first and record
// every engine that found it. Fails if a duplicate survives, order
// changes, or engines from the duplicate are lost.
func TestDedupeUnionsEngines(t *testing.T) {
	in := []map[string]any{
		{"url": "https://a.example/x", "title": "A", "engines": []any{"google"}},
		{"url": "https://b.example/", "title": "B", "engines": []any{"bing"}},
		{"url": "https://A.example/x/?utm_source=q", "title": "A again", "engines": []any{"bing", "google", "brave"}},
	}
	got := Dedupe(in)
	if len(got) != 2 || got[0]["title"] != "A" || got[1]["title"] != "B" {
		t.Fatalf("got %v", got)
	}
	if want := []any{"google", "bing", "brave"}; !reflect.DeepEqual(got[0]["engines"], want) {
		t.Errorf("engines = %v, want %v", got[0]["engines"], want)
	}
}
