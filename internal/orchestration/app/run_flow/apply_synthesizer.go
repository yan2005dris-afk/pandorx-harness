package run_flow

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

type TestExecutionRecord struct {
	Command  string
	Output   string
	ExitCode int
}

type ApplySynthesisInput struct {
	Task                 string
	PlanContent          string
	ModifiedFiles        []string
	TestRecords          []TestExecutionRecord
	RawImplementerOutput string
}

func GitDiffFiles(ctx context.Context, workspaceDir string) ([]string, error) {
	if workspaceDir == "" {
		workspaceDir = "."
	}
	cmd := exec.CommandContext(ctx, "git", "status", "--porcelain=v1")
	cmd.Dir = workspaceDir
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}

	var files []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(string(out), "\n") {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) < 4 {
			continue
		}
		filePath := strings.TrimSpace(trimmed[2:])
		if arrowIdx := strings.Index(filePath, "->"); arrowIdx != -1 {
			filePath = strings.TrimSpace(filePath[arrowIdx+2:])
		}
		filePath = strings.Trim(filePath, "\"")
		norm := filepath.ToSlash(filepath.Clean(filePath))
		if norm != "" && !seen[norm] {
			seen[norm] = true
			files = append(files, norm)
		}
	}
	return files, nil
}

func SynthesizeApplyMD(input ApplySynthesisInput) string {
	var b strings.Builder

	task := strings.TrimSpace(input.Task)
	if task == "" {
		task = "Implementación"
	}
	fmt.Fprintf(&b, "# Apply — %s\n\n", task)

	b.WriteString("## Specs cubiertas\n")
	specs := domain.ExtractSpecsFromText(input.PlanContent)
	if len(specs) == 0 {
		b.WriteString("- (ningún spec declarado en el plan)\n")
	} else {
		for _, s := range specs {
			if specIsCovered(input.RawImplementerOutput, s) {
				fmt.Fprintf(&b, "- %s ✅\n", s)
			} else {
				fmt.Fprintf(&b, "- %s\n", s)
			}
		}
	}
	b.WriteString("\n")

	b.WriteString("## Archivos\n")
	if len(input.ModifiedFiles) == 0 {
		b.WriteString("- (ninguno reportado por git diff)\n")
	} else {
		for _, f := range input.ModifiedFiles {
			fmt.Fprintf(&b, "- `%s`\n", f)
		}
	}
	b.WriteString("\n")

	b.WriteString("## Verificación\n")
	reported := reportedVerification(input.RawImplementerOutput)
	if reported != "" {
		b.WriteString(reported)
		b.WriteString("\n")
	}
	if len(input.TestRecords) > 0 {
		for _, rec := range input.TestRecords {
			status := "passed"
			if strings.TrimSpace(rec.Output) == "" {
				status = "inconclusive"
			} else if rec.ExitCode != 0 {
				status = "failed"
			}
			fmt.Fprintf(&b, "- `%s` → %s (exit status %d)\n", rec.Command, status, rec.ExitCode)
			if strings.TrimSpace(rec.Output) != "" {
				b.WriteString("```\n")
				b.WriteString(strings.TrimSpace(rec.Output))
				b.WriteString("\n```\n")
			}
		}
	} else if reported == "" {
		b.WriteString("- No verification was captured by the harness (no test records).\n")
	}
	b.WriteString("\n")

	if title, body, ok := ExtractDecisionFromOutput(input.RawImplementerOutput); ok {
		b.WriteString("## Decisiones\n")
		fmt.Fprintf(&b, "- **%s**: %s\n\n", title, body)
	}

	trimmedRaw := strings.TrimSpace(input.RawImplementerOutput)
	if trimmedRaw != "" && !strings.Contains(trimmedRaw, "## Specs cubiertas") {
		b.WriteString("## Resumen de ejecución\n")
		b.WriteString(trimmedRaw)
		b.WriteString("\n")
	}

	return b.String()
}

// reportedVerification preserves the source evidence when the harness repairs an Apply report.
func reportedVerification(output string) string {
	headings := sectionHeaderRe.FindAllStringSubmatchIndex(output, -1)
	for i, heading := range headings {
		title := strings.TrimSuffix(strings.TrimSpace(output[heading[2]:heading[3]]), ":")
		if strings.EqualFold(title, "Verificación") {
			end := len(output)
			if i+1 < len(headings) {
				end = headings[i+1][0]
			}
			return strings.TrimSpace(output[heading[1]:end])
		}
	}
	return ""
}

// specIsCovered reports whether the raw implementer output explicitly marks
// the given spec id as done: the spec id appears as a whole token (the
// characters before and after it are not letters or digits) together with a
// done marker (✅, [x], [X], (done), hecho, done, completado, ✔) on the same
// line. The harness never defaults a spec to covered.
func specIsCovered(raw, spec string) bool {
	markers := []string{"✅", "[x]", "[X]", "(done)", "hecho", "done", "completado", "✔"}
	for _, line := range strings.Split(raw, "\n") {
		if !specTokenPresent(line, spec) {
			continue
		}
		lower := strings.ToLower(line)
		for _, m := range markers {
			if strings.Contains(lower, strings.ToLower(m)) {
				return true
			}
		}
	}
	return false
}

// specTokenPresent reports whether spec appears as a whole token in line:
// the characters immediately before and after the match must not be a
// letter or digit, so S1 does not match inside S10.
func specTokenPresent(line, spec string) bool {
	for start := 0; ; {
		idx := strings.Index(line[start:], spec)
		if idx == -1 {
			return false
		}
		abs := start + idx
		beforeOK := abs == 0 || !isIdentChar(rune(line[abs-1]))
		afterIdx := abs + len(spec)
		afterOK := afterIdx >= len(line) || !isIdentChar(rune(line[afterIdx]))
		if beforeOK && afterOK {
			return true
		}
		start = abs + 1
	}
}

func isIdentChar(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}
