package cli

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/RustyRaptor/searxng-cli/internal/fetch"
	"github.com/RustyRaptor/searxng-cli/internal/searx"
)

// healthReport is the doctor output (H-1).
type healthReport struct {
	OK             bool          `json:"ok"`
	URL            string        `json:"url"`
	Version        string        `json:"version,omitempty"`
	EnginesEnabled int           `json:"engines_enabled,omitempty"`
	Checks         []healthCheck `json:"checks"`
}

type healthCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// doctor checks the instance step by step; after a failed step that later
// steps depend on, they are reported as skipped.
func doctor(o options) *healthReport {
	r := &healthReport{URL: o.base}
	add := func(name string, ok bool, detail string) {
		r.Checks = append(r.Checks, healthCheck{Name: name, OK: ok, Detail: detail})
	}
	skip := func(names ...string) {
		for _, n := range names {
			add(n, false, "skipped")
		}
	}
	if _, err := fetch.CheckURL(o.base); err != nil {
		add("url", false, err.Error())
		skip("reachable", "config", "json_search")
		return r
	}
	add("url", true, o.base)
	cfg, err := searx.GetConfig(o.base)
	var status *fetch.StatusError
	switch {
	case err == nil:
		add("reachable", true, "HTTP 200")
		enabled := 0
		for _, e := range cfg.Engines {
			if e.Enabled {
				enabled++
			}
		}
		r.Version, r.EnginesEnabled = cfg.Version, enabled
		add("config", true, fmt.Sprintf("version %s, %d engines enabled, %d categories", cfg.Version, enabled, len(cfg.Categories)))
	case errors.As(err, &status):
		add("reachable", true, status.Error())
		add("config", false, status.Error()+": /config not available")
	case strings.Contains(err.Error(), "JSON"):
		add("reachable", true, "HTTP 200")
		add("config", false, err.Error())
	default:
		add("reachable", false, err.Error())
		skip("config", "json_search")
		return r
	}
	ok, detail := jsonSearch(o.base)
	add("json_search", ok, detail)
	r.OK = !slices.ContainsFunc(r.Checks, func(c healthCheck) bool { return !c.OK })
	return r
}

// jsonSearch runs a test search and describes the result.
func jsonSearch(base string) (bool, string) {
	res, err := searx.Search(base, searx.Params{Query: "searxng", Page: 1, Language: "en", SafeSearch: "0"}, 1, 10)
	var status *fetch.StatusError
	if errors.As(err, &status) && status.Code == http.StatusForbidden {
		return false, "HTTP 403: JSON output is disabled; add json to search.formats in the instance's settings.yml"
	}
	if err != nil {
		return false, err.Error()
	}
	detail := fmt.Sprintf("%d results", len(res.Results))
	if len(res.EngineErrors) > 0 {
		parts := make([]string, len(res.EngineErrors))
		for i, e := range res.EngineErrors {
			parts[i] = strings.Trim(fmt.Sprint(e), "[]")
		}
		detail += "; engine errors: " + strings.Join(parts, ", ")
	}
	if len(res.Results) == 0 {
		return false, detail + " (engines may be blocked or misconfigured)"
	}
	return true, detail
}

// engineList is the engines output (H-2).
type engineList struct {
	Categories []string     `json:"categories"`
	Engines    []engineInfo `json:"engines"`
}

// engineInfo is one enabled engine, as listed by engines.
type engineInfo struct {
	Name             string   `json:"name"`
	Shortcut         string   `json:"shortcut"`
	Categories       []string `json:"categories"`
	Paging           bool     `json:"paging"`
	TimeRangeSupport bool     `json:"time_range_support"`
}

// engines lists enabled engines by name, optionally only one category.
func engines(o options) (*engineList, error) {
	cfg, err := searx.GetConfig(o.base)
	if err != nil {
		return nil, err
	}
	out := &engineList{Categories: cfg.Categories, Engines: []engineInfo{}}
	for _, e := range cfg.Engines {
		if e.Enabled && (o.category == "" || slices.Contains(e.Categories, o.category)) {
			out.Engines = append(out.Engines, engineInfo{e.Name, e.Shortcut, e.Categories, e.Paging, e.TimeRangeSupport})
		}
	}
	slices.SortFunc(out.Engines, func(a, b engineInfo) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}
