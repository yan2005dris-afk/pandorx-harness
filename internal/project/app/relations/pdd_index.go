package relations

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// RecordSummary is metadata extracted from an authoritative PDD Markdown file.
// The document body is deliberately not retained in the index record.
type RecordSummary struct {
	Reference Reference `json:"reference"`
	Title     string    `json:"title"`
	Path      string    `json:"path"`
	Status    string    `json:"status,omitempty"`
}

var (
	pddTaskLine = regexp.MustCompile(`^-\s*\[([ xX])\]\s*([A-Za-z0-9_-]+):\s*(.*)$`)
	pddSpecLine = regexp.MustCompile(`^(S[0-9]+)\.\s*(.*)$`)
)

// ScanPDD reads task and work-item Markdown under workspaceRoot/pdd and
// returns stable typed references with lightweight metadata. The generated
// board is intentionally excluded because it is a derived view.
func ScanPDD(workspaceRoot string) ([]RecordSummary, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return nil, fmt.Errorf("pdd index: workspace root is required")
	}
	pddRoot := filepath.Join(workspaceRoot, "pdd")
	if _, err := os.Stat(pddRoot); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("pdd index: stat %s: %w", pddRoot, err)
	}

	var records []RecordSummary
	if err := scanFeatureTasks(workspaceRoot, pddRoot, &records); err != nil {
		return nil, err
	}
	// The consolidated card is authoritative when an old directory survives
	// the migration. Match the lookup order used by pdd read.
	cards := map[string]bool{}
	for _, column := range []string{"plan", "progress", "review", "archive"} {
		dir := filepath.Join(pddRoot, column)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			slug := strings.TrimSuffix(e.Name(), ".md")
			if cards[slug] {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				return nil, err
			}
			status := column
			if status == "archive" {
				status = "done"
			}
			records = append(records, RecordSummary{Reference: Reference{Scope: ScopeProject, Kind: KindPDDWorkItem, ID: slug}, Title: firstHeading(strings.Split(string(data), "\n"), slug), Path: filepath.ToSlash(filepath.Join("pdd", column, e.Name())), Status: status})
			cards[slug] = true
		}
	}
	for _, column := range []string{"active", "archive"} {
		if err := scanWorkItems(workspaceRoot, pddRoot, column, cards, &records); err != nil {
			return nil, err
		}
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].Reference.Key() < records[j].Reference.Key()
	})
	return records, nil
}

func scanFeatureTasks(workspaceRoot, pddRoot string, records *[]RecordSummary) error {
	paths, err := filepath.Glob(filepath.Join(pddRoot, "tasks", "*.md"))
	if err != nil {
		return fmt.Errorf("pdd index: list feature tasks: %w", err)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("pdd index: read %s: %w", path, err)
		}
		feature := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		relPath, err := filepath.Rel(workspaceRoot, path)
		if err != nil {
			return fmt.Errorf("pdd index: make path relative: %w", err)
		}
		content := string(data)
		lines := strings.Split(content, "\n")
		status := fieldValue(lines, "Status:")
		*records = append(*records, RecordSummary{
			Reference: Reference{Scope: ScopeProject, Kind: KindPDDFeature, ID: feature},
			Title:     firstHeading(lines, feature),
			Path:      filepath.ToSlash(relPath),
			Status:    status,
		})
		*records = append(*records, parsePDDItems(feature, relPath, lines)...)
	}
	return nil
}

func parsePDDItems(feature, path string, lines []string) []RecordSummary {
	var records []RecordSummary
	inTasks, inSpecs := false, false
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "## ") {
			inTasks = line == "## Tasks"
			inSpecs = line == "## Specs"
			continue
		}
		if inTasks {
			matches := pddTaskLine.FindStringSubmatch(line)
			if len(matches) == 4 {
				status := "pending"
				if strings.EqualFold(matches[1], "x") {
					status = "completed"
				}
				records = append(records, RecordSummary{
					Reference: Reference{Scope: ScopeProject, Kind: KindPDDTask, ID: feature + "#" + matches[2]},
					Title:     strings.TrimSpace(matches[3]),
					Path:      filepath.ToSlash(path),
					Status:    status,
				})
			}
		}
		if inSpecs {
			matches := pddSpecLine.FindStringSubmatch(line)
			if len(matches) == 3 {
				records = append(records, RecordSummary{
					Reference: Reference{Scope: ScopeProject, Kind: KindPDDSpec, ID: feature + "#" + matches[1]},
					Title:     strings.TrimSpace(matches[2]),
					Path:      filepath.ToSlash(path),
				})
			}
		}
	}
	return records
}

func scanWorkItems(workspaceRoot, pddRoot, state string, cards map[string]bool, records *[]RecordSummary) error {
	dir := filepath.Join(pddRoot, state)
	status := "active"
	if state == "archive" {
		status = "archived"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("pdd index: read %s: %w", dir, err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		slug := entry.Name()
		itemDir := filepath.Join(dir, slug)
		files := []struct {
			name string
			kind Kind
		}{
			{name: "plan.md", kind: KindPDDPlan},
			{name: "apply.md", kind: KindPDDApply},
			{name: "review.md", kind: KindPDDReview},
		}
		var itemTitle, itemPath string
		var found []RecordSummary
		for _, file := range files {
			path := filepath.Join(itemDir, file.name)
			data, err := os.ReadFile(path)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return fmt.Errorf("pdd index: read %s: %w", path, err)
			}
			relPath, err := filepath.Rel(workspaceRoot, path)
			if err != nil {
				return fmt.Errorf("pdd index: make path relative: %w", err)
			}
			lines := strings.Split(string(data), "\n")
			title := firstHeading(lines, slug)
			rel := filepath.ToSlash(relPath)
			found = append(found, RecordSummary{
				Reference: Reference{Scope: ScopeProject, Kind: file.kind, ID: slug},
				Title:     title,
				Path:      rel,
				Status:    status,
			})
			if itemTitle == "" {
				itemTitle, itemPath = title, filepath.ToSlash(filepath.Dir(rel))
			}
		}
		if len(found) == 0 {
			continue
		}
		if !cards[slug] {
			*records = append(*records, RecordSummary{
				Reference: Reference{Scope: ScopeProject, Kind: KindPDDWorkItem, ID: slug},
				Title:     itemTitle,
				Path:      itemPath,
				Status:    status,
			})
		}
		*records = append(*records, found...)
	}
	return nil
}

func firstHeading(lines []string, fallback string) string {
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimLeft(line, "# "))
		}
	}
	return fallback
}

func fieldValue(lines []string, prefix string) string {
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
		}
	}
	return ""
}

// ValidatePDDIndex checks that every scanned record has a valid reference and
// a repository-relative locator before it is persisted.
func ValidatePDDIndex(records []RecordSummary) error {
	seen := make(map[string]bool, len(records))
	for _, record := range records {
		if err := record.Reference.Validate(); err != nil {
			return fmt.Errorf("pdd index record: %w", err)
		}
		cleanPath := filepath.Clean(filepath.FromSlash(record.Path))
		slashPath := filepath.ToSlash(cleanPath)
		if record.Path == "" || cleanPath == "." || filepath.IsAbs(cleanPath) || slashPath == ".." || strings.HasPrefix(slashPath, "../") {
			return fmt.Errorf("pdd index path %q must be workspace-relative", record.Path)
		}
		key := record.Reference.Key()
		if seen[key] {
			return fmt.Errorf("pdd index contains duplicate reference %q", key)
		}
		seen[key] = true
	}
	return nil
}
