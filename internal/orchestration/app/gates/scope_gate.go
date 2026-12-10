package gates

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

var (
	backtickPathRe = regexp.MustCompile("`([^`\\s]+)`")
	listPathRe     = regexp.MustCompile(`(?m)^\s*[-*]\s+([^\s:` + "`" + `]+)`)
)

// PDDGatePolicyFromPlan builds the gate policy declared in a PDD plan.
func PDDGatePolicyFromPlan(planContent string) *orchestration.PDDGatePolicy {
	return &orchestration.PDDGatePolicy{
		DeclaredFiles:   ExtractDeclaredFiles(planContent),
		StackedStrategy: StackedStrategyFromPlan(planContent),
	}
}

// ExtractDeclaredFiles parses the body of Section 7 ("Archivos afectados") from
// a PDD plan and returns the list of unique file paths declared in it.
func ExtractDeclaredFiles(planContent string) []string {
	body := orchestration.SectionBodyByNumber(planContent, 7)
	if strings.TrimSpace(body) == "" {
		return nil
	}

	seen := make(map[string]bool)
	var files []string

	addFile := func(p string) {
		p = strings.TrimSpace(p)
		p = strings.Trim(p, "`\"'*,:()")
		p = filepath.ToSlash(filepath.Clean(p))
		if p == "" || p == "." || p == "/" || strings.EqualFold(p, "ninguno") || strings.EqualFold(p, "none") {
			return
		}
		if strings.HasPrefix(p, "#") || strings.Contains(p, "...") {
			return
		}
		if !seen[p] {
			seen[p] = true
			files = append(files, p)
		}
	}

	for _, m := range backtickPathRe.FindAllStringSubmatch(body, -1) {
		if len(m) >= 2 {
			cand := strings.TrimSpace(m[1])
			if strings.Contains(cand, "/") || strings.Contains(cand, ".") || cand == "Makefile" || cand == "Dockerfile" {
				addFile(cand)
			}
		}
	}

	for _, m := range listPathRe.FindAllStringSubmatch(body, -1) {
		if len(m) >= 2 {
			cand := strings.TrimSpace(m[1])
			if strings.Contains(cand, "/") || strings.Contains(cand, ".") {
				addFile(cand)
			}
		}
	}

	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "|") {
			cols := strings.Split(trimmed, "|")
			for _, col := range cols {
				cand := strings.TrimSpace(col)
				cand = strings.Trim(cand, "`")
				if (strings.Contains(cand, "/") || strings.Contains(cand, ".")) && !strings.Contains(cand, " ") {
					addFile(cand)
				}
			}
		}
	}

	sort.Strings(files)
	return files
}

// ScopeViolationError is returned when a run touches files not authorized in Section 7 of the plan.
type ScopeViolationError struct {
	UnauthorizedFiles []string
	DeclaredFiles     []string
}

func (e *ScopeViolationError) Error() string {
	return fmt.Sprintf("scope gate: unauthorized files modified outside Section 7 declaration: %s (declared: %s)",
		strings.Join(e.UnauthorizedFiles, ", "),
		strings.Join(e.DeclaredFiles, ", "))
}

func isIgnoredScopeFile(path string) bool {
	norm := filepath.ToSlash(filepath.Clean(path))
	if strings.HasPrefix(norm, ".pandorx/") || norm == ".pandorx" {
		return true
	}
	if strings.HasPrefix(norm, "pdd/active/") || strings.HasPrefix(norm, "pdd/archive/") || strings.HasPrefix(norm, "pdd/tasks/") {
		return true
	}
	return false
}

// VerifyFileBoundaries enforces binary file-boundary discipline.
//
// A declared entry authorizes a modified file when:
//   - it is an exact match, or
//   - it is a directory (no file extension, or a trailing slash) and the
//     modified file lives under it (`declared/` prefix), or
//   - it is a glob (contains '*') matched by a small prefix/suffix matcher.
//
// `internal/foo` and `internal/foo/` both authorize `internal/foo/bar.go` but
// not `internal/foobar.go`. Exact entries still authorize only themselves.
func VerifyFileBoundaries(declaredFiles []string, modifiedFiles []string) error {
	var declared []string
	for _, d := range declaredFiles {
		norm := filepath.ToSlash(filepath.Clean(strings.TrimSpace(d)))
		if norm != "" {
			declared = append(declared, norm)
		}
	}

	var unauthorized []string
	for _, m := range modifiedFiles {
		norm := filepath.ToSlash(filepath.Clean(strings.TrimSpace(m)))
		if norm == "" || isIgnoredScopeFile(norm) {
			continue
		}
		if !isAuthorized(norm, declared) {
			unauthorized = append(unauthorized, norm)
		}
	}

	if len(unauthorized) > 0 {
		sort.Strings(unauthorized)
		return &ScopeViolationError{
			UnauthorizedFiles: unauthorized,
			DeclaredFiles:     declaredFiles,
		}
	}

	return nil
}

// isAuthorized reports whether `modified` is covered by one of the declared
// entries (exact, directory, or glob).
func isAuthorized(modified string, declared []string) bool {
	for _, d := range declared {
		if d == modified {
			return true
		}
		if isDeclaredDirectory(d) && strings.HasPrefix(modified, d+"/") {
			return true
		}
		if strings.Contains(d, "*") && globMatches(d, modified) {
			return true
		}
	}
	return false
}

// isDeclaredDirectory treats an entry as a directory when it has no file
// extension in its last element (e.g. `internal/foo`, `internal/foo/`). Such
// entries authorize every file underneath them.
func isDeclaredDirectory(d string) bool {
	d = strings.TrimSuffix(d, "/")
	if d == "" {
		return false
	}
	return filepath.Ext(d) == ""
}

// globMatches implements a small prefix/suffix matcher for declared globs.
// A single '*' matches any run of characters that does not cross a directory
// boundary; '**' matches any run including directory separators.
func globMatches(glob, modified string) bool {
	if strings.Contains(glob, "**") {
		parts := strings.SplitN(glob, "**", 2)
		prefix := parts[0]
		suffix := ""
		if len(parts) == 2 {
			suffix = parts[1]
		}
		return strings.HasPrefix(modified, prefix) && strings.HasSuffix(modified, suffix)
	}
	star := strings.Index(glob, "*")
	if star == -1 {
		return glob == modified
	}
	prefix := glob[:star]
	suffix := glob[star+1:]
	if !strings.HasPrefix(modified, prefix) || !strings.HasSuffix(modified, suffix) {
		return false
	}
	middle := modified[len(prefix) : len(modified)-len(suffix)]
	return !strings.Contains(middle, "/")
}
