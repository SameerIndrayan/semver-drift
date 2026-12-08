// Package proxy is a small client for the Go module proxy protocol
// (https://go.dev/ref/mod#goproxy-protocol) and the deps.dev v3 API, with an
// on-disk cache, request timeouts, a minimum gap between requests and retry
// with exponential backoff on 429 and 5xx responses.
package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/module"
)

// ErrNotFound is returned for 404 and 410 responses. The proxy uses 410 for
// versions that exist upstream but are not served (for example, removed).
var ErrNotFound = errors.New("not found")

// Info is the JSON body of a $module/@v/$version.info response.
type Info struct {
	Version string    `json:"Version"`
	Time    time.Time `json:"Time"`
}

// Client fetches module metadata and source archives.
type Client struct {
	BaseURL    string        // module proxy, default https://proxy.golang.org
	DepsDevURL string        // deps.dev API, default https://api.deps.dev
	CacheDir   string        // "" disables the disk cache
	HTTP       *http.Client  // default has a 60 s timeout
	MaxRetries int           // retries after the first attempt, default 4
	MinGap     time.Duration // minimum time between request starts
	ListMaxAge time.Duration // version lists older than this are refetched; default 24 h
	MaxBytes   int64         // largest body accepted, default 500 MiB (the proxy's zip limit)

	// Sleep is used for backoff and rate limiting; tests replace it.
	Sleep func(time.Duration)

	mu   sync.Mutex
	last time.Time
}

// New returns a client with the public defaults and the given cache dir.
func New(cacheDir string) *Client {
	return &Client{
		BaseURL:    "https://proxy.golang.org",
		DepsDevURL: "https://api.deps.dev",
		CacheDir:   cacheDir,
		HTTP:       &http.Client{Timeout: 60 * time.Second},
		MaxRetries: 4,
		MinGap:     100 * time.Millisecond,
		ListMaxAge: 24 * time.Hour,
		MaxBytes:   500 << 20,
		Sleep:      time.Sleep,
	}
}

// List returns the raw version list for a module path. It includes
// pre-releases and may be in any order; see versions.Releases.
func (c *Client) List(ctx context.Context, path string) ([]string, error) {
	ep, err := module.EscapePath(path)
	if err != nil {
		return nil, err
	}
	body, err := c.cached(ctx, c.BaseURL+"/"+ep+"/@v/list", filepath.Join("proxy", ep, "@v", "list"), c.ListMaxAge)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", path, err)
	}
	var out []string
	for _, line := range strings.Split(string(body), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out, nil
}

// Info returns the canonical version and commit time of one version.
func (c *Client) Info(ctx context.Context, path, version string) (Info, error) {
	body, err := c.versionFile(ctx, path, version, ".info")
	if err != nil {
		return Info{}, err
	}
	var info Info
	if err := json.Unmarshal(body, &info); err != nil {
		return Info{}, fmt.Errorf("info %s@%s: %w", path, version, err)
	}
	return info, nil
}

// GoMod returns the go.mod file of one version.
func (c *Client) GoMod(ctx context.Context, path, version string) ([]byte, error) {
	return c.versionFile(ctx, path, version, ".mod")
}

// ZipPath downloads the source archive of one version into the cache (if not
// already there) and returns the path of the cached file. The cache is
// required for zips because they are extracted from disk.
func (c *Client) ZipPath(ctx context.Context, path, version string) (string, error) {
	if c.CacheDir == "" {
		return "", errors.New("zip download needs a cache directory")
	}
	ep, ev, err := escape(path, version)
	if err != nil {
		return "", err
	}
	rel := filepath.Join("proxy", ep, "@v", ev+".zip")
	if _, err := c.cached(ctx, c.BaseURL+"/"+ep+"/@v/"+ev+".zip", rel, 0); err != nil {
		return "", fmt.Errorf("zip %s@%s: %w", path, version, err)
	}
	return filepath.Join(c.CacheDir, rel), nil
}

func (c *Client) versionFile(ctx context.Context, path, version, suffix string) ([]byte, error) {
	ep, ev, err := escape(path, version)
	if err != nil {
		return nil, err
	}
	body, err := c.cached(ctx, c.BaseURL+"/"+ep+"/@v/"+ev+suffix, filepath.Join("proxy", ep, "@v", ev+suffix), 0)
	if err != nil {
		return nil, fmt.Errorf("%s %s@%s: %w", strings.TrimPrefix(suffix, "."), path, version, err)
	}
	return body, nil
}

func escape(path, version string) (string, string, error) {
	ep, err := module.EscapePath(path)
	if err != nil {
		return "", "", err
	}
	ev, err := module.EscapeVersion(version)
	if err != nil {
		return "", "", err
	}
	return ep, ev, nil
}

// cached returns the body for url, reading rel from the cache when present
// and younger than maxAge (0 means immutable, never expires).
func (c *Client) cached(ctx context.Context, url, rel string, maxAge time.Duration) ([]byte, error) {
	var file string
	if c.CacheDir != "" {
		file = filepath.Join(c.CacheDir, rel)
		if st, err := os.Stat(file); err == nil && (maxAge == 0 || time.Since(st.ModTime()) < maxAge) {
			return os.ReadFile(file)
		}
	}
	body, err := c.get(ctx, url)
	if err != nil {
		return nil, err
	}
	if file != "" {
		if err := writeAtomic(file, body); err != nil {
			return nil, err
		}
	}
	return body, nil
}

func writeAtomic(file string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// Get fetches url with the client's rate limit, retries and body size
// limit, but without the disk cache. 404 and 410 become ErrNotFound. The
// checksum database client uses it, so that a sum.golang.org outage is
// retried the same way as a proxy outage.
func (c *Client) Get(ctx context.Context, url string) ([]byte, error) {
	return c.get(ctx, url)
}

// HTTPError is a non-success response that is not a plain not-found.
type HTTPError struct {
	URL    string
	Status int
}

func (e *HTTPError) Error() string { return fmt.Sprintf("GET %s: HTTP %d", e.URL, e.Status) }

func (c *Client) get(ctx context.Context, url string) ([]byte, error) {
	backoff := 500 * time.Millisecond
	for attempt := 0; ; attempt++ {
		c.wait()
		body, retryAfter, err := c.once(ctx, url)
		if err == nil {
			return body, nil
		}
		var he *HTTPError
		retryable := errors.As(err, &he) && (he.Status == http.StatusTooManyRequests || he.Status >= 500)
		if !retryable || attempt >= c.MaxRetries || ctx.Err() != nil {
			return nil, err
		}
		d := backoff
		if retryAfter > d {
			d = retryAfter
		}
		c.Sleep(d)
		backoff *= 2
	}
}

func (c *Client) once(ctx context.Context, url string) ([]byte, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "semver-drift (research tool; +https://github.com/SameerIndrayan/semver-drift)")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, 0, fmt.Errorf("GET %s: %w (HTTP %d)", url, ErrNotFound, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, retryAfter(resp.Header.Get("Retry-After")), &HTTPError{URL: url, Status: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.MaxBytes+1))
	if err != nil {
		return nil, 0, err
	}
	if int64(len(body)) > c.MaxBytes {
		return nil, 0, fmt.Errorf("GET %s: body larger than %d bytes", url, c.MaxBytes)
	}
	return body, 0, nil
}

func retryAfter(h string) time.Duration {
	if s, err := strconv.Atoi(strings.TrimSpace(h)); err == nil && s > 0 && s <= 300 {
		return time.Duration(s) * time.Second
	}
	return 0
}

// wait enforces MinGap between the starts of consecutive requests.
func (c *Client) wait() {
	if c.MinGap <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := c.MinGap - time.Since(c.last); !c.last.IsZero() && d > 0 {
		c.Sleep(d)
	}
	c.last = time.Now()
}
