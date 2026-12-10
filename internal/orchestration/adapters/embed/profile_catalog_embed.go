// Package embed holds the adapter that serves the profiles compiled into
// the binary with go:embed.
package embed

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/profiles"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

//go:embed all:profiles
var builtinProfiles embed.FS

var _ profiles.Catalog = (*ProfileCatalogEmbed)(nil)

// ProfileCatalogEmbed reads profiles/<name>/profile.yaml and
// profiles/<name>/guidelines/*.md from an embedded filesystem.
type ProfileCatalogEmbed struct{ fsys fs.FS }

// NewProfileCatalogEmbed serves the profiles shipped in the binary.
func NewProfileCatalogEmbed() *ProfileCatalogEmbed {
	return &ProfileCatalogEmbed{fsys: builtinProfiles}
}

func newProfileCatalogFS(fsys fs.FS) *ProfileCatalogEmbed { return &ProfileCatalogEmbed{fsys: fsys} }

// List loads and validates every profile, ordered by name. Any invalid
// profile fails the whole load: a broken profile must not be silently dropped.
func (c *ProfileCatalogEmbed) List(_ context.Context) ([]orchestration.Profile, error) {
	entries, err := fs.ReadDir(c.fsys, "profiles")
	if err != nil {
		return nil, fmt.Errorf("profiles: read root: %w", err)
	}
	var out []orchestration.Profile
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p, err := c.load(e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (c *ProfileCatalogEmbed) load(dir string) (orchestration.Profile, error) {
	raw, err := fs.ReadFile(c.fsys, path.Join("profiles", dir, "profile.yaml"))
	if err != nil {
		return orchestration.Profile{}, fmt.Errorf("profiles: %s: %w", dir, err)
	}
	var p orchestration.Profile
	if err := yaml.Unmarshal(raw, &p); err != nil {
		return orchestration.Profile{}, fmt.Errorf("profiles: %s: parse: %w", dir, err)
	}
	if p.Name != dir {
		return orchestration.Profile{}, fmt.Errorf("profiles: directory %q holds profile named %q", dir, p.Name)
	}
	p.Guidelines = map[string]string{}
	gdir := path.Join("profiles", dir, "guidelines")
	files, err := fs.ReadDir(c.fsys, gdir)
	if err == nil {
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".md") {
				continue
			}
			b, err := fs.ReadFile(c.fsys, path.Join(gdir, f.Name()))
			if err != nil {
				return orchestration.Profile{}, fmt.Errorf("profiles: %s: %w", dir, err)
			}
			p.Guidelines[strings.TrimSuffix(f.Name(), ".md")] = string(b)
		}
	}
	if err := p.Validate(); err != nil {
		return orchestration.Profile{}, err
	}
	return p, nil
}
