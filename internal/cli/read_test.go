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

const markdownDoc = "# Guide\n\nIntro.\n\n## Install\n\nRun the installer.\n\n## Usage\n\nCall it with a query.\n"

// R-3: --outline returns the headings only. Fails if body text is
// included or the heading index is missing.
func TestOutlineOmitsBody(t *testing.T) {
	got := runRead(t, typedServer(t, "text/markdown", []byte(markdownDoc)).URL, "--outline")
	if _, ok := got["text"]; ok {
		t.Errorf("outline included text: %v", got["text"])
	}
	outline, _ := got["outline"].([]any)
	if len(outline) != 3 {
		t.Fatalf("outline = %v", got["outline"])
	}
	second, _ := outline[1].(map[string]any)
	if second["text"] != "Install" || second["level"] != float64(2) || second["index"] != float64(2) {
		t.Errorf("outline[1] = %v", second)
	}
	if got["chars_total"] != float64(len(markdownDoc)) {
		t.Errorf("chars_total = %v", got["chars_total"])
	}
}

// R-4: --section returns one section and says which one.
// Fails if the whole page is returned or the section is not identified.
func TestReadSectionFlag(t *testing.T) {
	got := runRead(t, typedServer(t, "text/markdown", []byte(markdownDoc)).URL, "--section", "install")
	if got["text"] != "## Install\n\nRun the installer.\n\n" {
		t.Errorf("text = %q", got["text"])
	}
	section, _ := got["section"].(map[string]any)
	if section["index"] != float64(2) || section["text"] != "Install" {
		t.Errorf("section = %v", got["section"])
	}
}

// R-4: a bad selector is an error that helps the agent choose.
// Fails if it exits 0 or does not list the headings.
func TestReadUnknownSectionListsHeadings(t *testing.T) {
	s := typedServer(t, "text/markdown", []byte(markdownDoc))
	var out, errs bytes.Buffer
	if code := Run([]string{"read", s.URL, "--section", "Windows"}, &out, &errs); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(errs.String(), "2: Install") {
		t.Errorf("stderr = %s", errs.String())
	}
}

// R-5: --offset continues a long page; next_offset says where to go next.
// Fails if the window is wrong or next_offset is missing while text remains.
func TestReadOffsetFlag(t *testing.T) {
	s := typedServer(t, "text/plain", []byte("0123456789"))
	got := runRead(t, s.URL, "--offset", "3", "--max-chars", "4")
	if got["text"] != "3456" || got["next_offset"] != float64(7) || got["truncated"] != true {
		t.Errorf("got %v", got)
	}
	got = runRead(t, s.URL, "--max-chars", "4")
	if got["next_offset"] != float64(4) {
		t.Errorf("first window next_offset = %v", got["next_offset"])
	}
	got = runRead(t, s.URL, "--offset", "7", "--max-chars", "4")
	if _, ok := got["next_offset"]; ok || got["text"] != "789" || got["truncated"] != false {
		t.Errorf("last window: %v", got)
	}
}

// R-3: boolean flags take no value, wherever they appear.
// Fails if "--outline URL" swallows the URL as the flag's value.
func TestBoolFlagBeforeURL(t *testing.T) {
	s := typedServer(t, "text/markdown", []byte(markdownDoc))
	got := runRead(t, "--outline", s.URL)
	if _, ok := got["outline"]; !ok {
		t.Errorf("got %v", got)
	}
}

// R-3, R-4, R-5: agents discover flags from --help.
// Fails if a progressive-reading flag is missing from the help text.
func TestHelpListsReadFlags(t *testing.T) {
	var out bytes.Buffer
	Run([]string{"--help"}, &out, &bytes.Buffer{})
	for _, flag := range []string{"--outline", "--section", "--offset", "next_offset"} {
		if !strings.Contains(out.String(), flag) {
			t.Errorf("help lacks %s", flag)
		}
	}
}
