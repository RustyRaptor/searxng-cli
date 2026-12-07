package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Lines encodes a search or read document in the token-light lines format
// (O-2). Other documents fall back to one "key: value" line per field.
func Lines(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err = dec.Decode(&doc); err != nil {
		return nil, err
	}
	var b strings.Builder
	switch {
	case doc["results"] != nil:
		searchLines(&b, doc)
	case doc["outline"] != nil:
		header(&b, doc)
		for _, h := range list(doc["outline"]) {
			m := h.(map[string]any)
			fmt.Fprintf(&b, "%v\t%v\t%s\t%v\t%v\n", m["index"], m["level"], flat(m["text"]), m["offset"], m["length"])
		}
	case doc["text"] != nil:
		header(&b, doc)
		b.WriteString("\n")
		b.WriteString(fmt.Sprint(doc["text"]))
		b.WriteString("\n")
	default:
		keys := make([]string, 0, len(doc))
		for k := range doc {
			keys = append(keys, k)
		}
		sortKeys(keys, topOrder)
		for _, k := range keys {
			fmt.Fprintf(&b, "%s: %s\n", k, flat(doc[k]))
		}
	}
	return []byte(b.String()), nil
}

func searchLines(b *strings.Builder, doc map[string]any) {
	results := list(doc["results"])
	fmt.Fprintf(b, "# %s | page %v | %d results", flat(doc["query"]), doc["page"], len(results))
	if errs := list(doc["engine_errors"]); len(errs) > 0 {
		parts := make([]string, len(errs))
		for i, e := range errs {
			parts[i] = flat(e)
		}
		fmt.Fprintf(b, " | engine_errors: %s", strings.Join(parts, ", "))
	}
	if failed := list(doc["failed_pages"]); len(failed) > 0 {
		fmt.Fprintf(b, " | failed_pages: %s", flat(failed))
	}
	cached(b, doc)
	b.WriteString("\n")
	for i, r := range results {
		m := r.(map[string]any)
		cols := []string{fmt.Sprint(i + 1)}
		for _, k := range []string{"title", "url"} {
			if v, ok := m[k]; ok {
				cols = append(cols, flat(v))
			}
		}
		var meta []string
		if e := list(m["engines"]); len(e) > 0 {
			parts := make([]string, len(e))
			for j, v := range e {
				parts[j] = flat(v)
			}
			meta = append(meta, "engines="+strings.Join(parts, ","))
		}
		for _, kv := range [][2]string{{"score", "score"}, {"publishedDate", "date"}} {
			if v, ok := m[kv[0]]; ok && v != nil {
				meta = append(meta, kv[1]+"="+flat(v))
			}
		}
		if len(meta) > 0 {
			cols = append(cols, strings.Join(meta, " "))
		}
		b.WriteString(strings.Join(cols, "\t") + "\n")
		if c, ok := m["content"]; ok && flat(c) != "" {
			b.WriteString("  " + flat(c) + "\n")
		}
	}
}

// header writes "# url | N chars | next_offset M" (plus title when known).
func header(b *strings.Builder, doc map[string]any) {
	parts := []string{}
	if t, ok := doc["title"]; ok {
		parts = append(parts, flat(t))
	}
	parts = append(parts, flat(doc["url"]), fmt.Sprintf("%v chars", doc["chars_total"]))
	if s, ok := doc["section"].(map[string]any); ok {
		parts = append(parts, fmt.Sprintf("section %v %s", s["index"], flat(s["text"])))
	}
	if n, ok := doc["next_offset"]; ok {
		parts = append(parts, fmt.Sprintf("next_offset %v", n))
	}
	b.WriteString("# " + strings.Join(parts, " | "))
	cached(b, doc)
	b.WriteString("\n")
}

// cached appends " | cached <stored_at>" for answers from the cache (C-5).
func cached(b *strings.Builder, doc map[string]any) {
	if c, ok := doc["cache"].(map[string]any); ok {
		fmt.Fprintf(b, " | cached %v", c["stored_at"])
	}
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

// flat renders a value on one line: strings as is (tabs and newlines
// become spaces), lists space-separated, other values as JSON.
func flat(v any) string {
	switch t := v.(type) {
	case string:
		return strings.Join(strings.Fields(t), " ")
	case []any:
		parts := make([]string, len(t))
		for i, item := range t {
			parts[i] = flat(item)
		}
		return strings.Join(parts, " ")
	case json.Number:
		return t.String()
	case nil:
		return ""
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}
