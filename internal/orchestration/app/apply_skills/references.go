package apply_skills

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

const referenceAssets = "assets/pandorx/references"

func publishPandorxReferences(home string, req Request, pub *publishedBody, undo *undoList) error {
	entries, err := governance.PandorxReferenceFiles.ReadDir(referenceAssets)
	if err != nil {
		return err
	}
	dir := filepath.Join(filepath.Dir(pub.record.Path), "references")
	if err := assertNoSymlinkPath(home, dir); err != nil {
		return err
	}
	managed := make(map[string]string)
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(dir, name)
		data, err := governance.PandorxReferenceFiles.ReadFile(referenceAssets + "/" + name)
		if err != nil {
			return err
		}
		old, err := readCanonicalFile(path)
		missing := errors.Is(err, os.ErrNotExist)
		if err != nil && !missing {
			return err
		}
		previous := pub.record.References[name]
		if !missing && digest(old) == digest(data) {
			if previous != "" {
				managed[name] = digest(data)
			}
			continue
		}
		if !missing && digest(old) != previous {
			return fmt.Errorf("reference %s has local edits", path)
		}
		managed[name] = digest(data)
		if req.DryRun {
			continue
		}
		if err := writeFileAtomic(path, data); err != nil {
			return err
		}
		undo.add(func() error {
			if missing {
				return removeFile(path)
			}
			return writeFileAtomic(path, old)
		})
	}
	pub.record.References = managed
	return nil
}

func removePandorxReferences(home string, record agents.CanonicalSkill) error {
	if len(record.References) == 0 {
		return nil
	}
	dir := filepath.Join(filepath.Dir(record.Path), "references")
	if err := assertNoSymlinkPath(home, dir); err != nil {
		return err
	}
	for name, want := range record.References {
		if !filepath.IsLocal(name) || filepath.Base(name) != name {
			return fmt.Errorf("invalid reference name %q", name)
		}
		path := filepath.Join(dir, name)
		data, err := readCanonicalFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if digest(data) == want {
			if err := removeFile(path); err != nil {
				return err
			}
		}
	}
	return nil
}
