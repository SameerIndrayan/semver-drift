package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"time"
)

// VersionMeta is the subset of a deps.dev v3 version record that the study
// uses: when the version was published and its declared licences.
type VersionMeta struct {
	PublishedAt time.Time `json:"publishedAt"`
	Licenses    []string  `json:"licenses"`
}

// DepsDevVersion returns deps.dev's record of one Go module version.
// Endpoint: GET /v3/systems/go/packages/{name}/versions/{version}.
func (c *Client) DepsDevVersion(ctx context.Context, path, version string) (VersionMeta, error) {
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
