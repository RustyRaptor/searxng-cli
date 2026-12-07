// Package searx talks to a SearXNG instance's JSON search API.
package searx

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/RustyRaptor/searxng-cli/internal/fetch"
)

// Params are the upstream search parameters.
type Params struct {
	Query      string
	Page       int
	Language   string
	SafeSearch string
	TimeRange  string // "" = any
	Categories string // comma-separated, "" = instance default
	Engines    string // comma-separated, "" = instance default
	Full       bool   // include answers, infoboxes, suggestions, corrections
}

// Result is the search command's output document.
type Result struct {
	Query           string           `json:"query"`
	Page            int              `json:"page"`
	Results         []map[string]any `json:"results"`
	EngineErrors    []any            `json:"engine_errors"`
	Answers         []any            `json:"answers,omitempty"`
	Infoboxes       []Infobox        `json:"infoboxes,omitempty"`
	Suggestions     []any            `json:"suggestions,omitempty"`
	Corrections     []any            `json:"corrections,omitempty"`
	NumberOfResults *int64           `json:"number_of_results,omitempty"`
	Pages           int              `json:"pages,omitempty"`        // set when more than one page was requested
	FailedPages     []PageError      `json:"failed_pages,omitempty"` // pages that could not be fetched
	Cache           any              `json:"cache,omitempty"`        // set when served from the cache
}

// PageError reports one result page that failed (S-3).
type PageError struct {
	Page  int    `json:"page"`
	Error string `json:"error"`
}

// Search fetches result pages p.Page .. p.Page+pages-1 concurrently,
// merges them in page order, removes duplicates (S-4) and keeps at most
// limit results. Failed pages are reported in FailedPages; if every page
// fails, the first error is returned.
func Search(base string, p Params, pages, limit int) (*Result, error) {
	type page struct {
		res *Result
		err error
	}
	got := make([]page, pages)
	var wg sync.WaitGroup
	for i := range pages {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pp := p
			pp.Page = p.Page + i
			target, err := SearchURL(base, pp)
			if err != nil {
				got[i].err = err
				return
			}
			resp, err := fetch.Get(target)
			if err != nil {
				got[i].err = err
				return
			}
			got[i].res, got[i].err = Parse(resp.Body, pp, math.MaxInt)
		}()
	}
	wg.Wait()
	var merged *Result
	var failed []PageError
	var firstErr error
	var all []map[string]any
	for i, g := range got {
		if g.err != nil {
			failed = append(failed, PageError{Page: p.Page + i, Error: g.err.Error()})
			if firstErr == nil {
				firstErr = g.err
			}
			continue
		}
		if merged == nil {
			merged = g.res
		} else {
			for _, e := range g.res.EngineErrors {
				if !slices.ContainsFunc(merged.EngineErrors, func(x any) bool { return fmt.Sprint(x) == fmt.Sprint(e) }) {
					merged.EngineErrors = append(merged.EngineErrors, e)
				}
			}
		}
		all = append(all, g.res.Results...)
	}
	if merged == nil {
		return nil, firstErr // keeps its type (e.g. *fetch.StatusError)
	}
	merged.Page, merged.FailedPages = p.Page, failed
	if pages > 1 {
		merged.Pages = pages
	}
	merged.Results = Dedupe(all)
	if len(merged.Results) > limit {
		merged.Results = merged.Results[:limit]
	}
	return merged, nil
}

// Infobox is the citable part of a SearXNG infobox.
type Infobox struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	URLs    []any  `json:"urls"`
}

// ResultFields are the result keys kept from SearXNG (S-1), in output order.
var ResultFields = []string{"title", "url", "content", "publishedDate", "engines", "score", "category"}

// List normalizes a comma-separated list: trimmed, no empty items.
func List(s string) string {
	var items []string
	for _, item := range strings.Split(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return strings.Join(items, ",")
}

// SearchURL builds the /search URL for base (an instance URL checked with fetch.CheckURL).
func SearchURL(base string, p Params) (string, error) {
	u, err := fetch.CheckURL(base)
	if err != nil {
		return "", err
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/search"
	q := u.Query()
	q.Set("q", p.Query)
	q.Set("format", "json")
	q.Set("pageno", strconv.Itoa(p.Page))
	q.Set("language", p.Language)
	q.Set("safesearch", p.SafeSearch)
	if p.TimeRange != "" {
		q.Set("time_range", p.TimeRange)
	}
	if p.Categories != "" {
		q.Set("categories", p.Categories)
	}
	if p.Engines != "" {
		q.Set("engines", p.Engines)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Parse decodes a SearXNG JSON response, keeps at most limit results and
// only ResultFields; p.Full adds the answer blocks (S-5).
func Parse(body []byte, p Params, limit int) (*Result, error) {
	var data struct {
		Results     []map[string]any `json:"results"`
		Errors      []any            `json:"unresponsive_engines"`
		Answers     []any            `json:"answers"`
		Suggestions []any            `json:"suggestions"`
		Corrections []any            `json:"corrections"`
		Count       *float64         `json:"number_of_results"`
		Infoboxes   []struct {
			Title   string `json:"infobox"`
			Content string `json:"content"`
			URLs    []any  `json:"urls"`
		} `json:"infoboxes"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("invalid JSON from search server")
	}
	results := make([]map[string]any, 0)
	for i, item := range data.Results {
		if i >= limit {
			break
		}
		r := map[string]any{}
		for _, k := range ResultFields {
			if v, ok := item[k]; ok && v != nil {
				r[k] = v
			}
		}
		results = append(results, r)
	}
	if data.Errors == nil {
		data.Errors = []any{}
	}
	res := &Result{Query: p.Query, Page: p.Page, Results: results, EngineErrors: data.Errors}
	if p.Full {
		res.Answers, res.Suggestions, res.Corrections = data.Answers, data.Suggestions, data.Corrections
		for _, b := range data.Infoboxes {
			res.Infoboxes = append(res.Infoboxes, Infobox{Title: b.Title, Content: b.Content, URLs: b.URLs})
		}
		if data.Count != nil {
			n := int64(*data.Count)
			res.NumberOfResults = &n
		}
	}
	return res, nil
}

// NormalizeURL returns the form of raw used to detect duplicates (S-4):
// lower-case scheme and host, no default port, no fragment, no trailing
// "/", no tracking parameters (utm_*, fbclid, gclid), sorted query.
func NormalizeURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return raw
	}
	u.Scheme = strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if port := u.Port(); port != "" && !(u.Scheme == "http" && port == "80") && !(u.Scheme == "https" && port == "443") {
		host += ":" + port
	}
	u.Host = host
	u.Fragment, u.RawFragment = "", ""
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	q := u.Query()
	for k := range q {
		if strings.HasPrefix(strings.ToLower(k), "utm_") || k == "fbclid" || k == "gclid" {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode() // sorted by key
	return u.String()
}

// Dedupe removes results whose normalized URL was seen before, keeping
// the first and adding the duplicate's engines to it.
func Dedupe(results []map[string]any) []map[string]any {
	seen := map[string]map[string]any{}
	out := make([]map[string]any, 0, len(results))
	for _, r := range results {
		u, _ := r["url"].(string)
		key := NormalizeURL(u)
		first, dup := seen[key]
		if !dup || u == "" {
			seen[key] = r
			out = append(out, r)
			continue
		}
		engines, _ := first["engines"].([]any)
		more, _ := r["engines"].([]any)
		for _, e := range more {
			if !slices.Contains(engines, e) {
				engines = append(engines, e)
			}
		}
		if engines != nil {
			first["engines"] = engines
		}
	}
	return out
}

// SelectFields keeps only the named keys in every result (S-6).
func (r *Result) SelectFields(fields []string) {
	for i, item := range r.Results {
		kept := make(map[string]any, len(fields))
		for _, f := range fields {
			if v, ok := item[f]; ok {
				kept[f] = v
			}
		}
		r.Results[i] = kept
	}
}

// Config is the part of SearXNG's /config used by doctor and engines.
type Config struct {
	Version    string   `json:"version"`
	Categories []string `json:"categories"`
	Engines    []Engine `json:"engines"`
}

// Engine is one engine from /config.
type Engine struct {
	Name             string   `json:"name"`
	Shortcut         string   `json:"shortcut"`
	Categories       []string `json:"categories"`
	Enabled          bool     `json:"enabled"`
	Paging           bool     `json:"paging"`
	TimeRangeSupport bool     `json:"time_range_support"`
}

// GetConfig fetches and decodes base's /config.
func GetConfig(base string) (*Config, error) {
	u, err := fetch.CheckURL(base)
	if err != nil {
		return nil, err
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/config"
	u.RawQuery = ""
	resp, err := fetch.Get(u.String())
	if err != nil {
		return nil, err
	}
	var c Config
	if err = json.Unmarshal(resp.Body, &c); err != nil {
		return nil, fmt.Errorf("invalid JSON from /config")
	}
	return &c, nil
}
