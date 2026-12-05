// Package cli implements the searxng command line: argument parsing,
// commands and exit codes.
package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/RustyRaptor/searxng-cli/internal/extract"
	"github.com/RustyRaptor/searxng-cli/internal/fetch"
	"github.com/RustyRaptor/searxng-cli/internal/output"
	"github.com/RustyRaptor/searxng-cli/internal/searx"
)

// Version is printed by --version; cmd/searxng sets it from build flags.
var Version = "dev"

const usage = `Usage: searxng [--url URL] [--output FILE] search QUERY [options]
       searxng [--output FILE] read URL [--max-chars N]
Search options: --limit 5 (1..100), --page 1, --language en,
                --time-range day|month|year, --safesearch 0|1|2
Read options: --max-chars 12000
Global: --url (or SEARXNG_URL; default http://localhost:8080), --output, --version
Flags may appear before or after the query. Use -- before dash-prefixed queries.
Success JSON goes to stdout; failures return JSON on stderr and exit 1.`

type options struct {
	base, language, timeRange, safe, output string
	limit, page, maxChars                   int
}

// Run executes a single command without changing process-global state.
// It returns the process exit code.
func Run(args []string, out, errOut io.Writer) int {
	fail := func(message string) int {
		_ = json.NewEncoder(errOut).Encode(map[string]string{"error": message})
		return 1
	}
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintln(out, "searxng "+Version)
		return 0
	}
	if wantsHelp(args) {
		fmt.Fprintln(out, usage)
		return 0
	}
	o, pos, err := parse(args)
	if err != nil {
		return fail(err.Error())
	}
	var result any
	if pos[0] == "search" {
		result, err = search(o, pos[1])
	} else {
		result, err = read(o, pos[1])
	}
	if err != nil {
		return fail(err.Error())
	}
	encoded, err := output.JSON(result)
	if err != nil {
		return fail("cannot encode output")
	}
	if o.output != "" {
		if err = output.WritePrivate(o.output, encoded); err != nil {
			return fail("cannot safely write output file")
		}
		if err = json.NewEncoder(out).Encode(map[string]string{"output": o.output}); err != nil {
			return fail("output failed")
		}
	} else if _, err = out.Write(encoded); err != nil {
		return fail("output failed")
	}
	return 0
}

func wantsHelp(args []string) bool {
	if len(args) == 0 {
		return true
	}
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			return true
		}
	}
	return false
}

// parse accepts flags before or after positionals and validates them
// before any network access.
func parse(args []string) (options, []string, error) {
	fs := flag.NewFlagSet("searxng", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o := options{}
	defaultURL := os.Getenv("SEARXNG_URL")
	if defaultURL == "" {
		defaultURL = "http://localhost:8080"
	}
	fs.StringVar(&o.base, "url", defaultURL, "SearXNG instance URL")
	fs.StringVar(&o.output, "output", "", "Save JSON privately to a file")
	fs.IntVar(&o.limit, "limit", 5, "Maximum search results (1..100)")
	fs.IntVar(&o.page, "page", 1, "Search page")
	fs.StringVar(&o.language, "language", "en", "Search language")
	fs.StringVar(&o.timeRange, "time-range", "", "day, month, or year")
	fs.StringVar(&o.safe, "safesearch", "0", "0, 1, or 2")
	fs.IntVar(&o.maxChars, "max-chars", 12000, "Maximum extracted Unicode characters")
	var flags, positionals []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && a != "--help" && a != "-h" && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			positionals = append(positionals, a)
		}
	}
	if err := fs.Parse(append(flags, positionals...)); err != nil {
		return o, nil, fmt.Errorf("invalid arguments")
	}
	pos := fs.Args()
	if len(pos) != 2 || (pos[0] != "search" && pos[0] != "read") {
		return o, nil, fmt.Errorf("expected search QUERY or read URL")
	}
	if o.limit < 1 || o.limit > 100 || o.page < 1 || o.maxChars < 1 {
		return o, nil, fmt.Errorf("limit must be 1..100; page and max-chars must be positive")
	}
	if o.timeRange != "" && o.timeRange != "day" && o.timeRange != "month" && o.timeRange != "year" {
		return o, nil, fmt.Errorf("invalid time-range")
	}
	if o.safe != "0" && o.safe != "1" && o.safe != "2" {
		return o, nil, fmt.Errorf("invalid safesearch")
	}
	return o, pos, nil
}

func search(o options, query string) (any, error) {
	p := searx.Params{Query: query, Page: o.page, Language: o.language, SafeSearch: o.safe, TimeRange: o.timeRange}
	target, err := searx.SearchURL(o.base, p)
	if err != nil {
		return nil, err
	}
	resp, err := fetch.Get(target)
	if err != nil {
		return nil, err
	}
	return searx.Parse(resp.Body, p, o.limit)
}

func read(o options, target string) (any, error) {
	resp, err := fetch.Get(target)
	if err != nil {
		return nil, err
	}
	page, err := extract.Extract(resp.Body, resp.ContentType, resp.FinalURL)
	if err != nil {
		return nil, err
	}
	text := page.Text
	runes := []rune(text)
	truncated := len(runes) > o.maxChars
	if truncated {
		text = string(runes[:o.maxChars])
	}
	result := map[string]any{"url": resp.FinalURL, "requested_url": target, "text": text, "truncated": truncated, "chars_total": len(runes)}
	fields := map[string]string{
		"title": page.Title, "byline": page.Byline, "site_name": page.SiteName,
		"canonical_url": page.CanonicalURL, "content_type": extract.MediaType(resp.ContentType),
	}
	for k, v := range fields {
		if v != "" {
			result[k] = v
		}
	}
	for k, v := range map[string]time.Time{"published": page.Published, "modified": page.Modified} {
		if !v.IsZero() {
			result[k] = v.Format(time.RFC3339)
		}
	}
	return result, nil
}
