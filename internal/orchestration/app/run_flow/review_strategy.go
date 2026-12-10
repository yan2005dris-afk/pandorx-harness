package run_flow

import (
	"fmt"
	"path"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// ReviewStrategy is how a review pass executes: one consolidated call that
// covers every lens, or one call per lens run concurrently.
type ReviewStrategy string

const (
	// ReviewStrategyConsolidated evaluates every lens of the step in a
	// single provider call that shares one context.
	ReviewStrategyConsolidated ReviewStrategy = "consolidated"

	// ReviewStrategyParallel evaluates every lens of the step in its own
	// provider call, run concurrently.
	ReviewStrategyParallel ReviewStrategy = "parallel"
)

// ParseReviewStrategy parses a strategy name case-insensitively. An empty
// string is an error: the caller that wants the automatic decision leaves
// the field empty rather than naming a strategy.
func ParseReviewStrategy(s string) (ReviewStrategy, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case string(ReviewStrategyConsolidated):
		return ReviewStrategyConsolidated, nil
	case string(ReviewStrategyParallel):
		return ReviewStrategyParallel, nil
	case "":
		return "", fmt.Errorf("review_strategy: empty strategy name")
	default:
		return "", fmt.Errorf("review_strategy: unknown strategy %q", s)
	}
}

// ReviewProfile is the shape of the change under review. It is the input
// the tier decision reads.
type ReviewProfile struct {
	// ChangedLines is the size of the change, in lines.
	ChangedLines int

	// FilesTouched is how many files the change touched.
	FilesTouched int

	// ArchitectureSensitive reports that the change touches the parts of
	// the tree where a mistake breaks the product: the pure types of a
	// bounded context, the state machine, the dependency surface or the
	// storage schema.
	ArchitectureSensitive bool

	// Risk is the risk the caller declared for the change. Empty means the
	// caller declared none.
	Risk orchestration.RiskLevel
}

// ConsolidatedMaxChangedLines is the size under which a change is reviewed
// in a single consolidated pass.
const ConsolidatedMaxChangedLines = 100

// ConsolidatedMaxFiles is the number of files a change may touch and still
// be reviewed in a single consolidated pass.
const ConsolidatedMaxFiles = 2

// SelectReviewStrategy decides how a review pass executes.
//
// A change is reviewed in one consolidated pass when it is small, narrow,
// not architecture-sensitive and not risky. Everything else — a big change,
// a wide change, an architectural change or a risky one — is reviewed with
// the lenses running in parallel.
func SelectReviewStrategy(p ReviewProfile) ReviewStrategy {
	if p.ChangedLines > ConsolidatedMaxChangedLines {
		return ReviewStrategyParallel
	}
	if p.FilesTouched > ConsolidatedMaxFiles {
		return ReviewStrategyParallel
	}
	if p.ArchitectureSensitive {
		return ReviewStrategyParallel
	}
	if p.Risk != "" && p.Risk != orchestration.RiskLevelLow {
		return ReviewStrategyParallel
	}
	return ReviewStrategyConsolidated
}

// IsArchitectureSensitivePath reports whether a path belongs to the parts
// of the tree where a mistake breaks the product.
//
// The rules are, in order:
//   - the pure types of a bounded context: a path segment named "domain"
//     (e.g. "internal/orchestration/domain/lineage.go");
//   - the state machine of the shared context: "internal/shared/domain/";
//   - the dependency surface: "go.mod" or "go.sum" at the root;
//   - the storage schema: a path ending in ".sql";
//   - the architectural decisions: a path under "docs/decisions/".
//
// A path that matches none of them is not architecture-sensitive.
func IsArchitectureSensitivePath(p string) bool {
	norm := normalizePath(p)
	if norm == "" {
		return false
	}

	segments := strings.Split(norm, "/")
	for _, seg := range segments {
		if seg == "domain" {
			return true
		}
	}

	if strings.HasPrefix(norm, "internal/shared/domain/") {
		return true
	}
	if norm == "go.mod" || norm == "go.sum" {
		return true
	}
	if strings.HasSuffix(norm, ".sql") {
		return true
	}
	if strings.HasPrefix(norm, "docs/decisions/") {
		return true
	}
	return false
}

// normalizePath converts backslashes to forward slashes, strips a leading
// "./" and cleans the result.
func normalizePath(p string) string {
	norm := strings.ReplaceAll(p, "\\", "/")
	norm = strings.TrimPrefix(norm, "./")
	return path.Clean(norm)
}

// ExtractChangedFiles lists the files the work touched, as the apply report
// of the implementer declares them.
//
// The report has a "## Archivos" section with one relative path per line.
// The section ends at the next "## " heading. Lines that are not paths (a
// heading inside the section, an empty line, a bullet with no path) are
// ignored. The result preserves the order of the report and drops
// duplicates.
func ExtractChangedFiles(report string) []string {
	files := make([]string, 0)
	seen := make(map[string]bool)
	inSection := false

	for _, raw := range strings.Split(report, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}

		if strings.HasPrefix(line, "#") {
			if inSection {
				// The section ends at the next heading.
				break
			}
			if isArchivosHeading(line) {
				inSection = true
			}
			continue
		}

		if !inSection {
			continue
		}

		path := cleanListEntry(line)
		if path == "" {
			continue
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		files = append(files, path)
	}
	return files
}

// isArchivosHeading reports whether a markdown heading names the "Archivos"
// section. The match is case-insensitive and tolerates a trailing colon.
func isArchivosHeading(line string) bool {
	heading := strings.TrimSpace(strings.TrimLeft(line, "#"))
	heading = strings.TrimSpace(strings.TrimSuffix(heading, ":"))
	return strings.EqualFold(heading, "Archivos")
}

// cleanListEntry strips the bullet marker and surrounding whitespace of a
// list entry and unwraps backticks. It returns "" when nothing remains.
func cleanListEntry(line string) string {
	entry := strings.TrimSpace(line)
	if len(entry) > 0 && (entry[0] == '-' || entry[0] == '*' || entry[0] == '+') {
		entry = strings.TrimSpace(entry[1:])
	}
	entry = strings.TrimSpace(entry)
	if len(entry) >= 2 && strings.HasPrefix(entry, "`") && strings.HasSuffix(entry, "`") {
		entry = strings.TrimSpace(entry[1 : len(entry)-1])
	}
	return entry
}

// CountReportLines counts the lines of a work report that carry content:
// every line that is not empty once trimmed. It is the size signal of the
// tier decision.
func CountReportLines(report string) int {
	count := 0
	for _, line := range strings.Split(report, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		count++
	}
	return count
}
