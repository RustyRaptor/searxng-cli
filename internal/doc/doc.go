// Package doc is the document model for read output: Markdown text with a
// heading index, and the views over it (outline, section, offset window).
package doc

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Heading is one Markdown heading. Offset and Length are in Unicode code
// points; Length runs to the next heading of the same or a higher level.
type Heading struct {
	Index  int    `json:"index"`
	Level  int    `json:"level"`
	Text   string `json:"text"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}

// Document is extracted text with its heading index.
type Document struct {
	Text     string
	Headings []Heading
}

// New indexes the ATX headings ("## Title") of Markdown text, ignoring
// lines inside fenced code blocks.
func New(text string) *Document {
	d := &Document{Text: text}
	total := utf8.RuneCountInString(text)
	offset := 0
	fence := ""
	for _, line := range strings.SplitAfter(text, "\n") {
		trimmed := strings.TrimRight(line, "\n")
		switch {
		case fence != "":
			if strings.HasPrefix(strings.TrimSpace(trimmed), fence) {
				fence = ""
			}
		case strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~"):
			fence = trimmed[:3]
			for len(fence) < len(trimmed) && trimmed[len(fence)] == fence[0] {
				fence = trimmed[:len(fence)+1]
			}
		default:
			if level, title := heading(trimmed); level > 0 {
				d.Headings = append(d.Headings, Heading{Index: len(d.Headings) + 1, Level: level, Text: title, Offset: offset})
			}
		}
		offset += utf8.RuneCountInString(line)
	}
	for i := range d.Headings {
		end := total
		for _, next := range d.Headings[i+1:] {
			if next.Level <= d.Headings[i].Level {
				end = next.Offset
				break
			}
		}
		d.Headings[i].Length = end - d.Headings[i].Offset
	}
	return d
}

// heading parses an ATX heading line; level 0 means it is not one.
func heading(line string) (int, string) {
	level := 0
	for level < len(line) && line[level] == '#' {
		level++
	}
	if level == 0 || level > 6 || level >= len(line) || line[level] != ' ' {
		return 0, ""
	}
	return level, strings.TrimSpace(line[level:])
}

// Section returns the heading selected by sel (an outline index, or a
// case-insensitive heading text: an exact match first, else a unique
// substring match) and its text, subsections included. An unknown or
// ambiguous selector is an error that lists the candidates.
func (d *Document) Section(sel string) (Heading, string, error) {
	if n, err := strconv.Atoi(sel); err == nil {
		if n < 1 || n > len(d.Headings) {
			return Heading{}, "", fmt.Errorf("section %d out of range (1..%d)", n, len(d.Headings))
		}
		return d.Headings[n-1], d.slice(d.Headings[n-1]), nil
	}
	want := strings.ToLower(strings.TrimSpace(sel))
	var exact, partial []Heading
	for _, h := range d.Headings {
		switch text := strings.ToLower(h.Text); {
		case text == want:
			exact = append(exact, h)
		case strings.Contains(text, want):
			partial = append(partial, h)
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = partial
	}
	switch len(matches) {
	case 1:
		return matches[0], d.slice(matches[0]), nil
	case 0:
		return Heading{}, "", fmt.Errorf("no section matches %q; sections: %s", sel, list(d.Headings))
	default:
		return Heading{}, "", fmt.Errorf("section %q is ambiguous; candidates: %s", sel, list(matches))
	}
}

func (d *Document) slice(h Heading) string {
	return string([]rune(d.Text)[h.Offset : h.Offset+h.Length])
}

// list renders headings as "1: Title, 2: Other" (at most 50).
func list(hs []Heading) string {
	parts := make([]string, 0, min(len(hs), 50))
	for _, h := range hs[:min(len(hs), 50)] {
		parts = append(parts, fmt.Sprintf("%d: %s", h.Index, h.Text))
	}
	if len(hs) > 50 {
		parts = append(parts, fmt.Sprintf("… %d more", len(hs)-50))
	}
	return strings.Join(parts, ", ")
}

// Window returns up to limit code points of text starting at offset, and
// the offset to continue from (0 when the end was reached).
func Window(text string, offset, limit int) (string, int, error) {
	runes := []rune(text)
	if offset < 0 || offset > len(runes) {
		return "", 0, fmt.Errorf("offset %d outside the text (0..%d)", offset, len(runes))
	}
	end := min(offset+limit, len(runes))
	next := 0
	if end < len(runes) {
		next = end
	}
	return string(runes[offset:end]), next, nil
}
