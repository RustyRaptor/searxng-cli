package cli

import (
	"os"
	"testing"
)

// TestMain makes the suite independent of the caller's environment:
// agents run it with SEARXNG_FORMAT/SEARXNG_CACHE set, and nothing may
// touch the real ~/.cache.
func TestMain(m *testing.M) {
	for _, k := range []string{"SEARXNG_URL", "SEARXNG_FORMAT", "SEARXNG_CACHE"} {
		os.Unsetenv(k)
	}
	dir, err := os.MkdirTemp("", "searxng-cli-test-cache-")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_CACHE_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
