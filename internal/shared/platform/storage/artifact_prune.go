package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// artifactDigestRe is the name of a complete object: the SHA-256 digest.
var artifactDigestRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// storedArtifact is one complete object found in a store.
type storedArtifact struct {
	hash    string
	size    int64
	modTime time.Time
}

// PruneOptions is one explicit prune of a store. The zero Apply is a dry run.
type PruneOptions struct {
	Before     time.Time
	Apply      bool
	Force      bool
	Retention  domain.ArtifactRetention
	References map[string][]domain.ArtifactReference
}

// PruneReport is what a prune found and did. Both modes evaluate the same
// rule, so a dry run counts exactly what an apply would delete.
type PruneReport struct {
	Before           time.Time                  `json:"before"`
	Applied          bool                       `json:"applied"`
	Owner            string                     `json:"owner"`
	Retention        domain.ArtifactRetention   `json:"retention"`
	Scanned          int                        `json:"scanned"`
	WouldPrune       int                        `json:"would_prune"`
	Pruned           int                        `json:"pruned"`
	Protected        int                        `json:"protected"`
	BrokenReferences []domain.ArtifactReference `json:"broken_references,omitempty"`
}

// Prune applies one store's retention to the objects older than the cutoff.
// Live references are protected; Force breaks and reports them, and it is the
// only way to prune durable content. Without Apply nothing is deleted.
func (s *ArtifactStore) Prune(opts PruneOptions) (PruneReport, error) {
	if opts.Before.IsZero() {
		return PruneReport{}, fmt.Errorf("artifact prune: cutoff is required")
	}
	retention, err := domain.ParseArtifactRetention(string(opts.Retention))
	if err != nil {
		return PruneReport{}, err
	}
	report := PruneReport{Before: opts.Before.UTC(), Applied: opts.Apply, Owner: s.owner, Retention: retention}
	root, err := os.OpenRoot(s.root)
	if errors.Is(err, fs.ErrNotExist) {
		return report, nil
	}
	if err != nil {
		return report, fmt.Errorf("artifact store: open root %q: %w", s.root, err)
	}
	defer root.Close()
	objects, err := listArtifactObjects(root)
	if err != nil {
		return report, err
	}
	report.Scanned = len(objects)
	if opts.Apply && retention.RequiresForce() && !opts.Force {
		return report, fmt.Errorf("%w: owner %q is durable; pass --force to prune it", domain.ErrArtifactRetentionRefused, s.owner)
	}
	for _, object := range objects {
		if !object.modTime.Before(opts.Before.UTC()) {
			continue
		}
		references := opts.References[object.hash]
		if len(references) > 0 && !opts.Force {
			report.Protected++
			continue
		}
		if opts.Apply {
			rel, err := objectRel(object.hash)
			if err != nil {
				return report, err
			}
			if err := removeArtifactObject(root, rel); err != nil {
				return report, err
			}
			report.Pruned++
		} else {
			report.WouldPrune++
		}
		report.BrokenReferences = append(report.BrokenReferences, references...)
	}
	sort.Slice(report.BrokenReferences, func(i, j int) bool {
		return report.BrokenReferences[i].Source < report.BrokenReferences[j].Source
	})
	return report, nil
}

// listArtifactObjects walks the content-addressed layout without following
// symlinks: only complete objects count, temporary files are ignored.
func listArtifactObjects(root *os.Root) ([]storedArtifact, error) {
	var objects []storedArtifact
	err := fs.WalkDir(root.FS(), artifactObjectDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		name := entry.Name()
		if entry.IsDir() || !entry.Type().IsRegular() || !artifactDigestRe.MatchString(name) ||
			filepath.Base(filepath.Dir(path)) != name[:2] {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("artifact store: stat %q: %w", path, err)
		}
		objects = append(objects, storedArtifact{
			hash:    domain.ArtifactHashPrefix + name,
			size:    info.Size(),
			modTime: info.ModTime().UTC(),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("artifact store: list objects: %w", err)
	}
	return objects, nil
}

// removeArtifactObject deletes one object; a missing object is already the
// wanted state. os.Root keeps the removal confined and never follows a
// symlink to its target.
func removeArtifactObject(root *os.Root, rel string) error {
	if err := root.Remove(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("artifact store: remove %q: %w", rel, err)
	}
	return nil
}
