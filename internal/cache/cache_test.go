package cache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type payload struct {
	Text string `json:"text"`
}

// clock is a settable time source.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func open(t *testing.T, dir string) (*Cache, *clock) {
	t.Helper()
	clk := &clock{t: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)}
	c, err := Open(dir, time.Hour, 100<<20)
	if err != nil {
		t.Fatal(err)
	}
	c.Now = clk.now
	return c, clk
}

// C-2: cached pages and searches are private research data.
// Fails if the directory is not 0700 or entries are not 0600.
func TestCacheFilesArePrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "searxng-cli")
	c, _ := open(t, dir)
	if err := c.Put(Key("read", "https://x/"), payload{"hello"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("cache dir: %v", err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %o", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("entries %v", entries)
	}
	if info, _ := entries[0].Info(); info.Mode().Perm() != 0o600 {
		t.Errorf("file mode %o", info.Mode().Perm())
	}
}

// C-2: a symlinked cache dir could redirect writes elsewhere.
// Fails if Open accepts a symlink as the cache directory.
func TestCacheRefusesSymlinkDir(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "elsewhere")
	os.Mkdir(target, 0o700)
	link := filepath.Join(base, "searxng-cli")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(link, time.Hour, 1<<20); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v", err)
	}
}

// C-4: stale results must never be returned as current.
// Fails if an entry is returned after its TTL or not removed.
func TestCacheEntryExpires(t *testing.T) {
	dir := t.TempDir()
	c, clk := open(t, dir)
	key := Key("search", "q")
	c.Put(key, payload{"v1"})
	var got payload
	if stored, ok := c.Get(key, &got); !ok || got.Text != "v1" || !stored.Equal(clk.t) {
		t.Fatalf("fresh entry: ok=%v got=%v stored=%v", ok, got, stored)
	}
	clk.t = clk.t.Add(time.Hour + time.Second)
	if _, ok := c.Get(key, &got); ok {
		t.Error("expired entry returned")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("expired entry kept: %v", entries)
	}
}

// C-7: the cache must not grow without bound.
// Fails if the oldest entries are not evicted once the cap is exceeded.
func TestCacheEvictsOldestOverCap(t *testing.T) {
	dir := t.TempDir()
	c, clk := open(t, dir)
	c.MaxBytes = 2500
	big := strings.Repeat("x", 1000)
	for _, k := range []string{"a", "b", "c"} {
		if err := c.Put(Key(k), payload{big}); err != nil {
			t.Fatal(err)
		}
		clk.t = clk.t.Add(time.Minute)
	}
	var got payload
	if _, ok := c.Get(Key("a"), &got); ok {
		t.Error("oldest entry a was not evicted")
	}
	for _, k := range []string{"b", "c"} {
		if _, ok := c.Get(Key(k), &got); !ok {
			t.Errorf("entry %s evicted", k)
		}
	}
}

// C-7: people need to see and empty the cache.
// Fails if Status miscounts or Clear leaves entries or removes other files.
func TestCacheStatusAndClear(t *testing.T) {
	dir := t.TempDir()
	c, _ := open(t, dir)
	c.Put(Key("a"), payload{"1"})
	c.Put(Key("b"), payload{"2"})
	os.WriteFile(filepath.Join(dir, "README"), []byte("not ours"), 0o600)
	n, size, err := c.Status()
	if err != nil || n != 2 || size <= 0 {
		t.Errorf("status %d %d %v", n, size, err)
	}
	if err := c.Clear(); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := c.Status(); n != 0 {
		t.Errorf("after clear: %d entries", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "README")); err != nil {
		t.Error("clear removed a file it did not create")
	}
}
