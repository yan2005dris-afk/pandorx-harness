package main

import (
	"fmt"

	"github.com/spf13/cobra"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func newPRSizeCmd() *cobra.Command {
	var base, head string
	cmd := &cobra.Command{
		Use:   "pr-size",
		Short: "Check the committed diff against the pull request's actual base",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			diff, err := orchestration.MeasurePRDiff(cmd.Context(), ".", base, head)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "PR diff %s...%s (merge base %s): +%d -%d, %d/%d counted lines\n",
				diff.Base, diff.Head, diff.MergeBase, diff.Additions, diff.Deletions, diff.Additions+diff.Deletions, orchestration.MaxPRDiffLines)
			for _, file := range diff.ExcludedFiles {
				fmt.Fprintf(out, "Excluded generated lockfile %q: +%d -%d lines\n", file.Path, file.Additions, file.Deletions)
			}
			for _, path := range diff.BinaryFiles {
				fmt.Fprintf(out, "Binary file for review: %q\n", path)
			}
			if warning := diff.Warning(); warning != "" {
				fmt.Fprintln(cmd.ErrOrStderr(), "Warning:", warning)
			}
			return diff.CheckLimit()
		},
	}
	cmd.Flags().StringVar(&base, "base", "", "actual pull request base branch, ref or commit")
	cmd.Flags().StringVar(&head, "head", "", "pull request head branch, ref or commit")
	_ = cmd.MarkFlagRequired("base")
	_ = cmd.MarkFlagRequired("head")
	return cmd
}
