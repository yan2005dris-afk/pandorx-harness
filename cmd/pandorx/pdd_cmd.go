package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
	pdd_doctor "github.com/yan2005dris-afk/pandorx/internal/pdd/app/pdd_doctor"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/pdd_doctor/adapters/git"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

// newPddCmd constructs the `pandorx pdd` command group.
func newPddCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pdd",
		Short: "PDD workspace management utilities",
	}

	addPDDItemCommands(cmd)
	cmd.AddCommand(newPddDoctorCmd(), newPddMoveCmd(), newPddApprovalsCmd(), newPRSizeCmd())
	return cmd
}

var pddMoveSlugPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func newPddMoveCmd() *cobra.Command {
	var workspace string
	var expectedRevision int64
	cmd := &cobra.Command{
		Use:   "move <slug> <plan|progress|review|archive>",
		Short: "Move a PDD work item between canonical columns",
		Args:  cobra.ExactArgs(2),
		// main prints returned errors; silence Cobra here to avoid printing twice.
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			rootDir := strings.TrimSpace(workspace)
			if rootDir == "" {
				var err error
				rootDir, err = os.Getwd()
				if err != nil {
					return fmt.Errorf("pdd move: get working directory: %w", err)
				}
			}
			var expected *int64
			if cmd.Flags().Changed("expected-revision") {
				expected = &expectedRevision
			}
			moved, revision, err := movePDDItem(rootDir, args[0], args[1], expected)
			if err != nil {
				return err
			}
			status, _ := pdddomain.StatusFor(args[1])
			if moved {
				fmt.Fprintf(cmd.OutOrStdout(), "Moved %s to pdd/%s/ (Status: %s, revision %d).\n", args[0], args[1], status, revision)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "%s is already in pdd/%s/ (Status: %s, revision %d).\n", args[0], args[1], status, revision)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "repository root (default: current directory)")
	cmd.Flags().Int64Var(&expectedRevision, "expected-revision", 0, "revision read from the document (required)")
	return cmd
}

func movePDDItem(rootDir, slug, destination string, expected *int64) (bool, int64, error) {
	status, ok := pdddomain.StatusFor(destination)
	if !ok {
		return false, 0, fmt.Errorf("pdd move: invalid column %q; choose plan, progress, review, or archive", destination)
	}
	if !pddMoveSlugPattern.MatchString(slug) {
		return false, 0, fmt.Errorf("pdd move: invalid slug %q", slug)
	}

	sources, err := findPDDMoveSources(rootDir, slug)
	if err != nil {
		return false, 0, fmt.Errorf("pdd move: find %q: %w", slug, err)
	}
	if len(sources) == 0 {
		return false, 0, fmt.Errorf("pdd move: work item %q not found in pdd/plan, pdd/progress, pdd/review, pdd/archive, or legacy pdd/active", slug)
	}
	if len(sources) > 1 {
		return false, 0, fmt.Errorf("pdd move: multiple work items found for slug %q: %s", slug, strings.Join(sources, ", "))
	}

	// Validate identity and CAS before touching the worktree; the locked write
	// below re-checks both.
	source := sources[0]
	content, err := os.ReadFile(filepath.Join(rootDir, filepath.FromSlash(source)))
	if err != nil {
		return false, 0, fmt.Errorf("pdd move: read %s: %w", source, err)
	}
	if _, err := pdddomain.DocumentStatus(content); err != nil {
		return false, 0, fmt.Errorf("pdd move: %w", err)
	}
	current, err := pdddomain.DocumentRevision(content)
	if err != nil {
		return false, 0, fmt.Errorf("pdd move: %w", err)
	}
	if expected == nil {
		return false, 0, pdddomain.RevisionRequired(slug, pdddomain.RepresentationMarkdown, current)
	}
	if *expected != current {
		return false, 0, &pdddomain.RevisionConflictError{Slug: slug, Representation: pdddomain.RepresentationMarkdown, Expected: *expected, Actual: current}
	}

	destinationPath := filepath.ToSlash(filepath.Join("pdd", destination, slug+".md"))
	if source == destinationPath {
		revision, _, err := git.UpdateRevisionFile(filepath.Join(rootDir, filepath.FromSlash(destinationPath)), expected, status)
		if err != nil {
			return false, 0, fmt.Errorf("pdd move: update %s: %w", destinationPath, err)
		}
		return false, revision, nil
	}
	if err := os.MkdirAll(filepath.Join(rootDir, "pdd", destination), 0o755); err != nil {
		return false, 0, fmt.Errorf("pdd move: create destination column: %w", err)
	}
	gitCmd := exec.Command("git", "-C", rootDir, "mv", source, destinationPath)
	if output, err := gitCmd.CombinedOutput(); err != nil {
		return false, 0, fmt.Errorf("pdd move: git mv %s %s: %w: %s", source, destinationPath, err, strings.TrimSpace(string(output)))
	}
	revision, _, err := git.UpdateRevisionFile(filepath.Join(rootDir, filepath.FromSlash(destinationPath)), expected, status)
	if err != nil {
		rollback := exec.Command("git", "-C", rootDir, "mv", destinationPath, source)
		rollbackOutput, rollbackErr := rollback.CombinedOutput()
		if rollbackErr != nil {
			return false, 0, fmt.Errorf("pdd move: update %s: %w; rollback failed: %v: %s", destinationPath, err, rollbackErr, strings.TrimSpace(string(rollbackOutput)))
		}
		return false, 0, fmt.Errorf("pdd move: update %s: %w (move rolled back)", destinationPath, err)
	}
	return true, revision, nil
}

func findPDDMoveSources(rootDir, slug string) ([]string, error) {
	directories := append(pdddomain.Columns(), "active")
	var matches []string
	for _, directory := range directories {
		relative := filepath.ToSlash(filepath.Join("pdd", directory, slug+".md"))
		_, err := os.Stat(filepath.Join(rootDir, filepath.FromSlash(relative)))
		if err == nil {
			matches = append(matches, relative)
			continue
		}
		if !os.IsNotExist(err) {
			return nil, err
		}
	}
	return matches, nil
}

// newPddDoctorCmd constructs the `pandorx pdd doctor` subcommand.
func newPddDoctorCmd() *cobra.Command {
	var fix bool
	var workspace string

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check pdd/ directory for stale items",
		Long: `Scans the canonical PDD columns and legacy pdd/active/ items for stale metadata:

  R1: Legacy item in pdd/active/ whose branch is merged into develop,
      or whose slug appears in develop commit messages.
  R2: Same slug present in both legacy pdd/active/ and pdd/archive/ (duplicate).
  R3: Legacy pdd/active/ item with status: done or section 9 filled.
  R4: explicit Status field is not the canonical value for its column (plan, progress, review, done).
  R5: explicit Revision field is duplicated, not a non-negative decimal integer, or exceeds int64.
  R6: a refinement approval is pending after its proposal was decided, or its task mirror lags (missing lineage or verdict, or no row).
  R7: an execution run disagrees with its approval, job or frozen task revision:
      an applied approval without a run, a dispatched run without a Job,
      a run whose frozen revision is not the task's, or a terminal run with a live Job.
  R8: a chat conversation is unreadable, unattributed or unsequenced: an
      unsupported payload schema, a message of a task conversation without task
      identity, a task pointing at a missing conversation, a provider handle
      with no persisted message, or a message without sequence in a v20 workspace.
  R9: a human checkpoint or its answer command is inconsistent: a paused Job
      without a derivable identity or with a checkpoint_id that disagrees with its
      question, a pause that kept an answer, half-written answer columns, or a
      human_answer event whose actor or command disagrees with the Job.

With --fix, applies only unambiguous actions (R2: remove active copy,
R3: move to archive, R4: correct the Status field). R1, R5, R6, R7, R8 and R9 are read-only and require manual review.

Scanning is bounded: items beyond the per-directory limit and files that
cannot be read are listed as skipped instead of being ignored silently.

Exit code is non-zero if any findings exist.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			rootDir := strings.TrimSpace(workspace)
			if rootDir == "" {
				var err error
				rootDir, err = os.Getwd()
				if err != nil {
					return fmt.Errorf("get working directory: %w", err)
				}
			}

			reader := git.NewWorkspaceReaderGit(rootDir)
			svc := pdd_doctor.NewDoctorService(reader)

			findings, err := svc.Run()
			if err != nil {
				return fmt.Errorf("doctor check failed: %w", err)
			}
			approvalIssues, err := approvalFindings(cmd.Context(), rootDir)
			if err != nil {
				return fmt.Errorf("doctor approval check failed: %w", err)
			}
			findings = append(findings, approvalIssues...)
			runIssues, err := runFindings(cmd.Context(), rootDir)
			if err != nil {
				return fmt.Errorf("doctor run check failed: %w", err)
			}
			findings = append(findings, runIssues...)
			chatIssues, err := chatFindings(cmd.Context(), rootDir)
			if err != nil {
				return fmt.Errorf("doctor chat check failed: %w", err)
			}
			findings = append(findings, chatIssues...)
			checkpointIssues, err := checkpointFindings(cmd.Context(), rootDir)
			if err != nil {
				return fmt.Errorf("doctor checkpoint check failed: %w", err)
			}
			findings = append(findings, checkpointIssues...)

			out := cmd.OutOrStdout()
			printSkipped := func() {
				if skipped := svc.Skipped(); len(skipped) > 0 {
					fmt.Fprintf(out, "skipped %d item(s) not inspected:\n", len(skipped))
					for _, p := range skipped {
						fmt.Fprintf(out, "  - %s\n", p)
					}
				}
			}

			if len(findings) == 0 {
				fmt.Fprintln(out, "No stale items found.")
				printSkipped()
				return nil
			}

			for _, f := range findings {
				fmt.Fprintf(out, "[%s] %s — %s\n", f.Rule, f.Path, f.Suggestion)
				fmt.Fprintf(out, "      Detail: %s\n", f.Detail)
			}

			if fix {
				actions, err := svc.Fix(findings)
				if err != nil {
					return fmt.Errorf("fix failed: %w", err)
				}
				if len(actions) > 0 {
					fmt.Fprintln(out)
					fmt.Fprintln(out, "Applied fixes:")
					for _, a := range actions {
						fmt.Fprintf(out, "  - %s\n", a)
					}
				} else {
					fmt.Fprintln(out)
					fmt.Fprintln(out, "No auto-fixable findings (R1 requires manual review).")
				}
			}

			printSkipped()
			fmt.Fprintf(out, "\n%d finding(s)\n", len(findings))
			cmd.SilenceErrors = true
			return ExitFindings{}
		},
	}

	cmd.Flags().BoolVar(&fix, "fix", false, "apply unambiguous fixes (R2: remove duplicate, R3: move to archive, R4: correct Status)")
	cmd.Flags().StringVar(&workspace, "workspace", "", "repository root (default: current directory)")
	return cmd
}

// ExitFindings is returned by the doctor command when findings exist.
// It signals a non-zero exit code without printing a usage error.
type ExitFindings struct{}

func (ExitFindings) Error() string {
	return "stale items found"
}
