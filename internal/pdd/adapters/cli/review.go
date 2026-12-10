package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

// MaxReviewFileSize limits review reading to 2MB to prevent resource exhaustion.
const MaxReviewFileSize = 2 * 1024 * 1024

// NewReviewCmd constructs the `pandorx review` command group.
func NewReviewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "review",
		Short: "Manage and validate PDD review artifacts",
	}

	cmd.AddCommand(newReviewValidateCmd())
	cmd.AddCommand(newComplexityCmd())
	return cmd
}

// newReviewValidateCmd constructs the `pandorx review validate <path>` command.
func newReviewValidateCmd() *cobra.Command {
	var crossPlanPath string
	var crossApplyPath string

	cmd := &cobra.Command{
		Use:   "validate <path>",
		Short: "Validate that a review.md file adheres to canonical PDD review structure",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			reviewPath := filepath.Clean(args[0])

			reviewContent, err := readSafeFile(reviewPath)
			if err != nil {
				return fmt.Errorf("failed to read review file: %w", err)
			}

			report, err := domain.ValidateReviewArtifact(string(reviewContent))
			if err != nil {
				return fmt.Errorf("review validation failed: %w", err)
			}

			if crossPlanPath != "" {
				cleanPlanPath := filepath.Clean(crossPlanPath)
				planContent, err := readSafeFile(cleanPlanPath)
				if err != nil {
					return fmt.Errorf("failed to read plan file for cross-validation: %w", err)
				}

				var applyContent []byte
				if crossApplyPath != "" {
					cleanApplyPath := filepath.Clean(crossApplyPath)
					applyContent, err = readSafeFile(cleanApplyPath)
					if err != nil {
						return fmt.Errorf("failed to read apply file for cross-validation: %w", err)
					}
				}

				if err := domain.ValidateCrossItemReview(string(planContent), string(applyContent), string(reviewContent)); err != nil {
					return fmt.Errorf("cross-validation failed: %w", err)
				}
				fmt.Fprintln(cmd.OutOrStdout(), "Review cross-validation against plan and apply succeeded.")
			}

			fmt.Fprintf(cmd.OutOrStdout(), "Review %s satisfies canonical PDD review structure (dictamen: %s, specs evaluated: %d, findings: %d).\n",
				reviewPath, report.Dictamen, len(report.Specs), len(report.Findings))
			return nil
		},
	}

	cmd.Flags().StringVar(&crossPlanPath, "cross-plan", "", "path to plan.md for cross-item spec audit validation")
	cmd.Flags().StringVar(&crossApplyPath, "cross-apply", "", "path to apply.md for cross-item spec implementation evidence validation")

	return cmd
}

func readSafeFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if fi.Size() > MaxReviewFileSize {
		return nil, fmt.Errorf("file %s exceeds maximum size limit of %d bytes", path, MaxReviewFileSize)
	}

	lr := io.LimitReader(f, MaxReviewFileSize+1)
	content, err := io.ReadAll(lr)
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > MaxReviewFileSize {
		return nil, fmt.Errorf("file %s exceeds maximum size limit of %d bytes", path, MaxReviewFileSize)
	}

	return content, nil
}
