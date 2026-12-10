package apply_skills

import (
	"os"
	"path/filepath"
	"slices"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

func presetOwnsLink(skill agents.PublishedSkill, destination string, err error) bool {
	if !skill.Created || err != nil || skill.Source == "" {
		return false
	}
	if !filepath.IsAbs(destination) {
		destination = filepath.Join(filepath.Dir(skill.Target), destination)
	}
	return filepath.Clean(destination) == filepath.Clean(skill.Source)
}

// Native agents discover skills directly in the canonical directory.
// Remove only unchanged bodies created by Pandorx with no remaining references.
func (s *Service) prunePresetSkills(req Request, home string, manifest agents.Manifest, root string, current []agents.CanonicalSkill, wanted []string, report *Report, undo *undoList) []agents.CanonicalSkill {
	referenced := map[string]bool{}
	for _, published := range manifest.Global.Published {
		for _, skill := range published.Skills {
			referenced[skill.Source] = true
		}
	}
	for _, old := range manifest.Global.Canonical {
		if slices.ContainsFunc(current, func(record agents.CanonicalSkill) bool { return record.ID == old.ID }) {
			continue
		}
		expected := filepath.Join(root, canonicalSkillDirName(old.ID), "SKILL.md")
		if referenced[old.Path] || slices.Contains(wanted, old.ID) || old.Path != expected || old.Digest == "" {
			current = append(current, old)
			continue
		}
		info, err := os.Lstat(old.Path)
		if err != nil || !info.Mode().IsRegular() {
			current = append(current, old)
			continue
		}
		original, err := os.ReadFile(old.Path)
		if err != nil {
			current = append(current, old)
			continue
		}
		removed, err := s.removeCanonical(req, home, old)
		if err != nil {
			report.Skipped = append(report.Skipped, Skipped{Skill: old.ID, Reason: err.Error()})
			current = append(current, old)
			continue
		}
		if !req.DryRun && (removed.Action == ActionRemoved || removed.Action == ActionRestored) {
			undo.add(func() error { return writeFileAtomic(old.Path, original) })
		}
		report.Removed = append(report.Removed, removed)
	}
	return current
}
