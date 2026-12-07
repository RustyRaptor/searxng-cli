package output

import (
	"bytes"
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/toon-format/toon-go"
)

// keyOrder is the preferred key order in TOON output; other keys follow
// alphabetically. Read documents lead with the URL, result rows with the title.
var (
	topOrder = []string{
		"ok", "query", "page", "pages", "url", "requested_url", "canonical_url", "title", "byline", "site_name",
		"published", "modified", "content_type", "chars_total", "cache", "section", "outline", "text",
		"truncated", "next_offset", "results", "engine_errors", "failed_pages", "answers", "infoboxes",
		"suggestions", "corrections", "number_of_results", "version", "engines_enabled", "checks",
		"categories", "engines",
	}
	rowOrder = []string{
		"name", "shortcut", "ok", "detail", "index", "level", "page", "title", "text", "url", "content", "publishedDate", "engines", "score",
		"category", "categories", "paging", "time_range_support", "offset", "length", "error",
	}
)

// TOON encodes v (anything encoding/json can encode) as TOON (spec v4.4).
// Arrays of objects are made uniform so they use the tabular form (O-5):
// every row gets every key (missing values are null) and string lists
// inside rows are joined with spaces.
func TOON(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	if err = dec.Decode(&doc); err != nil {
		return nil, err
	}
	out, err := toon.Marshal(ordered(doc, topOrder))
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// ordered converts decoded JSON into toon.Objects with keys in order.
func ordered(v any, order []string) any {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sortKeys(keys, order)
		obj := toon.Object{}
		for _, k := range keys {
			obj.Fields = append(obj.Fields, toon.Field{Key: k, Value: ordered(t[k], rowOrder)})
		}
		return obj
	case []any:
		if rows := uniformRows(t); rows != nil {
			return rows
		}
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = ordered(item, rowOrder)
		}
		return out
	}
	return v
}

// uniformRows turns a non-empty array of objects into rows with the same
// keys, or returns nil when an element is not an object.
func uniformRows(items []any) []any {
	if len(items) == 0 {
		return nil
	}
	var keys []string
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return nil
		}
		for k := range m {
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	sortKeys(keys, rowOrder)
	rows := make([]any, len(items))
	for i, item := range items {
		m := item.(map[string]any)
		obj := toon.Object{}
		for _, k := range keys {
			obj.Fields = append(obj.Fields, toon.Field{Key: k, Value: cell(m[k])})
		}
		rows[i] = obj
	}
	return rows
}

// cell keeps a row value tabular: a list of strings becomes one
// space-separated string; other values are ordered as usual.
func cell(v any) any {
	if list, ok := v.([]any); ok {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			s, ok := item.(string)
			if !ok {
				return ordered(v, rowOrder)
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, " ")
	}
	return ordered(v, rowOrder)
}

// sortKeys orders keys by their position in order, then alphabetically.
func sortKeys(keys, order []string) {
	rank := func(k string) int {
		if i := slices.Index(order, k); i >= 0 {
			return i
		}
		return len(order)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		ri, rj := rank(keys[i]), rank(keys[j])
		if ri != rj {
			return ri < rj
		}
		return keys[i] < keys[j]
	})
}
