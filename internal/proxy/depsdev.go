package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	"golang.org/x/mod/module"
)

// ErrDepsDevOff is returned by the deps.dev methods when DepsDevURL is
// empty, so that callers that treat deps.dev as optional can turn it off.
var ErrDepsDevOff = errors.New("deps.dev lookups are turned off")

// VersionMeta is the subset of a deps.dev v3 version record that the study
// uses: when the version was published and its declared licences.
type VersionMeta struct {
	PublishedAt time.Time `json:"publishedAt"`
	Licenses    []string  `json:"licenses"`
}

// DepsDevVersion returns deps.dev's record of one Go module version.
// Endpoint: GET /v3/systems/go/packages/{name}/versions/{version}.
func (c *Client) DepsDevVersion(ctx context.Context, path, version string) (VersionMeta, error) {
	if c.DepsDevURL == "" {
		return VersionMeta{}, ErrDepsDevOff
	}
	u := fmt.Sprintf("%s/v3/systems/go/packages/%s/versions/%s",
		c.DepsDevURL, url.PathEscape(path), url.PathEscape(version))
	ep, ev, err := escape(path, version)
	if err != nil {
		return VersionMeta{}, err
	}
	body, err := c.cached(ctx, u, filepath.Join("depsdev", ep, ev+".json"), 0)
	if err != nil {
		return VersionMeta{}, fmt.Errorf("deps.dev %s@%s: %w", path, version, err)
	}
	var m VersionMeta
	if err := json.Unmarshal(body, &m); err != nil {
		return VersionMeta{}, fmt.Errorf("deps.dev %s@%s: %w", path, version, err)
	}
	return m, nil
}

// PackageVersion is one entry of a deps.dev package's version list.
type PackageVersion struct {
	Version     string    `json:"version"`
	PublishedAt time.Time `json:"publishedAt"`
	IsDefault   bool      `json:"isDefault"`
}

// DepsDevPackage returns every version deps.dev knows for a Go module, with
// publication times. Endpoint: GET /v3/systems/go/packages/{name}. The list
// changes as new versions appear, so it expires like the proxy list.
func (c *Client) DepsDevPackage(ctx context.Context, path string) ([]PackageVersion, error) {
	if c.DepsDevURL == "" {
		return nil, ErrDepsDevOff
	}
	u := fmt.Sprintf("%s/v3/systems/go/packages/%s", c.DepsDevURL, url.PathEscape(path))
	ep, err := module.EscapePath(path)
	if err != nil {
		return nil, err
	}
	body, err := c.cached(ctx, u, filepath.Join("depsdev", ep, "package.json"), c.ListMaxAge)
	if err != nil {
		return nil, fmt.Errorf("deps.dev %s: %w", path, err)
	}
	var raw struct {
		Versions []struct {
			VersionKey struct {
				Version string `json:"version"`
			} `json:"versionKey"`
			PublishedAt time.Time `json:"publishedAt"`
			IsDefault   bool      `json:"isDefault"`
		} `json:"versions"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("deps.dev %s: %w", path, err)
	}
	out := make([]PackageVersion, 0, len(raw.Versions))
	for _, v := range raw.Versions {
		out = append(out, PackageVersion{Version: v.VersionKey.Version, PublishedAt: v.PublishedAt, IsDefault: v.IsDefault})
	}
	return out, nil
}
