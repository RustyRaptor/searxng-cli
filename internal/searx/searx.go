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
}

// Infobox is the citable part of a SearXNG infobox.
type Infobox struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	URLs    []any  `json:"urls"`
}

// resultFields are the result keys kept from SearXNG (S-1).
var resultFields = []string{"title", "url", "content", "publishedDate", "engines", "score", "category"}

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
// only resultFields; p.Full adds the answer blocks (S-5).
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
		for _, k := range resultFields {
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
