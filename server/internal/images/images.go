// Package images keeps TMDB's pictures (actor photos, posters, backdrops, episode
// stills) on disk for the TVs: some (the LG projector's webOS 4.7) cannot fetch them
// from image.tmdb.org themselves, as they do not trust its certificate chain. TMDB's
// files never change, so a copy is kept for good.
package images

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"fernandoglatz/tvlive/internal/tmdb"
)

// DefaultMaxBytes caps one picture (TMDB's largest tvlive asks, w1280, is ~300 KB).
const DefaultMaxBytes = 5 << 20

// DefaultTimeout ends a fetch that stalls, so the TVs waiting on it are not held forever.
const DefaultTimeout = 30 * time.Second

// sizes are the TMDB sizes tvlive itself asks for (internal/tmdb).
var sizes = map[string]bool{"w185": true, "w300": true, "w500": true, "w1280": true}

var fileRe = regexp.MustCompile(`^[A-Za-z0-9_-]+\.(jpg|png)$`)

// ValidSize tells whether size is one of the TMDB sizes tvlive uses.
func ValidSize(size string) bool { return sizes[size] }

// ValidFile tells whether file looks like a TMDB picture's name ("abc.jpg").
func ValidFile(file string) bool { return fileRe.MatchString(file) }

// Cache fetches TMDB pictures once and keeps them in Dir/<size>/<file>.
type Cache struct {
	Dir      string
	Base     string        // TMDB's image address (tmdb.DefaultImageBase when empty)
	HTTP     *http.Client  // http.DefaultClient when nil
	MaxBytes int64         // per picture (DefaultMaxBytes when 0)
	Timeout  time.Duration // per fetch (DefaultTimeout when 0)

	mu       sync.Mutex
	inflight map[string]*fetch
}

// fetch is one download several TVs wait on.
type fetch struct {
	done chan struct{}
	err  error
}

// Get returns the path of size/file on disk, fetching it from TMDB the first time.
// TVs asking the same picture at once share one fetch; a failed fetch keeps nothing.
func (c *Cache) Get(ctx context.Context, size, file string) (string, error) {
	if !ValidSize(size) || !ValidFile(file) {
		return "", fmt.Errorf("images: not a TMDB picture: %s/%s", size, file)
	}
	path := filepath.Join(c.Dir, size, file)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	key := size + "/" + file
	c.mu.Lock()
	if c.inflight == nil {
		c.inflight = map[string]*fetch{}
	}
	f := c.inflight[key]
	if f == nil {
		f = &fetch{done: make(chan struct{})}
		c.inflight[key] = f
		go c.run(key, path, f)
	}
	c.mu.Unlock()
	select {
	case <-f.done:
		if f.err != nil {
			return "", f.err
		}
		return path, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// run downloads one picture (not tied to the first TV's request: the others wait on it).
func (c *Cache) run(key, path string, f *fetch) {
	f.err = c.download(key, path)
	c.mu.Lock()
	delete(c.inflight, key)
	c.mu.Unlock()
	close(f.done)
}

func (c *Cache) download(key, path string) error {
	base := c.Base
	if base == "" {
		base = tmdb.DefaultImageBase
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	limit := c.MaxBytes
	if limit <= 0 {
		limit = DefaultMaxBytes
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	// Not the first TV's request context: the others wait on this fetch too.
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+key, nil)
	if err != nil {
		return fmt.Errorf("images: %s: %w", key, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("images: %s: %w", key, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("images: %s: HTTP %d", key, resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/") {
		return fmt.Errorf("images: %s: not a picture (%q)", key, ct)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".part-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // gone after the rename; left only on failure
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, limit+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("images: %s: %w", key, err)
	}
	if n > limit {
		return errors.New("images: " + key + ": larger than the cap")
	}
	return os.Rename(tmp.Name(), path)
}
