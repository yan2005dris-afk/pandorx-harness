package gates

import (
	"bufio"
	"context"
	"fmt"
	"strings"
	"time"
)

// DiffGateConfig holds the configuration for the diff verification gate.
type DiffGateConfig struct {
	// ProtectedPaths is a list of path prefixes that must not be modified.
	// Examples: "docs/tesis/", ".git/", ".github/".
	ProtectedPaths []string
	// MaxAddedLines is the maximum number of added lines allowed in a diff.
	// Zero means no limit.
	MaxAddedLines int
	// MaxDeletedLines is the maximum number of deleted lines allowed in a diff.
	// Zero means no limit.
	MaxDeletedLines int
	// MaxTotalChanges is the maximum total lines changed (added + deleted).
	// Zero means no limit.
	MaxTotalChanges int
}

// DiffGate verifies unified diffs against file protection and scope rules.
type DiffGate struct {
	config DiffGateConfig
}

// NewDiffGate creates a new diff verification gate with the given config.
func NewDiffGate(config DiffGateConfig) *DiffGate {
	return &DiffGate{config: config}
}

// DiffStats holds the parsed statistics of a unified diff.
type DiffStats struct {
	AddedLines    int
	DeletedLines  int
	ModifiedFiles []string
}

// Verify parses the unified diff content in the target and checks for
// protected file modifications and scope bloat.
func (g *DiffGate) Verify(ctx context.Context, target Target) (*VerificationReport, error) {
	start := time.Now()
	report := NewVerificationReport()

	switch target.TargetType {
	case TargetDiff:
		select {
		case <-ctx.Done():
			return report, ctx.Err()
		default:
		}
		stats, violations := g.parseAndCheckDiff(target.DiffContent)
		report.Violations = append(report.Violations, violations...)
		report.EvaluatedRules += len(g.config.ProtectedPaths) + 3 // path rules + 3 scope rules
		if g.config.MaxAddedLines > 0 {
			report.EvaluatedRules++
		}
		if g.config.MaxDeletedLines > 0 {
			report.EvaluatedRules++
		}
		if g.config.MaxTotalChanges > 0 {
			report.EvaluatedRules++
		}
		_ = stats
	case TargetFiles:
		// Check if any listed file is in a protected path
		for _, f := range target.Files {
			select {
			case <-ctx.Done():
				return report, ctx.Err()
			default:
			}
			for _, protected := range g.config.ProtectedPaths {
				if strings.HasPrefix(f, protected) {
					report.Violations = append(report.Violations, Violation{
						File:     f,
						Line:     0,
						Rule:     "file-protection",
						Message:  fmt.Sprintf("file %q is in protected path %q", f, protected),
						Severity: SeverityError,
					})
					report.EvaluatedRules++
				}
			}
		}
	}

	report.Duration = time.Since(start)
	if report.HasError() {
		report.Passed = false
	}

	return report, nil
}

// parseAndCheckDiff parses a unified diff and returns stats and violations.
func (g *DiffGate) parseAndCheckDiff(diffContent string) (*DiffStats, []Violation) {
	stats := &DiffStats{
		ModifiedFiles: []string{},
	}
	var violations []Violation
	scanner := bufio.NewScanner(strings.NewReader(diffContent))

	// Increase buffer size for large diffs
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)

	var currentFile string
	seenFiles := make(map[string]bool)

	for scanner.Scan() {
		line := scanner.Text()

		// Detect file headers
		if strings.HasPrefix(line, "--- a/") {
			continue
		}
		if strings.HasPrefix(line, "+++ b/") {
			currentFile = strings.TrimPrefix(line, "+++ b/")
			if !seenFiles[currentFile] {
				seenFiles[currentFile] = true
				stats.ModifiedFiles = append(stats.ModifiedFiles, currentFile)
			}
			continue
		}

		// Count added/removed lines
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			stats.AddedLines++
		} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
			stats.DeletedLines++
		}
	}

	// Check protected paths
	for _, f := range stats.ModifiedFiles {
		for _, protected := range g.config.ProtectedPaths {
			if strings.HasPrefix(f, protected) {
				violations = append(violations, Violation{
					File:     f,
					Line:     0,
					Rule:     "file-protection",
					Message:  fmt.Sprintf("file %q is in protected path %q", f, protected),
					Severity: SeverityError,
				})
			}
		}
	}

	// Check scope bloat
	if g.config.MaxAddedLines > 0 && stats.AddedLines > g.config.MaxAddedLines {
		violations = append(violations, Violation{
			File:     "",
			Line:     0,
			Rule:     "scope-bloat",
			Message:  fmt.Sprintf("added lines %d exceeds maximum %d", stats.AddedLines, g.config.MaxAddedLines),
			Severity: SeverityWarning,
		})
	}

	if g.config.MaxDeletedLines > 0 && stats.DeletedLines > g.config.MaxDeletedLines {
		violations = append(violations, Violation{
			File:     "",
			Line:     0,
			Rule:     "scope-bloat",
			Message:  fmt.Sprintf("deleted lines %d exceeds maximum %d", stats.DeletedLines, g.config.MaxDeletedLines),
			Severity: SeverityWarning,
		})
	}

	if g.config.MaxTotalChanges > 0 && (stats.AddedLines+stats.DeletedLines) > g.config.MaxTotalChanges {
		violations = append(violations, Violation{
			File:     "",
			Line:     0,
			Rule:     "scope-bloat",
			Message:  fmt.Sprintf("total changes %d exceeds maximum %d", stats.AddedLines+stats.DeletedLines, g.config.MaxTotalChanges),
			Severity: SeverityWarning,
		})
	}

	return stats, violations
}

// CheckProtectedFiles checks a list of file paths against protected path rules.
func (g *DiffGate) CheckProtectedFiles(files []string) []Violation {
	var violations []Violation
	for _, f := range files {
		for _, protected := range g.config.ProtectedPaths {
			if strings.HasPrefix(f, protected) {
				violations = append(violations, Violation{
					File:     f,
					Line:     0,
					Rule:     "file-protection",
					Message:  fmt.Sprintf("file %q is in protected path %q", f, protected),
					Severity: SeverityError,
				})
			}
		}
	}
	return violations
}
