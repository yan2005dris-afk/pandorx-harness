// Package artifacts is the disk adapter of the chat context artifacts.
//
// It writes the report of every stage of a work item as Markdown under a
// root directory: one folder per work item, one file per stage
// (plan.md, apply.md, review.md), and the board of the tree at the root.
//
// The tree lives under pdd/: PDD is the methodology of this repository
// (docs/pdd/), and the artifacts of a work item are the trace of what that
// work produced. ADR 0016 fixes the single path.
//
// Dependency direction:
//
//	internal/orchestration/adapters/artifacts  →  internal/orchestration/application/report
//	internal/orchestration/adapters/artifacts  →  internal/orchestration/domain
package artifacts

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/report"
)

// PddDirName is the name of the directory that holds the artifacts of a
// workspace. ADR 0016 fixes it: PDD is the methodology, and one tree
// carries its artifacts.
const PddDirName = "pdd"

// LegacyDirName is the name the tree had before ADR 0016. A workspace
// that already wrote its artifacts there keeps being readable: the store
// reads both names and only ever writes PddDirName.
const LegacyDirName = "odd"

// TasksDirName is the name of the directory that holds the task
// specifications, e.g. pdd/tasks/<slug>.md.
const TasksDirName = "tasks"

// ActiveDirName is the subdirectory under the store root where active
// work items artifacts are saved. New artifacts always land here;
// ListArtifacts only scans this folder so context/, tasks/ and
// archive/ never get confused with a work item.
const ActiveDirName = "active"

// ArchiveDirName is the subdirectory under the store root where closed
// work items artifacts are moved after a work item is merged/completed.
const ArchiveDirName = "archive"

// Kanban column directory names matching Shortcut Boards workflow.
const (
	PlanColDir     = "plan"
	ProgressColDir = "progress"
	ReviewColDir   = "review"
	ArchiveColDir  = "archive"
)

// fileMode is the mode of every file the store writes.
const fileMode = 0o644

// dirMode is the mode of every directory the store creates.
const dirMode = 0o755

// Store writes the artifacts as Markdown under a root directory.
type Store struct {
	root string
}

// The store is the disk implementation of the port of the use case.
var _ report.Store = (*Store)(nil)

// NewStore returns a Store rooted at root. The root is created when it
// does not exist.
func NewStore(root string) *Store {
	return &Store{root: root}
}

// DefaultRoot returns the root of the artifacts tree of a workspace.
//
// The tree lives under pdd/ (ADR 0016). A workspace that only has the
// legacy odd/ tree resolves to it, so the rename does not hide work that
// was already written and the store keeps reading and writing one single
// root. Migrating is an explicit move of the directory: once pdd/ exists
// it wins, and the legacy tree stops being read.
func DefaultRoot(workspace string) string {
	if workspace == "" {
		return PddDirName
	}
	pdd := filepath.Join(workspace, PddDirName)
	if _, err := os.Stat(pdd); err == nil {
		return pdd
	}
	legacy := filepath.Join(workspace, LegacyDirName)
	if _, err := os.Stat(legacy); err == nil {
		return legacy
	}
	return pdd
}

// Root returns the root directory of the store.
func (s *Store) Root() string {
	return s.root
}

// SaveArtifact writes the artifact and returns the path it wrote to.
//
// The artifact always lands in <root>/active/<slug>/<stage>.md. The work
// item that leaves no slug is refused: the store never writes into a
// nameless folder. ListArtifacts only scans the active folder so
// context/, tasks/ and archive/ are never confused with a work item.
func (s *Store) SaveArtifact(ctx context.Context, a orchestration.Artifact) (string, error) {
	if err := a.Validate(); err != nil {
		return "", fmt.Errorf("artifacts: %w", err)
	}
	slug := orchestration.Slug(a.WorkItem)
	if slug == "" {
		return "", fmt.Errorf("artifacts: work item %q leaves no slug", a.WorkItem)
	}
	name := a.Stage.FileName()
	if name == "" {
		return "", fmt.Errorf("artifacts: unknown stage %q", a.Stage)
	}

	dir := filepath.Join(s.root, ActiveDirName, slug)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return "", fmt.Errorf("artifacts: create %s: %w", dir, err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(report.Render(a)), fileMode); err != nil {
		return "", fmt.Errorf("artifacts: write %s: %w", path, err)
	}
	// WriteFile only applies the mode when it creates the file: an
	// explicit Chmod keeps the mode of a rewritten artifact stable.
	if err := os.Chmod(path, fileMode); err != nil {
		return "", fmt.Errorf("artifacts: chmod %s: %w", path, err)
	}
	return path, nil
}

// SaveTask writes the task specification for the given slug under
// <root>/tasks/<slug>.md. If the file already exists, its content is
// preserved byte-for-byte and the existing path is returned without
// error (non-destructive, idempotent).
func (s *Store) SaveTask(ctx context.Context, slug, content string) (string, error) {
	if slug == "" {
		return "", fmt.Errorf("artifacts: task slug is required")
	}

	path := filepath.Join(s.root, TasksDirName, slug+".md")

	// Non-destructive invariant H-9: never overwrite a task spec a human
	// may have authored.
	if _, err := os.Stat(path); err == nil {
		return path, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("artifacts: stat %s: %w", path, err)
	}

	dir := filepath.Join(s.root, TasksDirName)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return "", fmt.Errorf("artifacts: create %s: %w", dir, err)
	}
	if err := os.WriteFile(path, []byte(content), fileMode); err != nil {
		return "", fmt.Errorf("artifacts: write %s: %w", path, err)
	}
	if err := os.Chmod(path, fileMode); err != nil {
		return "", fmt.Errorf("artifacts: chmod %s: %w", path, err)
	}
	return path, nil
}

// ListArtifacts reports every artifact under the active folder of the store.
//
// The walk is one level deep: every subdirectory of pdd/active/ is a work
// item, and every plan.md, apply.md or review.md inside it is one
// artifact. The name of the item is read back from the document itself:
// the folder carries the slug, and the slug does not carry the name back.
//
// Never scans context/, tasks/ or archive/: only pdd/active/ is read so
// those folders are never confused with a work item.
func (s *Store) ListArtifacts(ctx context.Context) ([]orchestration.ArtifactRef, error) {
	dir := filepath.Join(s.root, ActiveDirName)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("artifacts: read %s: %w", dir, err)
	}

	var refs []orchestration.ArtifactRef
	for _, d := range entries {
		if !d.IsDir() {
			continue
		}
		slug := d.Name()
		dirPath := filepath.Join(dir, slug)
		files, err := os.ReadDir(dirPath)
		if err != nil {
			return nil, fmt.Errorf("artifacts: read %s: %w", dirPath, err)
		}
		for _, f := range files {
			if f.IsDir() {
				continue
			}
			stage, ok := stageOf(f.Name())
			if !ok {
				continue
			}
			info, err := f.Info()
			if err != nil {
				return nil, fmt.Errorf("artifacts: stat %s: %w", filepath.Join(dirPath, f.Name()), err)
			}
			path := filepath.Join(dirPath, f.Name())
			refs = append(refs, orchestration.ArtifactRef{
				WorkItem:  workItemOf(path, slug),
				Slug:      slug,
				Stage:     stage,
				Path:      path,
				UpdatedAt: info.ModTime(),
			})
		}
	}

	sort.Slice(refs, func(i, j int) bool {
		if refs[i].Slug != refs[j].Slug {
			return refs[i].Slug < refs[j].Slug
		}
		return stageRank(refs[i].Stage) < stageRank(refs[j].Stage)
	})
	return refs, nil
}

// workItemOf reads the name of the item back from the document. A
// document that does not declare one falls back to the name of the
// folder.
func workItemOf(path, slug string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return slug
	}
	if item := report.WorkItemOf(string(data)); item != "" {
		return item
	}
	return slug
}

// stageOf returns the stage a file holds, if it holds one.
func stageOf(name string) (orchestration.ArtifactStage, bool) {
	for _, stage := range []orchestration.ArtifactStage{
		orchestration.ArtifactStagePlan,
		orchestration.ArtifactStageApply,
		orchestration.ArtifactStageReview,
	} {
		if stage.FileName() == name {
			return stage, true
		}
	}
	return "", false
}

// stageRank is the order of the stages in the flow.
func stageRank(stage orchestration.ArtifactStage) int {
	switch stage {
	case orchestration.ArtifactStagePlan:
		return 0
	case orchestration.ArtifactStageApply:
		return 1
	case orchestration.ArtifactStageReview:
		return 2
	}
	return 3
}

// WorkItemRef is the lightweight summary of a work item in the pdd tree.
type WorkItemRef struct {
	Slug   string `json:"slug"`
	Title  string `json:"title,omitempty"`
	Stage  string `json:"stage"` // "plan" | "apply" | "review" | "archived"
	Active bool   `json:"active"`
}

// WorkItemContent holds the artifact markdown bodies of a work item.
type WorkItemContent struct {
	Slug   string `json:"slug"`
	Plan   string `json:"plan,omitempty"`
	Apply  string `json:"apply,omitempty"`
	Review string `json:"review,omitempty"`
}

// ListWorkItems lists all active and archived work items found in the pdd tree.
// It scans the Shortcut-style Kanban columns (plan/, progress/, review/, archive/)
// and falls back seamlessly to the legacy active/<slug>/ and archive/<slug>/ layout.
func (s *Store) ListWorkItems(ctx context.Context) ([]WorkItemRef, error) {
	var items []WorkItemRef
	seen := make(map[string]bool)

	// 1. Scan Shortcut Kanban columns (flat files: <id>-<slug>.md or <slug>.md)
	scanColumn := func(colDir, stageName string, active bool) error {
		dir := filepath.Join(s.root, colDir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("artifacts: read %s: %w", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			fileName := e.Name()
			slug := strings.TrimSuffix(fileName, ".md")
			// Strip numeric prefixes like 045- if present for the canonical slug
			canonicalSlug := slug
			if parts := strings.SplitN(slug, "-", 2); len(parts) == 2 && len(parts[0]) <= 4 {
				isNum := true
				for _, r := range parts[0] {
					if r < '0' || r > '9' {
						isNum = false
						break
					}
				}
				if isNum {
					canonicalSlug = parts[1]
				}
			}

			filePath := filepath.Join(dir, fileName)
			title := workItemOf(filePath, canonicalSlug)
			seen[canonicalSlug] = true
			seen[slug] = true

			items = append(items, WorkItemRef{
				Slug:   slug,
				Title:  title,
				Stage:  stageName,
				Active: active,
			})
		}
		return nil
	}

	for _, column := range []struct {
		dir, stage string
		active     bool
	}{
		{PlanColDir, "plan", true}, {ProgressColDir, "progress", true},
		{ReviewColDir, "review", true}, {ArchiveColDir, "archived", false},
	} {
		if err := scanColumn(column.dir, column.stage, column.active); err != nil {
			return nil, err
		}
	}

	// 2. Scan legacy active/ and archive/ subdirectories
	scanLegacyDir := func(dir string, active bool) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("artifacts: read %s: %w", dir, err)
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			slug := e.Name()
			if seen[slug] {
				continue
			}
			subDir := filepath.Join(dir, slug)
			files, err := os.ReadDir(subDir)
			if err != nil {
				continue
			}
			stage := "plan"
			if !active {
				stage = "archived"
			}
			var title string
			for _, f := range files {
				if f.IsDir() {
					continue
				}
				if active {
					if f.Name() == "review.md" {
						stage = "review"
					} else if f.Name() == "apply.md" && stage != "review" {
						stage = "apply"
					}
				}
				if title == "" {
					title = workItemOf(filepath.Join(subDir, f.Name()), slug)
				}
			}
			items = append(items, WorkItemRef{
				Slug:   slug,
				Title:  title,
				Stage:  stage,
				Active: active,
			})
		}
		return nil
	}

	if err := scanLegacyDir(filepath.Join(s.root, ActiveDirName), true); err != nil {
		return nil, err
	}
	if err := scanLegacyDir(filepath.Join(s.root, ArchiveDirName), false); err != nil {
		return nil, err
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].Slug < items[j].Slug
	})
	return items, nil
}

// ReadWorkItem reads the plan, apply and review documents of a work item.
// It checks the Kanban column single-file artifacts first, then falls back to legacy subdirectories.
func (s *Store) ReadWorkItem(ctx context.Context, slug string) (*WorkItemContent, error) {
	if strings.TrimSpace(slug) == "" {
		return nil, fmt.Errorf("artifacts: slug is required")
	}

	if !filepath.IsLocal(slug) || filepath.Base(slug) != slug || slug == "." {
		return nil, fmt.Errorf("artifacts: invalid work item slug %q", slug)
	}

	// Helper to find a card matching slug in a directory (exact or prefix like 045-<slug>.md)
	findCardFile := func(dir string) string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return ""
		}
		target := slug + ".md"
		var alias string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if name == target {
				return filepath.Join(dir, name)
			}
			prefix, rest, ok := strings.Cut(name, "-")
			if ok && rest == target && len(prefix) > 0 && len(prefix) <= 4 && strings.Trim(prefix, "0123456789") == "" {
				alias = filepath.Join(dir, name)
			}
		}
		return alias
	}

	// 1. Search in Kanban columns
	cols := []string{PlanColDir, ProgressColDir, ReviewColDir, ArchiveColDir}
	for _, col := range cols {
		cardPath := findCardFile(filepath.Join(s.root, col))
		if cardPath != "" {
			data, err := os.ReadFile(cardPath)
			if err != nil {
				return nil, err
			}
			return parseConsolidatedCard(slug, string(data)), nil
		}
	}

	// 2. Legacy fallback
	activeDir := filepath.Join(s.root, ActiveDirName, slug)
	archiveDir := filepath.Join(s.root, ArchiveDirName, slug)

	var targetDir string
	if fi, err := os.Stat(activeDir); err == nil && fi.IsDir() {
		targetDir = activeDir
	} else if fi, err := os.Stat(archiveDir); err == nil && fi.IsDir() {
		targetDir = archiveDir
	} else {
		return nil, fmt.Errorf("artifacts: work item %q not found", slug)
	}

	readFile := func(filename string) string {
		p := filepath.Join(targetDir, filename)
		data, err := os.ReadFile(p)
		if err != nil {
			return ""
		}
		return string(data)
	}

	content := &WorkItemContent{
		Slug:   slug,
		Plan:   readFile("plan.md"),
		Apply:  readFile("apply.md"),
		Review: readFile("review.md"),
	}

	return content, nil
}

// parseConsolidatedCard splits a single consolidated card markdown into Plan, Apply and Review sections.
func parseConsolidatedCard(slug, text string) *WorkItemContent {
	content := &WorkItemContent{Slug: slug}

	lines := strings.Split(text, "\n")
	var currentSection string
	var planLines, applyLines, reviewLines []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "## 8. evidencia") || strings.HasPrefix(lower, "## apply") || strings.HasPrefix(lower, "## evidencia") {
			currentSection = "apply"
			continue
		} else if strings.HasPrefix(lower, "## 9. veredicto") || strings.HasPrefix(lower, "## review") || strings.HasPrefix(lower, "## revisión") || strings.HasPrefix(lower, "## dictamen") {
			currentSection = "review"
			continue
		} else if strings.HasPrefix(lower, "## plan") {
			currentSection = "plan"
			continue
		}

		switch currentSection {
		case "apply":
			applyLines = append(applyLines, line)
		case "review":
			reviewLines = append(reviewLines, line)
		default:
			// Defaults to plan (including title and preamble)
			planLines = append(planLines, line)
		}
	}

	fillContent(planLines, applyLines, reviewLines, content)
	return content
}

func fillContent(planLines, applyLines, reviewLines []string, content *WorkItemContent) {
	content.Plan = strings.TrimSpace(strings.Join(planLines, "\n"))
	content.Apply = strings.TrimSpace(strings.Join(applyLines, "\n"))
	content.Review = strings.TrimSpace(strings.Join(reviewLines, "\n"))
}

// MoveKanbanCard moves a card file from one Kanban column to another (e.g. plan -> progress -> review -> archive),
// optionally appending new content to the destination file.
func (s *Store) MoveKanbanCard(ctx context.Context, slug, fromCol, toCol, appendSectionTitle, appendSectionBody string) (string, error) {
	if strings.TrimSpace(slug) == "" {
		return "", fmt.Errorf("artifacts: slug is required")
	}

	fromDir := filepath.Join(s.root, fromCol)
	toDir := filepath.Join(s.root, toCol)

	if err := os.MkdirAll(toDir, dirMode); err != nil {
		return "", fmt.Errorf("artifacts: create dir %s: %w", toDir, err)
	}

	// Find the source file in fromDir
	entries, err := os.ReadDir(fromDir)
	if err != nil {
		return "", fmt.Errorf("artifacts: read %s: %w", fromDir, err)
	}

	var srcFileName string
	target := slug + ".md"
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if e.Name() == target || strings.HasSuffix(e.Name(), "-"+target) {
			srcFileName = e.Name()
			break
		}
	}

	if srcFileName == "" {
		return "", fmt.Errorf("artifacts: card %q not found in %s", slug, fromCol)
	}

	srcPath := filepath.Join(fromDir, srcFileName)
	dstPath := filepath.Join(toDir, srcFileName)

	data, err := os.ReadFile(srcPath)
	if err != nil {
		return "", fmt.Errorf("artifacts: read %s: %w", srcPath, err)
	}

	newContent := string(data)
	if strings.TrimSpace(appendSectionBody) != "" {
		newContent = strings.TrimRight(newContent, "\n") + "\n\n## " + appendSectionTitle + "\n\n" + appendSectionBody + "\n"
	}

	if err := os.WriteFile(dstPath, []byte(newContent), fileMode); err != nil {
		return "", fmt.Errorf("artifacts: write %s: %w", dstPath, err)
	}

	_ = os.Remove(srcPath)
	return dstPath, nil
}

// SaveKanbanCard writes a new card into a specified Kanban column.
func (s *Store) SaveKanbanCard(ctx context.Context, col, slug, content string) (string, error) {
	if strings.TrimSpace(slug) == "" {
		return "", fmt.Errorf("artifacts: slug is required")
	}
	dir := filepath.Join(s.root, col)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return "", fmt.Errorf("artifacts: create dir %s: %w", dir, err)
	}
	fileName := slug
	if !strings.HasSuffix(fileName, ".md") {
		fileName += ".md"
	}
	path := filepath.Join(dir, fileName)
	if err := os.WriteFile(path, []byte(content), fileMode); err != nil {
		return "", fmt.Errorf("artifacts: write %s: %w", path, err)
	}
	return path, nil
}

// AddArchiveWorkItem moves the active work item <slug> from
// pdd/active/<slug> to pdd/archive/<slug>. It returns an error if the
// source does not exist or the destination already exists.
func (s *Store) AddArchiveWorkItem(ctx context.Context, slug string) error {
	srcDir := filepath.Join(s.root, ActiveDirName, slug)
	src, err := os.ReadDir(srcDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("artifacts: active work item %q does not exist", slug)
		}
		return fmt.Errorf("artifacts: read active dir %s: %w", srcDir, err)
	}
	if len(src) == 0 {
		return fmt.Errorf("artifacts: active work item %q is empty", slug)
	}

	dstDir := filepath.Join(s.root, ArchiveDirName, slug)
	if _, err := os.Stat(dstDir); err == nil {
		return fmt.Errorf("artifacts: archive work item %q already exists", slug)
	}
	if err := os.MkdirAll(dstDir, dirMode); err != nil {
		return fmt.Errorf("artifacts: create archive dir %s: %w", dstDir, err)
	}

	// Move every file from source to destination.
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return fmt.Errorf("artifacts: read source dir %s: %w", srcDir, err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		srcPath := filepath.Join(srcDir, e.Name())
		dstPath := filepath.Join(dstDir, e.Name())
		if err := os.Rename(srcPath, dstPath); err != nil {
			return fmt.Errorf("artifacts: move %s to %s: %w", srcPath, dstPath, err)
		}
	}

	// Remove the now-empty source directory.
	return os.RemoveAll(srcDir)
}

// cell escapes the value of a cell of the table of the board.
func cell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
