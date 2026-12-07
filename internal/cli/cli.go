// Package cli implements the searxng command line: argument parsing,
// commands and exit codes.
package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/RustyRaptor/searxng-cli/internal/cache"
	"github.com/RustyRaptor/searxng-cli/internal/doc"
	"github.com/RustyRaptor/searxng-cli/internal/extract"
	"github.com/RustyRaptor/searxng-cli/internal/fetch"
	"github.com/RustyRaptor/searxng-cli/internal/output"
	"github.com/RustyRaptor/searxng-cli/internal/searx"
)

// Version is printed by --version; cmd/searxng sets it from build flags.
var Version = "dev"

const usage = `Usage: searxng [--url URL] [--output FILE] search QUERY [options]
       searxng [--output FILE] read URL [--outline | --section X] [--offset N] [--max-chars N]
       searxng [--url URL] doctor              check the instance (exit 1 if a check fails)
       searxng [--url URL] engines [--category C]   enabled engines and categories
Search options: --limit 5 (1..100, after merging pages), --page 1,
                --pages 1 (1..5 consecutive pages, fetched together;
                duplicates merged, failed pages listed in failed_pages),
                --language en,
                --time-range day|week|month|year, --safesearch 0|1|2,
                --categories LIST (e.g. it,science), --engines LIST,
                --detail compact|full (full adds answers, infoboxes,
                suggestions, corrections, number_of_results)
                --strict (exit 2 when there are no results)
                Results carry engines, score and category when known.
Read options: --max-chars 12000 (Unicode characters per call)
              --outline       headings only: index, level, text, offset, length
              --section X     one section: outline index or heading text
              --offset N      start at character N; when more text remains,
                              next_offset is the value for the next call
Search output: --fields LIST keeps only those result fields
                (title,url,content,publishedDate,engines,score,category)
Cache (off by default): --cache (or SEARXNG_CACHE=1), --no-cache (wins),
        --cache-ttl 1h (max 168h); answers with engine errors or failed
        pages are not cached; cached output has cache.hit and stored_at.
        searxng cache status | cache clear
Global: --url (or SEARXNG_URL; default http://localhost:8080), --output,
        --format json|toon|lines (or SEARXNG_FORMAT; default json):
          json  one line (--pretty indents), toon  TOON v4.4 with tabular
          results, lines  header + one line per result / Markdown text
        --version
Flags may appear before or after the query. Use -- before dash-prefixed queries.
Output goes to stdout; failures are always JSON on stderr with exit 1.`

type options struct {
	base, language, timeRange, safe, output, section string
	categories, engines, detail, fields, format      string
	category                                         string
	limit, page, pages, maxChars, offset             int
	outline, pretty, strict, cache, noCache          bool
	cacheTTL                                         time.Duration
}

func firstOr(pos []string) string {
	if len(pos) == 0 {
		return ""
	}
	return pos[0]
}

// isBool reports whether arg names a boolean flag, which takes no value.
func isBool(fs *flag.FlagSet, arg string) bool {
	f := fs.Lookup(strings.TrimLeft(arg, "-"))
	if f == nil {
		return false
	}
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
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
	code := 0
	switch pos[0] {
	case "search":
		var res *searx.Result
		if res, err = search(o, pos[1]); err == nil {
			result = res
			if o.strict && len(res.Results) == 0 {
				code = 2
			}
		}
	case "read":
		result, err = read(o, pos[1])
	case "doctor":
		report := doctor(o)
		result = report
		if !report.OK {
			code = 1
		}
	case "engines":
		result, err = engines(o)
	case "cache":
		result, err = cacheCommand(o, pos[1])
	}
	if err != nil {
		return fail(err.Error())
	}
	var encoded []byte
	switch o.format {
	case "toon":
		encoded, err = output.TOON(result)
	case "lines":
		encoded, err = output.Lines(result)
	default:
		encoded, err = output.JSON(result, o.pretty)
	}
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
	return code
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
	fs.IntVar(&o.pages, "pages", 1, "Number of consecutive result pages (1..5)")
	fs.StringVar(&o.language, "language", "en", "Search language")
	fs.StringVar(&o.timeRange, "time-range", "", "day, week, month, or year")
	fs.StringVar(&o.categories, "categories", "", "Comma-separated SearXNG categories")
	fs.StringVar(&o.engines, "engines", "", "Comma-separated SearXNG engines")
	fs.StringVar(&o.detail, "detail", "compact", "compact or full")
	fs.StringVar(&o.fields, "fields", "", "Comma-separated result fields to keep")
	fs.BoolVar(&o.pretty, "pretty", false, "Indent JSON output")
	fs.BoolVar(&o.strict, "strict", false, "Exit 2 when a search returns no results")
	fs.BoolVar(&o.cache, "cache", false, "Use the persistent cache (or SEARXNG_CACHE=1)")
	fs.BoolVar(&o.noCache, "no-cache", false, "Never use the cache (wins over --cache)")
	fs.DurationVar(&o.cacheTTL, "cache-ttl", defaultCacheTTL, "Maximum age of cached entries (up to 168h)")
	fs.StringVar(&o.category, "category", "", "engines: only this category")
	fs.StringVar(&o.format, "format", "", "json, toon or lines (default SEARXNG_FORMAT, else json)")
	fs.StringVar(&o.safe, "safesearch", "0", "0, 1, or 2")
	fs.IntVar(&o.maxChars, "max-chars", 12000, "Maximum extracted Unicode characters")
	fs.BoolVar(&o.outline, "outline", false, "Return only the heading outline")
	fs.StringVar(&o.section, "section", "", "Return one section (outline index or heading text)")
	fs.IntVar(&o.offset, "offset", 0, "Start at this character offset")
	var flags, positionals []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && a != "--help" && a != "-h" && !isBool(fs, a) && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			positionals = append(positionals, a)
		}
	}
	if err := fs.Parse(append(flags, positionals...)); err != nil {
		return o, nil, fmt.Errorf("invalid arguments: %v", err)
	}
	pos := fs.Args()
	args1 := map[string]int{"search": 1, "read": 1, "doctor": 0, "engines": 0, "cache": 1}
	if n, ok := args1[firstOr(pos)]; !ok || len(pos) != n+1 {
		return o, nil, fmt.Errorf("expected search QUERY, read URL, doctor, engines or cache status|clear")
	}
	if o.limit < 1 || o.limit > 100 || o.page < 1 || o.maxChars < 1 || o.offset < 0 {
		return o, nil, fmt.Errorf("limit must be 1..100; page and max-chars must be positive; offset must not be negative")
	}
	if o.timeRange != "" && o.timeRange != "day" && o.timeRange != "week" && o.timeRange != "month" && o.timeRange != "year" {
		return o, nil, fmt.Errorf("invalid time-range")
	}
	if o.safe != "0" && o.safe != "1" && o.safe != "2" {
		return o, nil, fmt.Errorf("invalid safesearch")
	}
	for _, f := range strings.Split(searx.List(o.fields), ",") {
		if f != "" && !slices.Contains(searx.ResultFields, f) {
			return o, nil, fmt.Errorf("unknown field %q; fields: %s", f, strings.Join(searx.ResultFields, ","))
		}
	}
	formats := []string{"json", "toon", "lines"}
	if o.format == "" {
		o.format = os.Getenv("SEARXNG_FORMAT")
		if o.format != "" && !slices.Contains(formats, o.format) {
			return o, nil, fmt.Errorf("invalid SEARXNG_FORMAT %q (json, toon or lines)", o.format)
		}
	}
	if o.format == "" {
		o.format = "json"
	}
	if !slices.Contains(formats, o.format) {
		return o, nil, fmt.Errorf("invalid format %q (json, toon or lines)", o.format)
	}
	if o.cacheTTL < time.Second || o.cacheTTL > maxCacheTTL {
		return o, nil, fmt.Errorf("cache-ttl must be between 1s and %s", maxCacheTTL)
	}
	if o.pages < 1 || o.pages > 5 {
		return o, nil, fmt.Errorf("pages must be 1..5")
	}
	if o.detail != "compact" && o.detail != "full" {
		return o, nil, fmt.Errorf("invalid detail (compact or full)")
	}
	return o, pos, nil
}

func search(o options, query string) (*searx.Result, error) {
	p := searx.Params{
		Query: query, Page: o.page, Language: o.language, SafeSearch: o.safe, TimeRange: o.timeRange,
		Categories: searx.List(o.categories), Engines: searx.List(o.engines), Full: o.detail == "full",
	}
	if _, err := searx.SearchURL(o.base, p); err != nil {
		return nil, err // invalid instance URL: report before any request
	}
	c, err := openCache(o)
	if err != nil {
		return nil, err
	}
	// The key covers everything that changes the upstream answer; view
	// flags (--fields, --format, --pretty) do not (C-3).
	key := cache.Key("search", o.base, query, fmt.Sprint(o.page), fmt.Sprint(o.pages), fmt.Sprint(o.limit),
		o.language, o.safe, o.timeRange, p.Categories, p.Engines, o.detail)
	var res *searx.Result
	if c != nil {
		var cached searx.Result
		if stored, ok := c.Get(key, &cached); ok {
			res = &cached
			res.Cache = label(stored)
		}
	}
	if res == nil {
		if res, err = searx.Search(o.base, p, o.pages, o.limit); err != nil {
			return nil, err
		}
		// Incomplete answers are not cached (C-6). A failed cache write
		// never fails the search.
		if c != nil && len(res.EngineErrors) == 0 && len(res.FailedPages) == 0 {
			_ = c.Put(key, res)
		}
	}
	if o.fields != "" {
		res.SelectFields(strings.Split(searx.List(o.fields), ","))
	}
	return res, nil
}

func read(o options, target string) (any, error) {
	data, stored, err := loadPage(o, target)
	if err != nil {
		return nil, err
	}
	page := &data.Page
	d := doc.New(page.Text)
	result := map[string]any{"url": data.FinalURL, "requested_url": target, "chars_total": utf8.RuneCountInString(d.Text)}
	if !stored.IsZero() {
		result["cache"] = label(stored)
	}
	switch {
	case o.outline:
		result["outline"] = append([]doc.Heading{}, d.Headings...)
	default:
		text := d.Text
		if o.section != "" {
			h, sectionText, err := d.Section(o.section)
			if err != nil {
				return nil, err
			}
			text = sectionText
			result["section"] = map[string]any{"index": h.Index, "level": h.Level, "text": h.Text}
		}
		window, next, err := doc.Window(text, o.offset, o.maxChars)
		if err != nil {
			return nil, err
		}
		result["text"], result["truncated"] = window, next != 0
		if next != 0 {
			result["next_offset"] = next
		}
	}
	fields := map[string]string{
		"title": page.Title, "byline": page.Byline, "site_name": page.SiteName,
		"canonical_url": page.CanonicalURL, "content_type": extract.MediaType(data.ContentType),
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

// loadPage fetches and extracts target, or takes it from the cache; the
// returned time is when a cached copy was stored (zero when fetched now).
func loadPage(o options, target string) (*pageData, time.Time, error) {
	c, err := openCache(o)
	if err != nil {
		return nil, time.Time{}, err
	}
	key := cache.Key("read", target)
	if c != nil {
		var cached pageData
		if stored, ok := c.Get(key, &cached); ok {
			return &cached, stored, nil
		}
	}
	resp, err := fetch.Get(target)
	if err != nil {
		return nil, time.Time{}, err
	}
	page, err := extract.Extract(resp.Body, resp.ContentType, resp.FinalURL)
	if err != nil {
		return nil, time.Time{}, err
	}
	data := &pageData{FinalURL: resp.FinalURL, ContentType: resp.ContentType, Page: *page}
	if c != nil {
		_ = c.Put(key, data) // a failed cache write never fails the read
	}
	return data, time.Time{}, nil
}
