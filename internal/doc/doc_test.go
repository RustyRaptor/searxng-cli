package doc

import (
	"reflect"
	"strings"
	"testing"
)

const sample = "Intro text.\n\n## Install\n\nRun it.\n\n### Linux\n\nUse the package.\n\n```sh\n# not a heading\n```\n\n## Usage\n\nCall it."

// R-3: an outline lets the agent pick a section without reading the page.
// Fails if headings, levels, code-point offsets or section lengths are
// wrong, or a "#" line inside a code fence counts as a heading.
func TestOutlineListsHeadingsWithOffsets(t *testing.T) {
	d := New(sample)
	off := func(s string) int { return runeIndex(sample, s) }
	want := []Heading{
		{Index: 1, Level: 2, Text: "Install", Offset: off("## Install"), Length: off("## Usage") - off("## Install")},
		{Index: 2, Level: 3, Text: "Linux", Offset: off("### Linux"), Length: off("## Usage") - off("### Linux")},
		{Index: 3, Level: 2, Text: "Usage", Offset: off("## Usage"), Length: len([]rune(sample)) - off("## Usage")},
	}
	if !reflect.DeepEqual(d.Headings, want) {
		t.Errorf("headings\n got %+v\nwant %+v", d.Headings, want)
	}
}

// runeIndex is the code-point offset of the first sub in s.
func runeIndex(s, sub string) int {
	for i := range s {
		if len(s[i:]) >= len(sub) && s[i:i+len(sub)] == sub {
			return len([]rune(s[:i]))
		}
	}
	return -1
}

// R-4: one section by outline index, including its subsections.
// Fails if the wrong section is chosen or the text is cut at a subheading.
func TestSectionByIndex(t *testing.T) {
	h, text, err := New(sample).Section("1")
	if err != nil {
		t.Fatal(err)
	}
	want := "## Install\n\nRun it.\n\n### Linux\n\nUse the package.\n\n```sh\n# not a heading\n```\n\n"
	if h.Text != "Install" || text != want {
		t.Errorf("got %q %q", h.Text, text)
	}
}

// R-4: agents usually know the heading's name, not its number.
// Fails if matching is case-sensitive or needs the whole heading.
func TestSectionByHeadingText(t *testing.T) {
	d := New("## Getting started\n\nA.\n\n## Installation on Linux\n\nB.\n")
	for _, sel := range []string{"installation on linux", "Installation"} {
		h, text, err := d.Section(sel)
		if err != nil {
			t.Fatalf("%q: %v", sel, err)
		}
		if h.Index != 2 || text != "## Installation on Linux\n\nB.\n" {
			t.Errorf("%q: got %d %q", sel, h.Index, text)
		}
	}
}

// R-4: a section ends at the next heading of the same or a higher level.
// Fails if a level-3 section runs into the following level-2 section.
func TestSectionStopsAtSameLevelHeading(t *testing.T) {
	_, text, err := New(sample).Section("Linux")
	if err != nil {
		t.Fatal(err)
	}
	if text != "### Linux\n\nUse the package.\n\n```sh\n# not a heading\n```\n\n" {
		t.Errorf("got %q", text)
	}
}

// R-4: guessing is worse than asking. Fails if an ambiguous or unknown
// selector returns some section instead of an error naming the candidates.
func TestSectionAmbiguousListsCandidates(t *testing.T) {
	d := New("## Install on Linux\n\nA.\n\n## Install on macOS\n\nB.\n\n## Usage\n\nC.\n")
	_, _, err := d.Section("install")
	if err == nil || !strings.Contains(err.Error(), "1: Install on Linux") || !strings.Contains(err.Error(), "2: Install on macOS") || strings.Contains(err.Error(), "Usage") {
		t.Errorf("ambiguous: %v", err)
	}
	_, _, err = d.Section("Windows")
	if err == nil || !strings.Contains(err.Error(), "3: Usage") {
		t.Errorf("missing: %v", err)
	}
	if _, _, err = d.Section("9"); err == nil {
		t.Error("out-of-range index accepted")
	}
}

// R-5: long pages are read in windows. Fails if the window starts or
// ends in the wrong place or next does not continue exactly where it stopped.
func TestOffsetWindowAndNextOffset(t *testing.T) {
	text, next, err := Window("abcdefghij", 2, 5)
	if err != nil || text != "cdefg" || next != 7 {
		t.Fatalf("got %q %d %v", text, next, err)
	}
	text, next, _ = Window("abcdefghij", next, 5)
	if text != "hij" || next != 0 {
		t.Errorf("continuation: got %q %d", text, next)
	}
}

// R-5: offsets are code points, like chars_total and --max-chars.
// Fails if offsets count bytes and split multi-byte characters.
func TestOffsetCountsCodePoints(t *testing.T) {
	text, next, err := Window("é界🙂abc", 1, 2)
	if err != nil || text != "界🙂" || next != 3 {
		t.Errorf("got %q %d %v", text, next, err)
	}
}

// R-5: the end must be unambiguous. Fails if next points past the end,
// or an offset beyond the text is silently accepted.
func TestNoNextOffsetAtEnd(t *testing.T) {
	if text, next, err := Window("abc", 0, 3); err != nil || text != "abc" || next != 0 {
		t.Errorf("exact fit: got %q %d %v", text, next, err)
	}
	if _, _, err := Window("abc", 4, 3); err == nil {
		t.Error("offset beyond end accepted")
	}
}
