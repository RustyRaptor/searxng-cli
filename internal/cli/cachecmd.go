package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/RustyRaptor/searxng-cli/internal/cache"
	"github.com/RustyRaptor/searxng-cli/internal/extract"
)

const (
	defaultCacheTTL = time.Hour
	maxCacheTTL     = 7 * 24 * time.Hour
	cacheMaxBytes   = 100 << 20
)

// cacheLabel marks output served from the cache (C-5).
type cacheLabel struct {
	Hit      bool   `json:"hit"`
	StoredAt string `json:"stored_at"`
}

func label(stored time.Time) *cacheLabel {
	return &cacheLabel{Hit: true, StoredAt: stored.UTC().Format(time.RFC3339)}
}

// cacheDir is $XDG_CACHE_HOME/searxng-cli, else ~/.cache/searxng-cli.
func cacheDir() (string, error) {
	if x := os.Getenv("XDG_CACHE_HOME"); x != "" {
		return filepath.Join(x, "searxng-cli"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot find the cache directory")
	}
	return filepath.Join(home, ".cache", "searxng-cli"), nil
}

// useCache reports whether this call uses the cache (C-1): off by
// default, on with --cache or SEARXNG_CACHE=1, and --no-cache wins.
func useCache(o options) bool {
	return (o.cache || os.Getenv("SEARXNG_CACHE") == "1") && !o.noCache
}

// openCache returns the cache for this call, or nil when it is not used.
func openCache(o options) (*cache.Cache, error) {
	if !useCache(o) {
		return nil, nil
	}
	dir, err := cacheDir()
	if err != nil {
		return nil, err
	}
	return cache.Open(dir, o.cacheTTL, cacheMaxBytes)
}

// pageData is what read caches: the extracted page before any view.
type pageData struct {
	FinalURL    string       `json:"final_url"`
	ContentType string       `json:"content_type"`
	Page        extract.Page `json:"page"`
}

// cacheCommand runs `cache status` or `cache clear` (C-7).
func cacheCommand(o options, action string) (any, error) {
	dir, err := cacheDir()
	if err != nil {
		return nil, err
	}
	c, err := cache.Open(dir, o.cacheTTL, cacheMaxBytes)
	if err != nil {
		return nil, err
	}
	switch action {
	case "status":
		n, size, err := c.Status()
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"dir": dir, "entries": n, "bytes": size, "max_bytes": cacheMaxBytes,
			"default_ttl": defaultCacheTTL.String(), "enabled_by_default": os.Getenv("SEARXNG_CACHE") == "1",
		}, nil
	case "clear":
		n, _, _ := c.Status()
		if err := c.Clear(); err != nil {
			return nil, err
		}
		return map[string]any{"dir": dir, "cleared": n}, nil
	}
	return nil, fmt.Errorf("expected cache status or cache clear")
}
