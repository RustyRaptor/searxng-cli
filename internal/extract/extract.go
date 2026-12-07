// Package extract turns fetched pages into readable text.
package extract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	readability "codeberg.org/readeck/go-readability/v2"
	"golang.org/x/net/html"
)

// Page is the readable content of a fetched document and its metadata.
// Empty strings and zero times mean "unknown".
type Page struct {
	Text      string
	Title     string
	Byline    string
	SiteName  string
	Published time.Time
	Modified  time.Time
	// CanonicalURL is the absolute <link rel="canonical"> target, if any.
	CanonicalURL string
}

// Extract returns the readable content of body. HTML is reduced to its
// article content with links and tables kept; other content types are
// returned as is.
func Extract(body []byte, contentType, finalURL string) (*Page, error) {
	mt := MediaType(contentType)
	if mt == "" {
		mt = MediaType(http.DetectContentType(body))
	}
	switch {
	case mt == "text/html" || mt == "application/xhtml+xml":
		return extractHTML(body, finalURL)
	case mt == "application/json" || strings.HasSuffix(mt, "+json"):
		var b bytes.Buffer
		if json.Indent(&b, body, "", "  ") != nil {
			return &Page{Text: string(body)}, nil
		}
		return &Page{Text: b.String()}, nil
	case strings.HasPrefix(mt, "text/"), mt == "application/xml", strings.HasSuffix(mt, "+xml"),
		mt == "application/yaml", mt == "application/x-yaml":
		return &Page{Text: string(body)}, nil
	case mt == "application/pdf":
		if !bytes.HasPrefix(body, []byte("%PDF-")) {
			return nil, fmt.Errorf("content declared as PDF is not a PDF")
		}
		return extractPDF(body)
	}
	return nil, fmt.Errorf("unsupported content type %s", mt)
}

// MediaType returns the lower-case media type of a Content-Type header
// without parameters, or "" when there is none.
func MediaType(header string) string {
	if t, _, err := mime.ParseMediaType(header); err == nil {
		return t
	}
	t, _, _ := strings.Cut(header, ";")
	return strings.ToLower(strings.TrimSpace(t))
}

func extractHTML(body []byte, finalURL string) (*Page, error) {
	pageURL, _ := url.Parse(finalURL)
	doc, parseErr := html.Parse(bytes.NewReader(body))
	if parseErr != nil {
		return nil, fmt.Errorf("cannot parse page")
	}
	// When the page marks its content with <main>, tag everything outside
	// it, so we can tell whether readability's choice stays inside <main>.
	unwrapHeadings(doc)
	mains := find(doc, "main")
	if len(mains) > 0 {
		markOutside(doc, mains[0])
	}
	src := body
	var b bytes.Buffer
	if html.Render(&b, doc) == nil {
		src = b.Bytes()
	}
	article, extractErr := readable(bytes.NewReader(src), pageURL)
	page := &Page{CanonicalURL: canonical(doc, pageURL)}
	page.Text = semanticText(doc, pageURL)
	if extractErr == nil {
		page.Title, page.Byline, page.SiteName = article.Title(), article.Byline(), article.SiteName()
		page.Published, _ = article.PublishedTime()
		page.Modified, _ = article.ModifiedTime()
	}
	// Content: whole-page readability if it stays inside <main>, else
	// readability on <main> alone. On listing pages (several <article>s,
	// no <main>) all articles win when readability kept clearly less.
	content, contentErr := article, extractErr
	if len(mains) > 0 && (contentErr != nil || content.Node == nil || hasClass(content.Node, outsideMain)) {
		var b bytes.Buffer
		if html.Render(&b, mains[0]) == nil {
			content, contentErr = readable(&b, pageURL)
		}
	}
	if contentErr == nil && content.Node != nil {
		text := renderText(content.Node, pageURL)
		listing := len(mains) == 0 && len(find(doc, "article")) > 1
		if !listing || 5*utf8.RuneCountInString(text) >= 4*utf8.RuneCountInString(page.Text) {
			page.Text = text
		}
	}
	return page, nil
}

// unwrapHeadings replaces each <div> that holds one heading plus only
// empty decoration (anchor links, icons) with the heading itself, because
// readability deletes such short divs and the heading with them.
func unwrapHeadings(doc *html.Node) {
	var divs []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "div" && soleHeading(n) != nil {
			divs = append(divs, n)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	for _, div := range divs {
		h := soleHeading(div)
		div.RemoveChild(h)
		div.Parent.InsertBefore(h, div)
		div.Parent.RemoveChild(div)
	}
}

// soleHeading returns div's only heading child if the other children
// are decoration: at most maxDecoration characters of text in total
// (anchor icons, Wikipedia's "[edit]").
func soleHeading(div *html.Node) *html.Node {
	const maxDecoration = 10
	var heading *html.Node
	decoration := 0
	for c := div.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && len(c.Data) == 2 && c.Data[0] == 'h' && c.Data[1] >= '1' && c.Data[1] <= '6' {
			if heading != nil {
				return nil
			}
			heading = c
			continue
		}
		decoration += utf8.RuneCountInString(strings.TrimSpace(textOf(c)))
	}
	if decoration > maxDecoration {
		return nil
	}
	return heading
}

// textOf returns the concatenated text below n.
func textOf(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(textOf(c))
	}
	return b.String()
}

// outsideMain is the class markOutside adds to elements outside <main>.
const outsideMain = "searxng-cli-outside-main"

// markOutside adds the outsideMain class to every element that neither is,
// contains nor lies inside main. It reports whether n is or contains main.
func markOutside(n, main *html.Node) bool {
	if n == main {
		return true
	}
	contains := false
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if markOutside(c, main) {
			contains = true
		}
	}
	if !contains && n.Type == html.ElementNode {
		for i, a := range n.Attr {
			if a.Key == "class" {
				n.Attr[i].Val = a.Val + " " + outsideMain
				return false
			}
		}
		n.Attr = append(n.Attr, html.Attribute{Key: "class", Val: outsideMain})
	}
	return contains
}

// hasClass reports whether n or a descendant has the class.
func hasClass(n *html.Node, class string) bool {
	if n.Type == html.ElementNode && slices.Contains(strings.Fields(attr(n, "class")), class) {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if hasClass(c, class) {
			return true
		}
	}
	return false
}

func readable(r io.Reader, pageURL *url.URL) (readability.Article, error) {
	parser := readability.NewParser()
	parser.KeepClasses = true // code language classes (language-go)
	return parser.Parse(r, pageURL)
}

// semanticText is the fallback content (R-7): <main>, else all top-level
// <article> elements, else the cleaned <body>.
func semanticText(doc *html.Node, base *url.URL) string {
	if main := find(doc, "main"); len(main) > 0 {
		return renderText(main[0], base)
	}
	if articles := find(doc, "article"); len(articles) > 0 {
		parts := make([]string, len(articles))
		for i, a := range articles {
			parts[i] = renderText(a, base)
		}
		return strings.Join(parts, "\n\n")
	}
	if body := find(doc, "body"); len(body) > 0 {
		return renderText(body[0], base)
	}
	return renderText(doc, base)
}

// find returns the outermost elements named tag, in document order
// (it does not descend into a match).
func find(n *html.Node, tag string) []*html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return []*html.Node{n}
	}
	var found []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		found = append(found, find(c, tag)...)
	}
	return found
}

// canonical returns the absolute HTTP(S) target of the first
// <link rel="canonical">, or "".
func canonical(n *html.Node, base *url.URL) string {
	if n.Type == html.ElementNode && n.Data == "link" {
		var rel, href string
		for _, a := range n.Attr {
			switch a.Key {
			case "rel":
				rel = a.Val
			case "href":
				href = a.Val
			}
		}
		for _, r := range strings.Fields(strings.ToLower(rel)) {
			if r != "canonical" {
				continue
			}
			if u, err := url.Parse(strings.TrimSpace(href)); err == nil {
				u = base.ResolveReference(u)
				if u.Scheme == "http" || u.Scheme == "https" {
					return u.String()
				}
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := canonical(c, base); found != "" {
			return found
		}
	}
	return ""
}

// renderText renders root as Markdown: block elements are separated by
// blank lines, inline whitespace is collapsed, links are absolute.
func renderText(root *html.Node, base *url.URL) string {
	return strings.NewReplacer(indent, " ", verbatim, "").Replace(normalize(render(root, base)))
}

// verbatim starts every line of preformatted text so normalize neither
// trims its indentation nor drops its blank lines.
const verbatim = "\x01"

// indent marks intentional leading space (list nesting, code) that
// normalize must keep; the HTML parser never produces NUL.
const indent = "\x00"

func render(n *html.Node, base *url.URL) string {
	switch n.Type {
	case html.TextNode:
		return collapse(n.Data)
	case html.ElementNode:
		switch n.Data {
		case "script", "style", "nav", "footer", "header", "aside", "noscript", "head":
			return ""
		}
	}
	if n.Type == html.ElementNode {
		switch n.Data {
		case "ul", "ol":
			return renderList(n, base)
		case "table":
			return renderTable(n, base)
		case "pre":
			return renderPre(n)
		}
	}
	inner := renderChildren(n, base)
	if n.Type != html.ElementNode {
		return inner
	}
	switch n.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		level := int(n.Data[1] - '0')
		return "\n\n" + strings.Repeat("#", level) + " " + oneLine(inner) + "\n\n"
	case "p", "div", "section", "article", "main":
		return "\n\n" + inner + "\n\n"
	case "li":
		return "\n" + inner + "\n"
	case "br":
		return "\n"
	case "code":
		if c := oneLine(inner); c != "" {
			return "`" + c + "`"
		}
	case "a":
		// Drop image links without text and permalink anchors (¶, #, §).
		if !strings.ContainsFunc(inner, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) &&
			(oneLine(inner) == "" || strings.HasPrefix(attr(n, "href"), "#")) {
			return ""
		}
		if href := attr(n, "href"); href != "" {
			if u, err := url.Parse(href); err == nil {
				u = base.ResolveReference(u)
				if u.Scheme == "http" || u.Scheme == "https" {
					return "[" + oneLine(inner) + "](" + u.String() + ")"
				}
			}
		}
	}
	return inner
}

func renderChildren(n *html.Node, base *url.URL) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(render(c, base))
	}
	return b.String()
}

// renderList renders <ul>/<ol> items as "- " / "N. " lines; an item's
// further lines (nested lists) are indented under its text.
func renderList(n *html.Node, base *url.URL) string {
	var lines []string
	num := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || c.Data != "li" {
			continue
		}
		num++
		marker := "- "
		if n.Data == "ol" {
			marker = fmt.Sprintf("%d. ", num)
		}
		pad := strings.Repeat(indent, len(marker))
		for i, line := range strings.Split(normalize(renderChildren(c, base)), "\n") {
			switch {
			case line == "":
			case i == 0:
				lines = append(lines, marker+line)
			default:
				lines = append(lines, pad+line)
			}
		}
	}
	return "\n\n" + strings.Join(lines, "\n") + "\n\n"
}

// renderTable renders a table as a Markdown table; the first row is the
// header and short rows are padded.
func renderTable(n *html.Node, base *url.URL) string {
	var rows [][]string
	var collect func(*html.Node)
	collect = func(p *html.Node) {
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			switch c.Data {
			case "thead", "tbody", "tfoot":
				collect(c)
			case "tr":
				var row []string
				for cell := c.FirstChild; cell != nil; cell = cell.NextSibling {
					if cell.Type == html.ElementNode && (cell.Data == "th" || cell.Data == "td") {
						text := oneLine(strings.ReplaceAll(normalize(renderChildren(cell, base)), indent, " "))
						row = append(row, strings.ReplaceAll(text, "|", `\|`))
					}
				}
				if len(row) > 0 {
					rows = append(rows, row)
				}
			}
		}
	}
	collect(n)
	if len(rows) == 0 {
		return ""
	}
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	line := func(cells []string) string {
		for len(cells) < cols {
			cells = append(cells, "")
		}
		return "| " + strings.Join(cells, " | ") + " |"
	}
	out := []string{line(rows[0]), line(slices.Repeat([]string{"---"}, cols))}
	for _, r := range rows[1:] {
		out = append(out, line(r))
	}
	return "\n\n" + strings.Join(out, "\n") + "\n\n"
}

// renderPre renders preformatted text as a fenced code block, with the
// language from a "language-*" or "lang-*" class on <pre> or <code>.
func renderPre(n *html.Node) string {
	var raw strings.Builder
	var lang string
	var walk func(*html.Node)
	walk = func(c *html.Node) {
		if c.Type == html.TextNode {
			raw.WriteString(c.Data)
		}
		if c.Type == html.ElementNode && lang == "" {
			for _, class := range strings.Fields(attr(c, "class")) {
				if l, ok := strings.CutPrefix(class, "language-"); ok {
					lang = l
				} else if l, ok := strings.CutPrefix(class, "lang-"); ok {
					lang = l
				}
			}
		}
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			walk(k)
		}
	}
	walk(n)
	code := strings.Trim(raw.String(), "\n")
	fence := "```"
	for strings.Contains(code, fence) {
		fence += "`"
	}
	lines := strings.Split(code, "\n")
	for i, l := range lines {
		lines[i] = verbatim + l
	}
	return "\n\n" + fence + lang + "\n" + strings.Join(lines, "\n") + "\n" + fence + "\n\n"
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// collapse replaces each run of whitespace with one space.
func collapse(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}

// oneLine trims s and joins its lines with spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// normalize trims every line and keeps at most one blank line in a row.
func normalize(s string) string {
	var out []string
	blank := false
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			blank = len(out) > 0
			continue
		}
		if blank {
			out = append(out, "")
			blank = false
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
