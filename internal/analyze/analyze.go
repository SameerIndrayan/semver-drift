// Package analyze runs the whole pipeline for one release pair: download
// both source zips through the proxy client, extract them safely, load their
// exported APIs and compare them.
package analyze

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/fetch"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/store"
	"github.com/SameerIndrayan/semver-drift/internal/sumcheck"
	"github.com/SameerIndrayan/semver-drift/internal/surface"
	"golang.org/x/mod/semver"
)

// Analyzer holds the proxy client and the directory where sources are
// extracted.
type Analyzer struct {
	Proxy  *proxy.Client
	SrcDir string
	Limits fetch.Limits
	// Sums, when set, checks every downloaded zip against the checksum
	// database before it is extracted. A mismatch or an unreachable
	// database makes that release unknown. nil trusts the proxy.
	Sums *sumcheck.Verifier
	// Store, when set, is read before a pair is analysed and written
	// after a compatible or breaking result. A stored file that fails its
	// checks is deleted and the pair analysed again.
	Store *store.Store
	// Logf, when set, receives notes about the store (a rejected file, a
	// failed write). Store problems never fail an analysis.
	Logf    func(format string, args ...any)
	surface map[string]*surface.Surface // in-process cache of loaded releases
}

// New returns an analyzer that keeps downloads and extracted sources under
// cacheDir.
func New(client *proxy.Client, cacheDir string) *Analyzer {
	return &Analyzer{Proxy: client, SrcDir: filepath.Join(cacheDir, "src"), surface: map[string]*surface.Surface{}}
}

// Timing records where the time of one Diff call went.
type Timing struct {
	Fetch time.Duration `json:"fetch_ns"`
	Load  time.Duration `json:"load_ns"`
	Diff  time.Duration `json:"diff_ns"`
	// FromStore is true when the report was read from the store and
	// nothing was downloaded, loaded or compared.
	FromStore bool `json:"from_store"`
}

// Diff compares module@old with module@new. Download, extraction and load
// failures of either release produce an "unknown" report with the reason,
// not an error, so that a study over many pairs keeps going; only invalid
// arguments return an error. With a Store, a pair analysed before (by this
// or another process) is answered from disk.
func (a *Analyzer) Diff(ctx context.Context, module, old, new string) (*drift.Report, Timing, error) {
	var tm Timing
	if !semver.IsValid(old) || !semver.IsValid(new) {
		return nil, tm, fmt.Errorf("versions must be semantic versions like v1.2.3, got %q and %q", old, new)
	}
	if a.Store != nil {
		r, err := a.Store.Get(module, old, new)
		switch {
		case err == nil:
			tm.FromStore = true
			return r, tm, nil
		case errors.Is(err, store.ErrNotFound):
		case errors.Is(err, store.ErrCorrupt):
			a.logf("re-analysing %s: %v", store.Key(module, old, new), err)
			if err := a.Store.Remove(module, old, new); err != nil {
				a.logf("%v", err)
			}
		default:
			a.logf("reading stored report: %v", err)
		}
	}
	t0 := time.Now()
	oldDir, oldErr := a.fetch(ctx, module, old)
	newDir, newErr := a.fetch(ctx, module, new)
	tm.Fetch = time.Since(t0)

	t1 := time.Now()
	so := a.load(oldDir, oldErr, module, old)
	sn := a.load(newDir, newErr, module, new)
	tm.Load = time.Since(t1)

	t2 := time.Now()
	r := drift.Compare(so, sn)
	tm.Diff = time.Since(t2)

	// Only results from two complete downloads are kept; Put itself
	// leaves out every unknown verdict.
	if a.Store != nil && oldErr == nil && newErr == nil && ctx.Err() == nil {
		if _, err := a.Store.Put(r); err != nil {
			a.logf("storing %s: %v", store.Key(module, old, new), err)
		}
	}
	return r, tm, nil
}

func (a *Analyzer) logf(format string, args ...any) {
	if a.Logf != nil {
		a.Logf(format, args...)
	}
}

func (a *Analyzer) fetch(ctx context.Context, module, version string) (string, error) {
	zipFile, err := a.Proxy.ZipPath(ctx, module, version)
	if err != nil {
		return "", err
	}
	if a.Sums != nil {
		if err := a.verify(ctx, zipFile, module, version); err != nil {
			return "", err
		}
	}
	res, err := fetch.Extract(zipFile, module, version, a.SrcDir, a.Limits)
	if err != nil {
		return "", err
	}
	return res.Dir, nil
}

// verify checks the zip's h1: hash before any of its files is written. A
// zip that does not match is deleted from the download cache, so the next
// run downloads it again instead of failing on the same bad copy forever.
// Modules excluded by GONOSUMDB or GOPRIVATE are accepted unverified, as
// the go command does.
func (a *Analyzer) verify(ctx context.Context, zipFile, module, version string) error {
	h1, err := fetch.Hash(zipFile)
	if err != nil {
		os.Remove(zipFile)
		return err
	}
	err = a.Sums.Verify(ctx, module, version, h1)
	var me *sumcheck.MismatchError
	switch {
	case err == nil, errors.Is(err, sumcheck.ErrSkipped):
		return nil
	case errors.As(err, &me):
		os.Remove(zipFile)
	}
	return err
}

func (a *Analyzer) load(dir string, fetchErr error, module, version string) *surface.Surface {
	key := module + "@" + version
	if s, ok := a.surface[key]; ok {
		return s
	}
	if fetchErr != nil {
		return &surface.Surface{Module: module, Version: version, Errors: []string{fetchErr.Error()}}
	}
	s, err := surface.Load(dir, module, version)
	if err != nil {
		return &surface.Surface{Module: module, Version: version, Errors: []string{err.Error()}}
	}
	a.surface[key] = s
	return s
}
