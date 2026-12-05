package extract

import (
	"strings"
	"testing"
)

// markdown extracts body (wrapped in <main>) as HTML from https://example.org/page.
func markdown(t *testing.T, body string) string {
	t.Helper()
	page, err := Extract([]byte("<html><body><main>"+body+"</main></body></html>"), "text/html", "https://example.org/page")
	if err != nil {
		t.Fatal(err)
	}
	return page.Text
}

// R-2: headings must survive as Markdown so outlines and sections work.
// Fails if heading levels are lost or a heading runs into the next paragraph.
func TestRenderHeadingsAsMarkdown(t *testing.T) {
	got := markdown(t, `<h2>Install</h2><p>Run the installer.</p><h3>On Linux</h3><p>Use the package.</p><h6>Note</h6><p>Done.</p>`)
	for _, want := range []string{"## Install\n\nRun the installer.", "### On Linux\n\nUse the package.", "###### Note\n\nDone."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// R-2: list structure carries meaning (steps, options).
// Fails if items lose their markers, numbering or nesting.
func TestRenderOrderedAndUnorderedLists(t *testing.T) {
	got := markdown(t, `<p>Options:</p><ul><li>Alpha</li><li>Beta<ul><li>Child</li></ul></li></ul><p>Steps:</p><ol><li>First</li><li>Second</li></ol>`)
	for _, want := range []string{"Options:\n\n- Alpha\n- Beta\n  - Child", "Steps:\n\n1. First\n2. Second"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// R-2: tables are where specs and comparisons live.
// Fails if rows are not Markdown table rows, the header separator is
// missing, or a "|" inside a cell breaks the columns.
func TestRenderTableAsMarkdownTable(t *testing.T) {
	got := markdown(t, `<p>Tools:</p><table><thead><tr><th>Tool</th><th>Role</th></tr></thead><tbody><tr><td>Go</td><td>CLI</td></tr><tr><td>jq</td><td>a | b</td></tr></tbody></table><p>After.</p>`)
	want := "Tools:\n\n| Tool | Role |\n| --- | --- |\n| Go | CLI |\n| jq | a \\| b |\n\nAfter."
	if !strings.Contains(got, want) {
		t.Errorf("want\n%s\ngot\n%s", want, got)
	}
}

// R-2: code must be copyable exactly. Fails if the fence or language is
// missing, or indentation and blank lines inside the code are lost.
func TestRenderCodeBlockFenced(t *testing.T) {
	got := markdown(t, "<p>Example:</p><pre><code class=\"language-go\">func main() {\n\tx := 1\n\n    <span>fmt</span>.Println(x)\n}</code></pre><p>After.</p>")
	want := "Example:\n\n```go\nfunc main() {\n\tx := 1\n\n    fmt.Println(x)\n}\n```\n\nAfter."
	if !strings.Contains(got, want) {
		t.Errorf("want\n%s\ngot\n%s", want, got)
	}
}

// R-2: commands in running text stay recognisable as code.
// Fails if inline <code> loses its backticks.
func TestRenderInlineCode(t *testing.T) {
	got := markdown(t, `<p>Run <code>make check</code> before you push.</p>`)
	if !strings.Contains(got, "Run `make check` before you push.") {
		t.Errorf("got:\n%s", got)
	}
}

func extractPage(t *testing.T, doc string) string {
	t.Helper()
	page, err := Extract([]byte(doc), "text/html", "https://example.org/list")
	if err != nil {
		t.Fatal(err)
	}
	return page.Text
}

// R-7: listing pages (news, release lists) have several short <article>s.
// Fails if only the first article is kept.
func TestFallbackKeepsAllArticles(t *testing.T) {
	got := extractPage(t, `<html><body><div class="menu">Home Blog About</div>
<article><h2>First post</h2><p>Alpha news.</p></article>
<article><h2>Second post</h2><p>Beta news.</p></article>
<article><h2>Third post</h2><p>Gamma news.</p></article></body></html>`)
	for _, want := range []string{"First post", "Alpha news.", "Second post", "Beta news.", "Third post", "Gamma news."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// R-7: <main> is the page author's own statement of where the content is.
// Fails if text outside <main> (menus, promos) is included when the
// article extractor finds nothing better.
func TestFallbackPrefersMain(t *testing.T) {
	got := extractPage(t, `<html><body><div class="promo">Subscribe to our newsletter today</div>
<main><h2>Pricing</h2><p>The plan costs ten dollars.</p></main>
<div class="links">Related: other things</div></body></html>`)
	if !strings.Contains(got, "The plan costs ten dollars.") {
		t.Errorf("main content missing:\n%s", got)
	}
	for _, junk := range []string{"newsletter", "Related"} {
		if strings.Contains(got, junk) {
			t.Errorf("included %q from outside <main>:\n%s", junk, got)
		}
	}
}

// R-7: pages without article, main or readable article still give text.
// Fails if a bare body yields nothing, or scripts and styles leak.
func TestFallbackUsesCleanedBody(t *testing.T) {
	got := extractPage(t, `<html><head><style>p{color:red}</style></head><body><p>Bare text.</p><script>alert(1)</script></body></html>`)
	if got != "Bare text." {
		t.Errorf("got %q, want %q", got, "Bare text.")
	}
}

// R-7: inside <main>, readability's own cleanup still applies (it drops
// link-heavy navigation boxes). Fails if limiting to <main> keeps them.
func TestMainPageKeepsReadabilityCleanup(t *testing.T) {
	para := `<p>SearXNG is a free metasearch engine that aggregates results from many search services, does not track its users, and can be self-hosted by anyone who wants private search for a team or a family.</p>`
	var nav strings.Builder
	nav.WriteString(`<div class="navbox" role="navigation"><table><tr><td><ul>`)
	for i := range 30 {
		nav.WriteString(`<li><a href="/wiki/Engine_` + string(rune('A'+i%26)) + `">Engine ` + string(rune('A'+i%26)) + `</a></li>`)
	}
	nav.WriteString(`</ul></td></tr></table></div>`)
	got := extractPage(t, `<html><body><div class="menu">Main menu</div><main><div id="content"><h1>SearXNG</h1>`+
		strings.Repeat(para, 6)+`</div>`+nav.String()+`</main></body></html>`)
	if !strings.Contains(got, "free metasearch engine") {
		t.Fatalf("article text missing:\n%s", got)
	}
	if strings.Contains(got, "Engine Q") {
		t.Errorf("kept navigation box:\n%s", got)
	}
}

// R-2: links without text (image links) are noise for an agent.
// Fails if "[](url)" appears in the output.
func TestRenderDropsLinksWithoutText(t *testing.T) {
	got := markdown(t, `<p><a href="/file.png"><img src="/file.png"></a> Caption <a href="/x">x</a></p>`)
	if strings.Contains(got, "[](") || !strings.Contains(got, "Caption [x](https://example.org/x)") {
		t.Errorf("got %q", got)
	}
}

// R-2: GitHub and Wikipedia wrap each heading in a <div> with an anchor
// link; readability deletes such short divs. Fails if those headings are lost.
func TestHeadingsInWrapperDivsSurvive(t *testing.T) {
	para := `<p>TOON is a compact encoding of the JSON data model for model input, with tabular arrays and minimal quoting for less tokens.</p>`
	heading := func(level, text string) string {
		return `<div class="markdown-heading"><h` + level + ` class="heading-element">` + text + `</h` + level +
			`><a id="user-content-x" class="anchor" href="#x"><svg class="octicon"><path d="M0"></path></svg></a></div>`
	}
	got := extractPage(t, `<html><body><article class="markdown-body">`+heading("1", "toon-go")+strings.Repeat(para, 3)+
		heading("2", "Installation")+strings.Repeat(para, 3)+heading("3", "From source")+strings.Repeat(para, 3)+`</article></body></html>`)
	for _, want := range []string{"## Installation", "### From source"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// R-2: Wikipedia puts a short "[edit]" link next to each heading.
// Fails if that link stops the heading wrapper from being unwrapped.
func TestHeadingsWithEditLinksSurvive(t *testing.T) {
	para := `<p>SearXNG is a free metasearch engine that aggregates results from many search services without tracking its users.</p>`
	heading := func(text string) string {
		return `<div class="mw-heading mw-heading2"><h2 id="` + text + `">` + text + `</h2><span class="mw-editsection"><span>[</span><a href="/w/index.php?title=X&action=edit">edit</a><span>]</span></span></div>`
	}
	got := extractPage(t, `<html><body><div id="content">`+strings.Repeat(para, 3)+heading("History")+strings.Repeat(para, 3)+heading("Features")+strings.Repeat(para, 3)+`</div></body></html>`)
	for _, want := range []string{"## History", "## Features"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "edit") {
		t.Errorf("kept edit link:\n%s", got)
	}
}

// R-2: permalink anchors (¶, #) inside headings are noise in outlines.
// Fails if a same-page fragment link is rendered inside a heading.
func TestHeadingPermalinkIsDropped(t *testing.T) {
	got := markdown(t, `<h2>Parameters<a class="headerlink" href="#parameters">¶</a></h2><p>Text.</p>`)
	if !strings.Contains(got, "## Parameters\n") || strings.Contains(got, "¶") {
		t.Errorf("got:\n%s", got)
	}
}
