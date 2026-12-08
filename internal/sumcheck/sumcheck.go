// Package sumcheck checks downloaded module zips against a Go checksum
// database (https://go.dev/ref/mod#checksum-database), normally
// sum.golang.org, the same way the go command does before it trusts a
// download.
//
// The database is a transparency log: every answer comes with a signed tree
// head, and golang.org/x/mod/sumdb checks the signature, the inclusion of the
// record in the tree and that every tree head it has seen is consistent with
// the earlier ones. This package supplies the network and cache operations
// for that client, reads GOSUMDB, GONOSUMDB and GOPRIVATE with the go
// command's meaning, and compares the record's h1: hash with the hash of the
// zip that the proxy served.
package sumcheck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/mod/sumdb"
	"golang.org/x/mod/sumdb/note"
)

// Known checksum databases and their verifier keys, copied from the go
// command (cmd/go/internal/modfetch/key.go). sum.golang.google.cn is a
// mirror of sum.golang.org that signs with the same key.
var knownKeys = map[string]string{
	"sum.golang.org": "sum.golang.org+033de0ae+Ac4zctda0e5eza+HJyk9SxEdh+s3Ux18htTTAD8OuAn8",
}

const defaultDB = "sum.golang.org"

// Fetcher performs one HTTP GET; proxy.Client implements it with retries
// and backoff. It must return an error for every non-200 response.
type Fetcher interface {
	Get(ctx context.Context, url string) ([]byte, error)
}

// ErrSkipped is returned by Verify for modules that GONOSUMDB (or GOPRIVATE)
// excludes from the checksum database. The go command accepts such
// downloads unverified, and so does the analyzer.
var ErrSkipped = sumdb.ErrGONOSUMDB

// MismatchError means the zip the proxy served does not hash to the value
// recorded in the checksum database.
type MismatchError struct {
	Module, Version string
	Got             string // h1: hash of the downloaded zip
	Want            string // h1: hash in the checksum database
	DB              string // database name, e.g. sum.golang.org
}

func (e *MismatchError) Error() string {
	return fmt.Sprintf("checksum mismatch for %s@%s: downloaded zip has %s, %s records %s; the proxy served different code than was published",
		e.Module, e.Version, e.Got, e.DB, e.Want)
}

// UnavailableError means the checksum database could not give a verified
// answer: it was unreachable, returned an error, had no record, or failed
// the log's signature or consistency checks.
type UnavailableError struct {
	Module, Version string
	DB              string
	Err             error
}

func (e *UnavailableError) Error() string {
	return fmt.Sprintf("cannot verify %s@%s against checksum database %s: %v", e.Module, e.Version, e.DB, e.Err)
}

func (e *UnavailableError) Unwrap() error { return e.Err }

// Verifier looks up module hashes in one checksum database.
type Verifier struct {
	name    string
	nosumdb string
	ops     *ops

	mu     sync.Mutex
	client *sumdb.Client
}

// FromEnv builds a verifier from the go command's environment variables:
// GOSUMDB (empty means sum.golang.org, "off" disables checking and returns
// nil) and GONOSUMDB, which defaults to GOPRIVATE.
func FromEnv(getenv func(string) string, f Fetcher, cacheDir string) (*Verifier, error) {
	nosum := getenv("GONOSUMDB")
	if nosum == "" {
		nosum = getenv("GOPRIVATE")
	}
	return New(getenv("GOSUMDB"), nosum, f, cacheDir)
}

// New returns a verifier for the database described by gosumdb, in the
// GOSUMDB format: "", "off", a known name ("sum.golang.org"), a verifier key
// ("name+hash+key"), optionally followed by a space and the base URL to use
// instead of https://name. nosumdb is a comma-separated list of module path
// prefix patterns (GONOSUMDB syntax) that are not looked up. cacheDir holds
// the latest signed tree head, looked-up records and log tiles; "" keeps
// them in memory only. New returns nil, nil when gosumdb is "off".
func New(gosumdb, nosumdb string, f Fetcher, cacheDir string) (*Verifier, error) {
	fields := strings.Fields(gosumdb)
	if len(fields) == 0 {
		fields = []string{defaultDB}
	}
	if len(fields) == 1 && fields[0] == "off" {
		return nil, nil
	}
	if len(fields) > 2 {
		return nil, fmt.Errorf("GOSUMDB %q: want \"name\", \"name+key\" or \"name+key url\"", gosumdb)
	}
	key := fields[0]
	base := ""
	if key == "sum.golang.google.cn" {
		key, base = knownKeys[defaultDB], "https://sum.golang.google.cn"
	} else if k, ok := knownKeys[key]; ok {
		key = k
	}
	verifier, err := note.NewVerifier(key)
	if err != nil {
		return nil, fmt.Errorf("GOSUMDB %q: %v (an unknown database needs its full verifier key)", gosumdb, err)
	}
	name := verifier.Name()
	if base == "" {
		base = "https://" + name
	}
	if len(fields) == 2 {
		u, err := url.Parse(fields[1])
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return nil, fmt.Errorf("GOSUMDB %q: invalid URL %q", gosumdb, fields[1])
		}
		base = strings.TrimSuffix(fields[1], "/")
	}
	o := &ops{key: key, base: base, fetch: f, cacheDir: cacheDir, config: map[string][]byte{}}
	v := &Verifier{name: name, nosumdb: nosumdb, ops: o}
	v.client = v.newClient()
	return v, nil
}

func (v *Verifier) newClient() *sumdb.Client {
	c := sumdb.NewClient(v.ops)
	if v.nosumdb != "" {
		c.SetGONOSUMDB(v.nosumdb)
	}
	return c
}

// lookup runs one Lookup. sumdb.Client remembers failed lookups for its
// whole lifetime, so after a failure that may be temporary (network, HTTP
// status) the client is replaced; a long-running server then recovers when
// the database comes back. The latest signed tree head lives in ops, which
// is shared, so the new client still checks consistency with everything
// seen before. After a security error the client is kept and stays failed.
func (v *Verifier) lookup(path, version string) ([]string, error) {
	v.mu.Lock()
	c := v.client
	v.mu.Unlock()
	lines, err := c.Lookup(path, version)
	if err != nil && !errors.Is(err, sumdb.ErrGONOSUMDB) && v.ops.securityMsg() == "" {
		v.mu.Lock()
		if v.client == c {
			v.client = v.newClient()
		}
		v.mu.Unlock()
	}
	return lines, err
}

// Name is the database name, e.g. "sum.golang.org".
func (v *Verifier) Name() string { return v.name }

// Verify checks that h1, the dirhash of the downloaded zip (as computed by
// fetch.Hash), is the hash the checksum database records for
// modPath@version. It returns nil on a match, ErrSkipped for GONOSUMDB
// modules, *MismatchError when the hashes differ and *UnavailableError when
// no verified answer could be obtained.
func (v *Verifier) Verify(ctx context.Context, modPath, version, h1 string) error {
	type result struct {
		lines []string
		err   error
	}
	// sumdb.Client has no context parameter; run the lookup aside so that a
	// cancelled context still returns promptly. The HTTP client's own
	// timeout ends the abandoned request.
	done := make(chan result, 1)
	go func() {
		lines, err := v.lookup(modPath, version)
		done <- result{lines, err}
	}()
	var r result
	select {
	case r = <-done:
	case <-ctx.Done():
		return &UnavailableError{Module: modPath, Version: version, DB: v.name, Err: ctx.Err()}
	}
	if errors.Is(r.err, sumdb.ErrGONOSUMDB) {
		return ErrSkipped
	}
	if r.err != nil {
		// Lookup prefixes "path@version: " and flattens the cause to text;
		// drop the prefix, which UnavailableError already prints.
		err := r.err
		if msg := strings.TrimPrefix(err.Error(), modPath+"@"+version+": "); msg != err.Error() {
			err = errors.New(msg)
		}
		if msg := v.ops.securityMsg(); msg != "" {
			err = fmt.Errorf("%w: %s", err, msg)
		}
		return &UnavailableError{Module: modPath, Version: version, DB: v.name, Err: err}
	}
	// Lookup returns the lines that start with "path version ", so the
	// "path version/go.mod h1:..." line is already excluded.
	for _, line := range r.lines {
		f := strings.Fields(line)
		if len(f) != 3 || !strings.HasPrefix(f[2], "h1:") {
			continue
		}
		if f[2] == h1 {
			return nil
		}
		return &MismatchError{Module: modPath, Version: version, Got: h1, Want: f[2], DB: v.name}
	}
	return &UnavailableError{Module: modPath, Version: version, DB: v.name,
		Err: errors.New("record has no h1: line for the zip")}
}

// ops implements sumdb.ClientOps.
type ops struct {
	key      string
	base     string
	fetch    Fetcher
	cacheDir string

	mu       sync.Mutex
	config   map[string][]byte // in-memory config when cacheDir is ""
	security string
}

func (o *ops) ReadRemote(path string) ([]byte, error) {
	return o.fetch.Get(context.Background(), o.base+path)
}

func (o *ops) configFile(file string) string {
	return filepath.Join(o.cacheDir, "config", filepath.FromSlash(file))
}

func (o *ops) ReadConfig(file string) ([]byte, error) {
	if file == "key" {
		return []byte(o.key), nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.cacheDir == "" {
		return o.config[file], nil
	}
	b, err := os.ReadFile(o.configFile(file))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil // start from the empty tree
	}
	return b, err
}

// WriteConfig stores the latest signed tree head. The compare-and-swap is
// only safe within one process; two processes sharing a cache can at worst
// overwrite a newer tree head with an older consistent one.
func (o *ops) WriteConfig(file string, old, new []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.cacheDir == "" {
		if !bytes.Equal(o.config[file], old) {
			return sumdb.ErrWriteConflict
		}
		o.config[file] = append([]byte(nil), new...)
		return nil
	}
	p := o.configFile(file)
	cur, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !bytes.Equal(cur, old) {
		return sumdb.ErrWriteConflict
	}
	return writeAtomic(p, new)
}

func (o *ops) ReadCache(file string) ([]byte, error) {
	if o.cacheDir == "" {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(filepath.Join(o.cacheDir, filepath.FromSlash(file)))
}

// WriteCache is best effort: a failed write only costs a refetch.
func (o *ops) WriteCache(file string, data []byte) {
	if o.cacheDir != "" {
		_ = writeAtomic(filepath.Join(o.cacheDir, filepath.FromSlash(file)), data)
	}
}

func (o *ops) Log(string) {}

// SecurityError is called when the database contradicts itself (a forked
// log or a bad signature). The client then returns sumdb.ErrSecurity, and
// Verify reports the message with it.
func (o *ops) SecurityError(msg string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.security = strings.TrimSpace(msg)
}

func (o *ops) securityMsg() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.security
}

func writeAtomic(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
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
