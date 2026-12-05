package extract

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ledongthuc/pdf"
)

// makePDF builds a minimal valid PDF with one page per entry of pages
// (each drawn as one line of Helvetica text; "" draws nothing, like a
// scanned page). trailerExtra is added to the trailer dictionary.
func makePDF(pages []string, trailerExtra string) []byte {
	var b strings.Builder
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	b.WriteString("%PDF-1.4\n")
	n := len(pages)
	kids := make([]string, n)
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i, text := range pages {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+2*i))
		// "|" separates words that are positioned individually without a
		// space character, as LaTeX does.
		stream := "q Q"
		if text != "" {
			stream = "BT /F1 12 Tf 72 720 Td"
			for i, word := range strings.Split(text, "|") {
				if i > 0 {
					stream += " 45 0 Td"
				}
				stream += fmt.Sprintf(" (%s) Tj", word)
			}
			stream += " ET"
		}
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R %s >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, trailerExtra, xref)
	return []byte(b.String())
}

// R-6: PDFs (papers, standards, datasheets) are common research sources.
// Fails if PDF text is not extracted or pages are not marked as sections.
func TestReadExtractsPDFText(t *testing.T) {
	page, err := Extract(makePDF([]string{"Hello PDF world", "Second page text"}, ""), "application/pdf", "https://example.org/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Page 1", "Hello PDF world", "## Page 2", "Second page text"} {
		if !strings.Contains(page.Text, want) {
			t.Errorf("missing %q in %q", want, page.Text)
		}
	}
}

// R-8: encrypted PDFs cannot be read; say so instead of returning garbage.
// Fails if an encrypted PDF is accepted or the error does not say why.
func TestReadRejectsEncryptedPDF(t *testing.T) {
	enc := "/Encrypt << /Filter /Standard /V 1 /R 2 /O <" + strings.Repeat("ab", 32) + "> /U <" + strings.Repeat("cd", 32) +
		"> /P -4 >> /ID [<" + strings.Repeat("01", 16) + "> <" + strings.Repeat("01", 16) + ">]"
	_, err := Extract(makePDF([]string{"Secret"}, enc), "application/pdf", "https://example.org/e.pdf")
	if err == nil || !strings.Contains(err.Error(), "encrypted") {
		t.Errorf("err = %v", err)
	}
}

// R-8: scanned PDFs have no text layer; OCR is out of scope.
// Fails if an image-only PDF returns empty text instead of an error.
func TestReadRejectsPDFWithoutText(t *testing.T) {
	_, err := Extract(makePDF([]string{"", ""}, ""), "application/pdf", "https://example.org/s.pdf")
	if err == nil || !strings.Contains(err.Error(), "no extractable text") {
		t.Errorf("err = %v", err)
	}
}

// R-8: page count is bounded to keep parsing time and output sane.
// Fails if a PDF over the page limit is parsed.
func TestPDFPageLimit(t *testing.T) {
	pages := make([]string, maxPDFPages+1)
	for i := range pages {
		pages[i] = "p"
	}
	_, err := Extract(makePDF(pages, ""), "application/pdf", "https://example.org/big.pdf")
	if err == nil || !strings.Contains(err.Error(), "pages") {
		t.Errorf("err = %v", err)
	}
}

// R-8, N-3: the parser runs on untrusted input; a crash in it must be an
// error, not a dead CLI. Fails if a parser panic escapes.
func TestPDFParserPanicIsError(t *testing.T) {
	orig := pdfPages
	t.Cleanup(func() { pdfPages = orig })
	pdfPages = func([]byte) ([]string, error) { panic("malformed xref") }
	_, err := Extract([]byte("%PDF-1.4 broken"), "application/pdf", "https://example.org/x.pdf")
	if err == nil || !strings.Contains(err.Error(), "cannot parse PDF") {
		t.Errorf("err = %v", err)
	}
}

// R-8: a pathological PDF must not hang the CLI.
// Fails if parsing is not abandoned after the time limit.
func TestPDFParseTimeLimit(t *testing.T) {
	orig, origLimit := pdfPages, pdfTimeLimit
	t.Cleanup(func() { pdfPages, pdfTimeLimit = orig, origLimit })
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	pdfPages = func([]byte) ([]string, error) { <-block; return nil, nil }
	pdfTimeLimit = 50 * time.Millisecond
	start := time.Now()
	_, err := Extract([]byte("%PDF-1.4 slow"), "application/pdf", "https://example.org/x.pdf")
	if err == nil || !strings.Contains(err.Error(), "time limit") || time.Since(start) > 2*time.Second {
		t.Errorf("err = %v after %v", err, time.Since(start))
	}
}

// R-6: LaTeX PDFs position each word separately and contain no spaces.
// Fails if such words are run together ("Helloworld").
func TestPDFWordsPositionedApartAreSpaced(t *testing.T) {
	page, err := Extract(makePDF([]string{"Hello|positioned|words"}, ""), "application/pdf", "https://example.org/t.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page.Text, "Hello positioned words") {
		t.Errorf("got %q", page.Text)
	}
}

// R-6: justified LaTeX lines have word gaps near 0.24 em while letters
// touch (kerning makes small negative gaps). Measurements from
// arxiv.org/pdf/1706.03762 page 3. Fails if tight word gaps are lost or
// kerned letters are split.
func TestPDFTightWordGapIsSpace(t *testing.T) {
	g := func(s string, x, w float64) pdf.Text { return pdf.Text{S: s, X: x, Y: 347.65, W: w, FontSize: 10.1} }
	got := layoutText([]pdf.Text{
		g("u", 292.75, 5.04), g("r", 297.79, 3.36), g("e", 301.15, 4.48), // "ure", then a 2.47 pt word gap
		g("u", 308.10, 5.04), g("s", 313.15, 3.92),
		g("o", 227.87, 5.04), g("v", 232.76, 5.04), g("e", 237.65, 4.48), // kerned: v→e gap -0.15 pt
	})
	if got != "ove ure us" {
		t.Errorf("got %q, want %q", got, "ove ure us")
	}
}

// R-6: the PDF library reports some line breaks as "\n" glyphs, even
// inside a line (seen around citations like "[11]" in arXiv papers).
// Lines are rebuilt from positions, so such glyphs must not break a
// line. Fails if "[11]" is split or empty lines appear.
func TestPDFNewlineGlyphsDoNotBreakLines(t *testing.T) {
	g := func(s string, x, y float64) pdf.Text { return pdf.Text{S: s, X: x, Y: y, W: 5, FontSize: 10} }
	got := layoutText([]pdf.Text{
		g("[", 424.7, 259.6), g("\n", 427, 259.6), g("1", 429.7, 259.6), g("1", 434.7, 259.6), g("\n", 437, 259.6), g("]", 439.7, 259.6),
		g("\n", 0, 250), g("x", 100, 248.7),
	})
	if got != "[11]\nx" {
		t.Errorf("got %q, want %q", got, "[11]\nx")
	}
}

// R-6: typeset PDFs use ligature glyphs; agents search for "first", not "ﬁrst".
// Fails if ligatures are not expanded.
func TestPDFLigaturesExpanded(t *testing.T) {
	g := func(s string, x float64) pdf.Text { return pdf.Text{S: s, X: x, Y: 100, W: 5, FontSize: 10} }
	if got := layoutText([]pdf.Text{g("The", 0), g("ﬁ", 20), g("rst", 25), g("ﬂ", 50), g("ow", 55)}); got != "The first flow" {
		t.Errorf("got %q", got)
	}
}
