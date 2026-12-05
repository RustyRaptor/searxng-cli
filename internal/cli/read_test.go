package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// runRead runs `read` with args and decodes the JSON document from stdout.
func runRead(t *testing.T, args ...string) map[string]any {
	t.Helper()
	var out, errs bytes.Buffer
	if code := Run(append([]string{"read"}, args...), &out, &errs); code != 0 {
		t.Fatalf("read %v: exit %d: %s", args, code, errs.String())
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", out.String(), err)
	}
	return got
}

// R-1: agents cite `url`, so it must be where the content came from.
// Fails if url stays the requested address or requested_url is dropped.
func TestReadReportsFinalURLAfterRedirect(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusMovedPermanently)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte("moved content"))
	}))
	defer s.Close()
	got := runRead(t, s.URL+"/old")
	if got["url"] != s.URL+"/new" {
		t.Errorf("url = %v, want final %s", got["url"], s.URL+"/new")
	}
	if got["requested_url"] != s.URL+"/old" {
		t.Errorf("requested_url = %v, want %s", got["requested_url"], s.URL+"/old")
	}
}

// htmlServer serves page as text/html at every path.
func htmlServer(t *testing.T, page string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(page))
	}))
	t.Cleanup(s.Close)
	return s
}

const articlePage = `<!doctype html><html><head>
<title>Release notes for Widget 2.0</title>
<meta name="author" content="Ada Lovelace">
<meta property="og:site_name" content="Widget Blog">
<meta property="article:published_time" content="2026-11-30T09:15:00Z">
<meta property="article:modified_time" content="2026-12-01T10:00:00+01:00">
<link rel="canonical" href="https://widgets.example/blog/widget-2">
</head><body><article><h1>Release notes for Widget 2.0</h1>
<p>Widget 2.0 adds a faster parser, a new plugin system and many smaller fixes that users asked for over the last year.</p>
<p>The parser is now twice as fast on large inputs, and plugins can be loaded at run time without a restart.</p>
</article></body></html>`

// R-1: citation metadata. Fails if any field is missing or not RFC 3339.
func TestReadIncludesTitleBylineAndPublished(t *testing.T) {
	s := htmlServer(t, articlePage)
	got := runRead(t, s.URL+"/post")
	want := map[string]string{
		"title":     "Release notes for Widget 2.0",
		"byline":    "Ada Lovelace",
		"site_name": "Widget Blog",
		"published": "2026-11-30T09:15:00Z",
		"modified":  "2026-12-01T10:00:00+01:00",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %q", k, got[k], v)
		}
	}
}

// R-1: the canonical URL is the stable address to cite. Fails if
// <link rel=canonical> is ignored or a relative href is not resolved.
func TestReadIncludesCanonicalURL(t *testing.T) {
	got := runRead(t, htmlServer(t, articlePage).URL+"/post?utm_source=x")
	if got["canonical_url"] != "https://widgets.example/blog/widget-2" {
		t.Errorf("canonical_url = %v", got["canonical_url"])
	}
	s := htmlServer(t, `<html><head><link rel="canonical" href="/a/b"></head><body><p>x</p></body></html>`)
	got = runRead(t, s.URL+"/a/b?ref=1")
	if got["canonical_url"] != s.URL+"/a/b" {
		t.Errorf("relative canonical_url = %v, want %s", got["canonical_url"], s.URL+"/a/b")
	}
}

// R-1: the agent needs to know what it read and how much there is.
// Fails if content_type is missing or chars_total counts bytes or the truncated text.
func TestReadReportsContentTypeAndCharsTotal(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("é界🙂abc"))
	}))
	defer s.Close()
	got := runRead(t, s.URL, "--max-chars", "2")
	if got["content_type"] != "text/plain" {
		t.Errorf("content_type = %v, want text/plain (no parameters)", got["content_type"])
	}
	if got["chars_total"] != float64(6) {
		t.Errorf("chars_total = %v, want 6 code points", got["chars_total"])
	}
}

// typedServer serves body with the given Content-Type.
func typedServer(t *testing.T, contentType string, body []byte) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Write(body)
	}))
	t.Cleanup(s.Close)
	return s
}

// R-6: binary bodies must never reach the agent's context.
// Fails if an image or octet-stream is returned as text.
func TestReadRejectsBinaryContentType(t *testing.T) {
	for _, ct := range []string{"image/png", "application/octet-stream", "application/zip", "video/mp4"} {
		t.Run(ct, func(t *testing.T) {
			s := typedServer(t, ct, []byte("\x89PNG\r\n\x1a\n\x00\x00binary"))
			var out, errs bytes.Buffer
			if code := Run([]string{"read", s.URL}, &out, &errs); code != 1 {
				t.Fatalf("exit %d, want 1; stdout %q", code, out.String())
			}
			if out.Len() != 0 {
				t.Errorf("stdout not empty: %q", out.String())
			}
			if !bytes.Contains(errs.Bytes(), []byte("unsupported content type "+ct)) {
				t.Errorf("stderr = %s", errs.String())
			}
		})
	}
}

// R-6: JSON APIs are read as data. Fails if JSON is returned unformatted.
func TestReadPrettyPrintsJSON(t *testing.T) {
	s := typedServer(t, "application/vnd.api+json", []byte(`{"name":"widget","tags":["a","b"]}`))
	got := runRead(t, s.URL)
	want := "{\n  \"name\": \"widget\",\n  \"tags\": [\n    \"a\",\n    \"b\"\n  ]\n}"
	if got["text"] != want {
		t.Errorf("text = %q, want %q", got["text"], want)
	}
}

// R-6: text formats are returned unchanged. Fails if CSV, Markdown or XML
// are run through the HTML extractor or otherwise altered.
func TestReadReturnsPlainTextAsIs(t *testing.T) {
	for ct, body := range map[string]string{
		"text/csv":        "a,b\n1,2\n",
		"text/markdown":   "# Title\n\n- item\n",
		"application/xml": "<root><item>1</item></root>",
	} {
		t.Run(ct, func(t *testing.T) {
			got := runRead(t, typedServer(t, ct, []byte(body)).URL)
			if got["text"] != body {
				t.Errorf("text = %q, want %q", got["text"], body)
			}
		})
	}
}

// R-6: a body that claims to be PDF but isn't must not be parsed.
// Fails if a non-PDF body labelled application/pdf is accepted.
func TestReadRejectsPDFWithoutSignature(t *testing.T) {
	s := typedServer(t, "application/pdf", []byte("<html>not a pdf</html>"))
	var out, errs bytes.Buffer
	if code := Run([]string{"read", s.URL}, &out, &errs); code != 1 {
		t.Fatalf("exit %d, want 1; stdout %q", code, out.String())
	}
	if !bytes.Contains(errs.Bytes(), []byte("not a PDF")) {
		t.Errorf("stderr = %s", errs.String())
	}
}

// R-6: servers that send no Content-Type still get the right handling.
// Fails if a missing header is treated as an unsupported type.
func TestReadSniffsMissingContentType(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil // stop net/http from adding one
		w.Write([]byte(`<html><body><main><h2>Sniffed</h2><p>Body text.</p></main></body></html>`))
	}))
	defer s.Close()
	got := runRead(t, s.URL)
	if text, _ := got["text"].(string); !strings.Contains(text, "## Sniffed") {
		t.Errorf("text = %q", got["text"])
	}
}
