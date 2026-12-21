package runner

import (
	"fmt"
	"strings"
)

// DistillTestOutput condenses raw test output for context efficiency.
func DistillTestOutput(raw string, exitCode int) string {
	if exitCode == 0 {
		count := 0
		if strings.TrimSpace(raw) != "" {
			count = strings.Count(raw, "--- PASS:")
		}
		return fmt.Sprintf("✅ PASS: All %d tests passed (output condensed for context efficiency)", count)
	}

	lines := strings.Split(raw, "\n")
	keep := make([]bool, len(lines))
	matched := false

	for i := range lines {
		if strings.Contains(lines[i], "FAIL:") || strings.Contains(lines[i], "--- FAIL:") || strings.Contains(lines[i], "Error:") || strings.Contains(lines[i], "panic:") || strings.Contains(lines[i], "AssertionError") {
			matched = true
			start := max(0, i-10)
			end := min(len(lines)-1, i+10)
			for j := start; j <= end; j++ {
				keep[j] = true
			}
		}
	}

	if !matched {
		for i := len(lines) - 1; i >= len(lines)-20 && i >= 0; i-- {
			keep[i] = true
		}
	}

	var keptLines []string
	for i, k := range keep {
		if k {
			keptLines = append(keptLines, lines[i])
		}
	}

	return strings.Join(keptLines, "\n")
}

// DistillDiffOutput prunes lockfiles and truncates per-file sections in a raw git diff.
func DistillDiffOutput(rawDiff string, maxLinesPerFile int) string {
	if strings.TrimSpace(rawDiff) == "" {
		return ""
	}

	if maxLinesPerFile <= 0 {
		maxLinesPerFile = 200
	}

	sections := strings.Split(rawDiff, "\ndiff --git ")
	var processedSections []string

	for i, section := range sections {
		if section == "" {
			continue
		}

		if i > 0 {
			section = "diff --git " + section
		}

		lines := strings.Split(section, "\n")
		filePath := ""
		if len(lines) > 0 {
			parts := strings.SplitN(lines[0], " b/", 2)
			if len(parts) == 2 {
				filePath = strings.TrimSpace(parts[1])
			}
		}

		if isDistillLockfile(filePath) {
			added, removed := countDistillDiffLines(lines)
			processedSections = append(processedSections, fmt.Sprintf("[%s]: Lockfile updated (+%d/-%d lines). Diff omitted for context efficiency.", filePath, added, removed))
		} else if len(lines) > maxLinesPerFile {
			truncated := len(lines) - maxLinesPerFile
			lines = lines[:maxLinesPerFile]
			lines = append(lines, fmt.Sprintf("... (%d lines truncated for context efficiency)", truncated))
			processedSections = append(processedSections, strings.Join(lines, "\n"))
		} else {
			processedSections = append(processedSections, strings.Join(lines, "\n"))
		}
	}

	return strings.Join(processedSections, "\n")
}

func isDistillLockfile(filePath string) bool {
	lockfiles := []string{"pnpm-lock.yaml", "package-lock.json", "yarn.lock", "go.sum", "Cargo.lock", ".lock", ".map", ".min.js"}
	for _, lockfile := range lockfiles {
		if strings.HasSuffix(filePath, lockfile) {
			return true
		}
	}
	return false
}

func countDistillDiffLines(lines []string) (added, removed int) {
	for _, line := range lines {
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			added++
		} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
			removed++
		}
	}
	return
}
