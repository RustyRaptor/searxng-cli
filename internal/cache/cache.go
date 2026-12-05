// Package cache is the opt-in persistent result cache (C-1 … C-7): one
// private JSON file per entry, written atomically, expired on read and
// evicted oldest-first above a size cap.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Cache stores JSON entries in a private directory.
type Cache struct {
	Dir      string
	TTL      time.Duration
	MaxBytes int64
	Now      func() time.Time // replaceable in tests
}

type entry struct {
	StoredAt time.Time       `json:"stored_at"`
	Payload  json.RawMessage `json:"payload"`
}

// Open prepares dir (created with mode 0700). A symlink is refused, so
// writes cannot be redirected elsewhere.
func Open(dir string, ttl time.Duration, maxBytes int64) (*Cache, error) {
	info, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err = os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("cannot create cache directory")
		}
	case err != nil:
		return nil, fmt.Errorf("cannot use cache directory")
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, fmt.Errorf("cache directory %s is a symlink; refusing to use it", dir)
	case !info.IsDir():
		return nil, fmt.Errorf("cache path %s is not a directory", dir)
	}
	if err = os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("cannot make cache directory private")
	}
	return &Cache{Dir: dir, TTL: ttl, MaxBytes: maxBytes, Now: time.Now}, nil
}

// Key derives an entry key (SHA-256, hex) from its parts.
func Key(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s\n", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (c *Cache) path(key string) string { return filepath.Join(c.Dir, key+".json") }

// Put stores v under key (mode 0600, temp file + rename), then evicts the
// oldest entries while the cache is over MaxBytes.
func (c *Cache) Put(key string, v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	now := c.Now()
	data, err := json.Marshal(entry{StoredAt: now, Payload: payload})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(c.Dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Chtimes(f.Name(), now, now); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), c.path(key)); err != nil {
		return err
	}
	return c.evict()
}

// Get loads the entry for key into v and returns when it was stored.
// Missing, unreadable and expired entries are misses; expired ones are removed.
func (c *Cache) Get(key string, v any) (time.Time, bool) {
	data, err := os.ReadFile(c.path(key))
	if err != nil {
		return time.Time{}, false
	}
	var e entry
	if json.Unmarshal(data, &e) != nil {
		return time.Time{}, false
	}
	if c.Now().Sub(e.StoredAt) > c.TTL {
		os.Remove(c.path(key))
		return time.Time{}, false
	}
	if json.Unmarshal(e.Payload, v) != nil {
		return time.Time{}, false
	}
	return e.StoredAt, true
}

// entries lists the cache's own entry files (64 hex digits + ".json").
func (c *Cache) entries() ([]fs.FileInfo, error) {
	dirEntries, err := os.ReadDir(c.Dir)
	if err != nil {
		return nil, err
	}
	var out []fs.FileInfo
	for _, d := range dirEntries {
		name, ok := strings.CutSuffix(d.Name(), ".json")
		if !ok || len(name) != 64 || strings.Trim(name, "0123456789abcdef") != "" || !d.Type().IsRegular() {
			continue
		}
		if info, err := d.Info(); err == nil {
			out = append(out, info)
		}
	}
	return out, nil
}

func (c *Cache) evict() error {
	files, err := c.entries()
	if err != nil {
		return err
	}
	var total int64
	for _, f := range files {
		total += f.Size()
	}
	slices.SortFunc(files, func(a, b fs.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	for _, f := range files {
		if total <= c.MaxBytes {
			break
		}
		if err := os.Remove(filepath.Join(c.Dir, f.Name())); err == nil {
			total -= f.Size()
		}
	}
	return nil
}

// Status returns the number of entries and their total size in bytes.
func (c *Cache) Status() (int, int64, error) {
	files, err := c.entries()
	if err != nil {
		return 0, 0, err
	}
	var total int64
	for _, f := range files {
		total += f.Size()
	}
	return len(files), total, nil
}

// Clear removes all entries (and nothing else).
func (c *Cache) Clear() error {
	files, err := c.entries()
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := os.Remove(filepath.Join(c.Dir, f.Name())); err != nil {
			return err
		}
	}
	return nil
}
