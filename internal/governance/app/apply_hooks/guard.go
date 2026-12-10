package apply_hooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	pdd_doctor "github.com/yan2005dris-afk/pandorx/internal/pdd/app/pdd_doctor"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/pdd_doctor/adapters/git"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

var dangerousPatterns = []*regexp.Regexp{
	regexp.MustCompile(`rm -rf`),
	regexp.MustCompile(`rm -r `),
	regexp.MustCompile(`mkfs`),
	regexp.MustCompile(`dd if=`),
	regexp.MustCompile(`:\(\)\{:\|:&\};:`),
	regexp.MustCompile(`curl.*\| bash`),
	regexp.MustCompile(`wget.*\| bash`),
}

func guardPrePush(workspace string) error {
	out, err := exec.Command("git", "-C", workspace, "symbolic-ref", "--short", "HEAD").Output()
	if err != nil {
		return fmt.Errorf("cannot determine current branch: %w", err)
	}
	branch := strings.TrimSpace(string(out))
	if branch == "main" || branch == "develop" {
		return fmt.Errorf("direct push to '%s' is not allowed; create a feature branch from 'develop'", branch)
	}
	remoteBranch := "origin/" + branch
	if err := exec.Command("git", "-C", workspace, "rev-parse", "--verify", remoteBranch).Run(); err == nil {
		out, err := exec.Command("git", "-C", workspace, "rev-list", "--count", "HEAD.."+remoteBranch).Output()
		if err == nil {
			behind := strings.TrimSpace(string(out))
			if behind != "0" {
				return fmt.Errorf("branch '%s' is %s commit(s) behind '%s'; pull or rebase before pushing", branch, behind, remoteBranch)
			}
		}
	}
	if base := os.Getenv("PANDORX_PR_BASE"); base != "" {
		diff, err := orchestration.MeasurePRDiff(context.Background(), workspace, base, "HEAD")
		if err != nil {
			return err
		}
		if warning := diff.Warning(); warning != "" {
			fmt.Fprintln(os.Stderr, "Warning:", warning)
		}
		if err := diff.CheckLimit(); err != nil {
			return err
		}
	}
	cmd := exec.Command("go", "test", "./...")
	cmd.Dir = workspace
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("tests failed:\n%s", string(output))
	}
	cmd = exec.Command("go", "vet", "./...")
	cmd.Dir = workspace
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go vet found issues:\n%s", string(output))
	}
	if err := guardPrePushPDD(workspace); err != nil {
		return err
	}
	return nil
}

func guardCommitMsg(msgFile string) error {
	data, err := os.ReadFile(msgFile)
	if err != nil {
		return fmt.Errorf("cannot read commit message file: %w", err)
	}
	msg := string(data)
	lower := strings.ToLower(msg)
	if strings.HasPrefix(lower, "merge") || strings.HasPrefix(lower, "revert") {
		return nil
	}
	for _, line := range strings.Split(msg, "\n") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "risk:") {
			return nil
		}
	}
	return fmt.Errorf("commit message must contain a 'Risk:' line; example: Risk: item 1 (reason)")
}

func pddPathsTouched(workspace string) (bool, error) {
	if err := exec.Command("git", "-C", workspace, "rev-parse", "--verify", "develop").Run(); err != nil {
		return false, nil
	}
	diffOut, err := exec.Command("git", "-C", workspace, "diff", "--name-only", "develop...HEAD").Output()
	if err != nil {
		return false, fmt.Errorf("git diff: %w", err)
	}
	for _, line := range strings.Split(string(diffOut), "\n") {
		path := strings.TrimSpace(line)
		if strings.HasPrefix(path, "pdd/active/") {
			return true, nil
		}
		for _, column := range pdddomain.Columns() {
			if strings.HasPrefix(path, "pdd/"+column+"/") {
				return true, nil
			}
		}
	}
	return false, nil
}

func guardPrePushPDD(workspace string) error {
	touched, err := pddPathsTouched(workspace)
	if err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: pdd doctor skip (cannot compute diff): %v\n", err)
		return nil
	}
	reader := git.NewWorkspaceReaderGit(workspace)
	svc := pdd_doctor.NewDoctorService(reader)
	findings, err := svc.Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "WARNING: pdd doctor skip (doctor error): %v\n", err)
		return nil
	}
	if len(findings) == 0 {
		return nil
	}
	if touched {
		var lines []string
		lines = append(lines, "PDD doctor found stale items and your branch modifies pdd/ files:")
		for _, f := range findings {
			lines = append(lines, fmt.Sprintf("  - [%s] %s: %s (suggestion: %s)", f.Rule, f.Path, f.Detail, f.Suggestion))
		}
		lines = append(lines, "")
		lines = append(lines, "Fix with: pandorx pdd doctor --fix")
		lines = append(lines, "Move the item with: pandorx pdd move <slug> <plan|progress|review|archive>")
		return errors.New(strings.Join(lines, "\n"))
	}
	var lines []string
	lines = append(lines, "WARNING: PDD doctor found stale items (not blocking — branch does not touch pdd/):")
	for _, f := range findings {
		lines = append(lines, fmt.Sprintf("  - [%s] %s: %s", f.Rule, f.Path, f.Detail))
	}
	lines = append(lines, "Run: pandorx pdd doctor --fix")
	io.WriteString(os.Stderr, strings.Join(lines, "\n")+"\n")
	return nil
}

func guardPreTool() error {
	var toolCall struct {
		Event   string `json:"event"`
		Tool    string `json:"tool"`
		Command string `json:"command"`
		Pattern string `json:"pattern,omitempty"`
	}
	decoder := json.NewDecoder(os.Stdin)
	if err := decoder.Decode(&toolCall); err != nil {
		return fmt.Errorf("hook-guard: failed to read tool call from stdin: %w", err)
	}
	for _, pat := range dangerousPatterns {
		if pat.MatchString(toolCall.Command) {
			decision := `{"decision":"deny","reason":"command matches dangerous pattern ` + pat.String() + `"}`
			fmt.Print(decision)
			return nil
		}
	}
	allow := `{"decision":"allow"}`
	fmt.Print(allow)
	return nil
}
