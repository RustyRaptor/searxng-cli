// Package searx talks to a SearXNG instance's JSON search API.
package searx

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/RustyRaptor/searxng-cli/internal/fetch"
)

// Params are the upstream search parameters.
type Params struct {
	Query      string
	Page       int
	Language   string
	SafeSearch string
	TimeRange  string // "" = any
}

// Result is the search command's output document.
type Result struct {
	Query        string           `json:"query"`
	Page         int              `json:"page"`
	Results      []map[string]any `json:"results"`
	EngineErrors []any            `json:"engine_errors"`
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
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Parse decodes a SearXNG JSON response, keeps at most limit results and
// only the fields title, url, content and publishedDate.
func Parse(body []byte, p Params, limit int) (*Result, error) {
	var data struct {
		Results []map[string]any `json:"results"`
		Errors  []any            `json:"unresponsive_engines"`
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
		for _, k := range []string{"title", "url", "content", "publishedDate"} {
			if v, ok := item[k]; ok && v != nil {
				r[k] = v
			}
		}
		results = append(results, r)
	}
	if data.Errors == nil {
		data.Errors = []any{}
	}
	return &Result{Query: p.Query, Page: p.Page, Results: results, EngineErrors: data.Errors}, nil
}
