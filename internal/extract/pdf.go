package extract

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

// maxPDFPages is the largest PDF page count that is parsed (R-8).
const maxPDFPages = 500

// pdfTimeLimit bounds PDF parsing time (R-8).
var pdfTimeLimit = 20 * time.Second

// pdfPages returns the text of each page. It is a variable so tests can
// simulate parser panics and hangs.
var pdfPages = func(body []byte) ([]string, error) {
	r, err := pdf.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		if errors.Is(err, pdf.ErrInvalidPassword) || strings.Contains(err.Error(), "encrypt") {
			return nil, fmt.Errorf("encrypted PDF is not supported")
		}
		return nil, fmt.Errorf("cannot parse PDF")
	}
	n := r.NumPage()
	if n > maxPDFPages {
		return nil, fmt.Errorf("PDF has %d pages; the limit is %d", n, maxPDFPages)
	}
	pages := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			pages = append(pages, "")
			continue
		}
		pages = append(pages, layoutText(p.Content().Text))
	}
	return pages, nil
}

// layoutText rebuilds lines from positioned glyphs: glyphs on the same
// baseline form a line (top to bottom), and a horizontal gap wider than
// 0.15 em becomes a space (word gaps in justified text go down to about
// 0.2 em; letter gaps are near zero). PDFs from LaTeX position
// words individually and contain no space characters.
func layoutText(glyphs []pdf.Text) string {
	var gs []pdf.Text
	for _, g := range glyphs {
		// The library reports some line breaks as glyphs, even mid-line;
		// lines are rebuilt from positions instead.
		g.S = glyphFixes.Replace(g.S)
		if g.S != "" {
			gs = append(gs, g)
		}
	}
	sort.SliceStable(gs, func(i, j int) bool { return gs[i].Y > gs[j].Y })
	var lines [][]pdf.Text
	for _, g := range gs {
		if n := len(lines); n > 0 && math.Abs(lines[n-1][0].Y-g.Y) <= sameLine(lines[n-1][0], g) {
			lines[n-1] = append(lines[n-1], g)
			continue
		}
		lines = append(lines, []pdf.Text{g})
	}
	out := make([]string, len(lines))
	for i, line := range lines {
		sort.SliceStable(line, func(a, b int) bool { return line[a].X < line[b].X })
		var b strings.Builder
		for k, g := range line {
			if k > 0 {
				prev := line[k-1]
				if g.X-(prev.X+prev.W) > 0.15*max(prev.FontSize, 1) && !strings.HasSuffix(prev.S, " ") && !strings.HasPrefix(g.S, " ") {
					b.WriteString(" ")
				}
			}
			b.WriteString(g.S)
		}
		out[i] = strings.TrimSpace(b.String())
	}
	return strings.Join(out, "\n")
}

// glyphFixes drops line-break glyphs and expands typographic ligatures.
var glyphFixes = strings.NewReplacer("\n", "", "\r", "",
	"ﬀ", "ff", "ﬁ", "fi", "ﬂ", "fl", "ﬃ", "ffi", "ﬄ", "ffl", "ﬅ", "st", "ﬆ", "st")

// sameLine is the baseline tolerance for two glyphs.
func sameLine(a, b pdf.Text) float64 {
	return 0.5 * max(min(a.FontSize, b.FontSize), 1)
}

// extractPDF returns the PDF's text with one "## Page N" heading per page,
// so outlines and sections work on PDFs too. Parser panics and runs over
// pdfTimeLimit are errors.
func extractPDF(body []byte) (*Page, error) {
	type result struct {
		pages []string
		err   error
	}
	done := make(chan result, 1)
	parse, limit := pdfPages, pdfTimeLimit // read once: the goroutine may outlive this call
	go func() {
		defer func() {
			if recover() != nil {
				done <- result{err: fmt.Errorf("cannot parse PDF")}
			}
		}()
		pages, err := parse(body)
		done <- result{pages, err}
	}()
	var r result
	select {
	case r = <-done:
	case <-time.After(limit):
		return nil, fmt.Errorf("PDF parsing exceeded the time limit (%s)", limit)
	}
	if r.err != nil {
		return nil, r.err
	}
	var parts []string
	hasText := false
	for i, text := range r.pages {
		text = strings.TrimSpace(text)
		hasText = hasText || text != ""
		parts = append(parts, fmt.Sprintf("## Page %d\n\n%s", i+1, text))
	}
	if !hasText {
		return nil, fmt.Errorf("PDF has no extractable text (scanned or image-only; OCR is not supported)")
	}
	return &Page{Text: strings.Join(parts, "\n\n")}, nil
}
