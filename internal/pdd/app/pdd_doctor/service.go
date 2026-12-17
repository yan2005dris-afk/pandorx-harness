package pdd_doctor

import (
	"bufio"
	"fmt"
	"strings"

	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

// MaxItemsPerDir bounds how many items of each PDD column one run inspects.
// Items beyond the limit are reported through Skipped, never dropped silently.
const MaxItemsPerDir = 500

// DoctorService runs the deterministic rules (R1..R5) against a workspace
// and returns findings. It also supports fixing auto-fixable findings.
//
// R1..R3 and R5 continue to inspect legacy pdd/active/ items for compatibility.
type DoctorService struct {
	reader  Reader
	skipped []string
}

// NewDoctorService creates a DoctorService backed by the given Reader.
func NewDoctorService(r Reader) *DoctorService {
	return &DoctorService{reader: r}
}

// Skipped lists the items the last Run did not inspect: files that could not
// be read (for example too large) and items beyond MaxItemsPerDir.
func (s *DoctorService) Skipped() []string {
	return append([]string(nil), s.skipped...)
}

// skip records a path once, even when several rules fail to read it.
func (s *DoctorService) skip(path string) {
	for _, p := range s.skipped {
		if p == path {
			return
		}
	}
	s.skipped = append(s.skipped, path)
}

// bound caps items at MaxItemsPerDir and records the overflow as skipped.
func (s *DoctorService) bound(items []string) []string {
	if len(items) <= MaxItemsPerDir {
		return items
	}
	for _, p := range items[MaxItemsPerDir:] {
		s.skip(p)
	}
	return items[:MaxItemsPerDir]
}

// Run executes the rules and returns the collected findings.
func (s *DoctorService) Run() ([]Finding, error) {
	s.skipped = nil
	var findings []Finding

	activeItems, err := s.reader.ListActiveItems()
	if err != nil {
		return nil, fmt.Errorf("list active items: %w", err)
	}

	planItems, err := s.reader.ListPlanItems()
	if err != nil {
		return nil, fmt.Errorf("list plan items: %w", err)
	}
	progressItems, err := s.reader.ListProgressItems()
	if err != nil {
		return nil, fmt.Errorf("list progress items: %w", err)
	}
	reviewItems, err := s.reader.ListReviewItems()
	if err != nil {
		return nil, fmt.Errorf("list review items: %w", err)
	}
	archiveItems, err := s.reader.ListArchiveItems()
	if err != nil {
		return nil, fmt.Errorf("list archive items: %w", err)
	}

	activeItems = s.bound(activeItems)
	planItems = s.bound(planItems)
	progressItems = s.bound(progressItems)
	reviewItems = s.bound(reviewItems)
	archiveItems = s.bound(archiveItems)

	// Build slug sets for R2
	activeSlugs := slugSet(activeItems)
	archiveSlugs := slugSet(archiveItems)

	// R1: branch merged or slug in commits on develop
	r1Findings, err := s.checkR1(activeItems)
	if err != nil {
		return nil, fmt.Errorf("check R1: %w", err)
	}
	findings = append(findings, r1Findings...)

	// R2: same slug in both active and archive
	r2Findings := s.checkR2(activeItems, archiveItems, activeSlugs, archiveSlugs)
	findings = append(findings, r2Findings...)

	// R3: item in active with status: done or section 9 filled
	r3Findings, err := s.checkR3(activeItems)
	if err != nil {
		return nil, fmt.Errorf("check R3: %w", err)
	}
	findings = append(findings, r3Findings...)

	for _, columnItems := range []struct {
		column string
		items  []string
	}{
		{column: pdddomain.ColumnPlan, items: planItems},
		{column: pdddomain.ColumnProgress, items: progressItems},
		{column: pdddomain.ColumnReview, items: reviewItems},
		{column: pdddomain.ColumnArchive, items: archiveItems},
	} {
		findings = append(findings, s.checkColumnStatuses(columnItems.column, columnItems.items)...)
	}

	allItems := append([]string{}, activeItems...)
	allItems = append(allItems, planItems...)
	allItems = append(allItems, progressItems...)
	allItems = append(allItems, reviewItems...)
	allItems = append(allItems, archiveItems...)
	findings = append(findings, s.checkRevisions(allItems)...)

	return findings, nil
}

// Fix applies auto-fixable findings (R2, R3 and R4). R1 is never fixed
// automatically because it needs human judgment.
func (s *DoctorService) Fix(findings []Finding) ([]string, error) {
	var actions []string
	for _, f := range findings {
		if !f.AutoFixable() {
			continue
		}
		switch f.Rule {
		case R2:
			// Remove the active copy; archive copy is the source of truth.
			if err := s.reader.Remove(f.Path); err != nil {
				return actions, fmt.Errorf("remove %s: %w", f.Path, err)
			}
			actions = append(actions, fmt.Sprintf("removed %s (duplicate, archive copy kept)", f.Path))
		case R3:
			// Move from active to archive.
			slug := pathToSlug(f.Path)
			dst := "pdd/archive/" + slug + ".md"
			if err := s.reader.Rename(f.Path, dst); err != nil {
				return actions, fmt.Errorf("move %s to %s: %w", f.Path, dst, err)
			}
			actions = append(actions, fmt.Sprintf("moved %s to %s", f.Path, dst))
		case R4:
			column, ok := pdddomain.ColumnFromPath(f.Path)
			if !ok {
				return actions, fmt.Errorf("cannot determine PDD column for %s", f.Path)
			}
			status, ok := pdddomain.StatusFor(column)
			if !ok {
				return actions, fmt.Errorf("cannot determine canonical Status for %s", f.Path)
			}
			if err := s.reader.UpdateStatus(f.Path, status); err != nil {
				return actions, fmt.Errorf("update Status in %s: %w", f.Path, err)
			}
			actions = append(actions, fmt.Sprintf("updated Status to %s in %s", status, f.Path))
		}
	}
	return actions, nil
}

func (s *DoctorService) checkColumnStatuses(column string, items []string) []Finding {
	expected, ok := pdddomain.StatusFor(column)
	if !ok {
		return nil
	}
	var findings []Finding
	for _, path := range items {
		content, err := s.reader.ReadFile(path)
		if err != nil {
			s.skip(path)
			continue
		}
		statuses := pdddomain.StatusValues(content)
		if len(statuses) == 0 {
			// Status was introduced with the canonical column workflow. Older
			// documents without a Status field remain readable unchanged.
			continue
		}
		matches := len(statuses) == 1 && statuses[0] == expected
		if matches {
			continue
		}
		detail := fmt.Sprintf("Status is %q; pdd/%s/ requires the canonical value %q", strings.Join(statuses, ", "), column, expected)
		if len(statuses) > 1 {
			detail = fmt.Sprintf("document has %d Status fields; pdd/%s/ requires one value %q", len(statuses), column, expected)
		}
		findings = append(findings, Finding{
			Rule:       R4,
			Path:       path,
			Suggestion: SuggestionUpdateStatus,
			Detail:     detail,
		})
	}
	return findings
}

// checkRevisions reports R5 for documents whose metadata region has more than
// one Revision field or a value that is not a non-negative int64.
func (s *DoctorService) checkRevisions(items []string) []Finding {
	seen := make(map[string]bool, len(items))
	var findings []Finding
	for _, path := range items {
		if seen[path] {
			continue
		}
		seen[path] = true
		content, err := s.reader.ReadFile(path)
		if err != nil {
			s.skip(path)
			continue
		}
		values := pdddomain.RevisionValues(content)
		switch {
		case len(values) == 0:
			continue
		case len(values) > 1:
			findings = append(findings, Finding{
				Rule:       R5,
				Path:       path,
				Suggestion: SuggestionReviewManually,
				Detail:     fmt.Sprintf("document has %d Revision fields (%s); exactly one is allowed", len(values), strings.Join(values, ", ")),
			})
		default:
			if _, err := pdddomain.ParseRevision(values[0]); err != nil {
				findings = append(findings, Finding{
					Rule:       R5,
					Path:       path,
					Suggestion: SuggestionReviewManually,
					Detail:     err.Error(),
				})
			}
		}
	}
	return findings
}

// checkR1 finds items whose branch is merged into develop or whose slug
// appears in develop commit messages.
func (s *DoctorService) checkR1(activeItems []string) ([]Finding, error) {
	mergedBranches, err := s.reader.MergedBranches()
	if err != nil {
		return nil, err
	}
	mergedSet := make(map[string]bool, len(mergedBranches))
	for _, b := range mergedBranches {
		mergedSet[strings.TrimSpace(b)] = true
	}

	var findings []Finding
	for _, path := range activeItems {
		content, err := s.reader.ReadFile(path)
		if err != nil {
			s.skip(path)
			continue
		}
		slug := pathToSlug(path)
		branch := extractBranch(content)

		reasons := []string{}
		if branch != "" && mergedSet[branch] {
			reasons = append(reasons, fmt.Sprintf("branch %q is merged into develop", branch))
		}

		inCommits, err := s.reader.SlugInDevelopCommits(slug)
		if err != nil {
			// Non-fatal: skip commit check, still report branch findings.
		} else if inCommits {
			reasons = append(reasons, fmt.Sprintf("slug %q appears in develop commit messages", slug))
		}

		if len(reasons) > 0 {
			findings = append(findings, Finding{
				Rule:       R1,
				Path:       path,
				Suggestion: SuggestionReviewManually,
				Detail:     strings.Join(reasons, "; "),
			})
		}
	}
	return findings, nil
}

// checkR2 finds items present in both active and archive.
func (s *DoctorService) checkR2(activeItems []string, archiveItems []string, activeSlugs, archiveSlugs map[string]bool) []Finding {
	var findings []Finding
	for _, path := range activeItems {
		slug := pathToSlug(path)
		if archiveSlugs[slug] {
			findings = append(findings, Finding{
				Rule:       R2,
				Path:       path,
				Suggestion: SuggestionRemoveFromActive,
				Detail:     fmt.Sprintf("slug %q also exists in pdd/archive/", slug),
			})
		}
	}
	// archiveItems parameter is kept for symmetry but R2 only flags the active copy.
	_ = archiveItems
	_ = activeSlugs
	return findings
}

// checkR3 finds items in active with status: done or section 9 filled.
func (s *DoctorService) checkR3(activeItems []string) ([]Finding, error) {
	var findings []Finding
	for _, path := range activeItems {
		content, err := s.reader.ReadFile(path)
		if err != nil {
			s.skip(path)
			continue
		}
		reasons := []string{}
		if hasStatusDone(content) {
			reasons = append(reasons, "status is set to done")
		}
		if hasSection9Filled(content) {
			reasons = append(reasons, "section 9 (Veredicto y Cierre) is filled")
		}
		if len(reasons) > 0 {
			findings = append(findings, Finding{
				Rule:       R3,
				Path:       path,
				Suggestion: SuggestionMoveToArchive,
				Detail:     strings.Join(reasons, "; "),
			})
		}
	}
	return findings, nil
}

// --- helpers ---

func slugSet(paths []string) map[string]bool {
	set := make(map[string]bool)
	for _, p := range paths {
		set[pathToSlug(p)] = true
	}
	return set
}

func pathToSlug(path string) string {
	// Strip directory prefix and .md suffix.
	base := path
	if idx := strings.LastIndex(base, "/"); idx >= 0 {
		base = base[idx+1:]
	}
	if strings.HasSuffix(base, ".md") {
		base = base[:len(base)-3]
	}
	return base
}

func extractBranch(content []byte) string {
	scanner := bufio.NewScanner(strings.NewReader(string(content)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		lower := strings.ToLower(line)
		// Check YAML frontmatter: branch: or Branch:
		if strings.HasPrefix(lower, "branch:") {
			return strings.TrimSpace(line[len("branch:"):])
		}
		// Check header-style: Rama: or Feature Branch:
		if strings.HasPrefix(lower, "rama:") {
			return strings.TrimSpace(line[len("Rama:"):])
		}
		if strings.HasPrefix(lower, "feature branch:") {
			return strings.TrimSpace(line[len("Feature Branch:"):])
		}
	}
	return ""
}

func hasStatusDone(content []byte) bool {
	scanner := bufio.NewScanner(strings.NewReader(string(content)))
	for scanner.Scan() {
		line := strings.ToLower(strings.TrimSpace(scanner.Text()))
		if line == "status: done" {
			return true
		}
	}
	return false
}

func hasSection9Filled(content []byte) bool {
	foundHeading := false
	scanner := bufio.NewScanner(strings.NewReader(string(content)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "## 9. Veredicto y Cierre") || strings.HasPrefix(line, "## 9. Veredicto") {
			foundHeading = true
			continue
		}
		if foundHeading {
			// Check if there's content after the heading (not just blank lines or another heading)
			if line != "" && !strings.HasPrefix(line, "##") && !isPlaceholder(line) {
				return true
			}
		}
	}
	return false
}

// isPlaceholder reports whether a line is the template's "*(...)*" stub, which
// means the section has not been written yet.
func isPlaceholder(line string) bool {
	return strings.HasPrefix(line, "*(") && strings.HasSuffix(line, ")*")
}
