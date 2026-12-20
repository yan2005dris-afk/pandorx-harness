package lineage

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	return cmd.Output()
}

const (
	RecommendedPRDiffLines = 400
	MaxPRDiffLines         = 600
)

// PRDiff separates counted text changes from files excluded from the size limit.
type PRDiff struct {
	Base, Head, MergeBase string
	Additions, Deletions  int
	BinaryFiles           []string
	ExcludedFiles         []PRDiffFile
}

// PRDiffFile records a textual file excluded from the review-size limit.
type PRDiffFile struct {
	Path                 string
	Additions, Deletions int
}

// Warning reports an accepted diff that exceeds the recommended size.
func (d PRDiff) Warning() string {
	total := d.Additions + d.Deletions
	if total > RecommendedPRDiffLines && total <= MaxPRDiffLines {
		return fmt.Sprintf("PR diff has %d counted lines, above the recommended %d: consider splitting it into smaller PRs",
			total, RecommendedPRDiffLines)
	}
	return ""
}

func (d PRDiff) CheckLimit() error {
	total := d.Additions + d.Deletions
	if total > MaxPRDiffLines {
		return fmt.Errorf("PR diff from %s to %s has %d counted lines, limit %d: split the change into reviewable stacked PRs",
			d.Base, d.Head, total, MaxPRDiffLines)
	}
	return nil
}

func excludedFromPRDiffLimit(path string) bool {
	return path == "pnpm-lock.yaml" || strings.HasSuffix(path, "/pnpm-lock.yaml")
}

func MeasurePRDiff(ctx context.Context, workspace, base, head string) (PRDiff, error) {
	diff := PRDiff{Base: base, Head: head}
	commits := make([]string, 0, 2)
	for _, ref := range []string{base, head} {
		output, err := runGit(ctx, workspace, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
		if err != nil {
			return diff, fmt.Errorf("resolve commit %q: %w", ref, err)
		}
		commits = append(commits, strings.TrimSpace(string(output)))
	}
	output, err := runGit(ctx, workspace, "merge-base", commits[0], commits[1])
	if err != nil {
		return diff, fmt.Errorf("find merge base for %q and %q (fetch the base, head and their history): %w", base, head, err)
	}
	diff.MergeBase = strings.TrimSpace(string(output))
	output, err = runGit(ctx, workspace, "diff", "--numstat", "-z", "--find-renames", "--no-ext-diff", "--no-textconv", diff.MergeBase, commits[1], "--")
	if err != nil {
		return diff, fmt.Errorf("measure PR diff: %w", err)
	}

	records := strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00")
	if len(output) == 0 {
		return diff, nil
	}
	for i := 0; i < len(records); i++ {
		fields := strings.SplitN(records[i], "\t", 3)
		if len(fields) != 3 {
			return diff, fmt.Errorf("invalid git numstat record")
		}
		path := fields[2]
		if path == "" {
			// A rename uses two separate NUL-delimited paths.
			if i+2 >= len(records) {
				return diff, fmt.Errorf("invalid git numstat rename record")
			}
			i += 2
			path = records[i]
		}
		if fields[0] == "-" && fields[1] == "-" {
			diff.BinaryFiles = append(diff.BinaryFiles, path)
			continue
		}
		added, addErr := strconv.Atoi(fields[0])
		deleted, deleteErr := strconv.Atoi(fields[1])
		if addErr != nil || deleteErr != nil {
			return diff, fmt.Errorf("invalid git numstat counts for %q", path)
		}
		if excludedFromPRDiffLimit(path) {
			diff.ExcludedFiles = append(diff.ExcludedFiles, PRDiffFile{Path: path, Additions: added, Deletions: deleted})
			continue
		}
		diff.Additions += added
		diff.Deletions += deleted
	}
	return diff, nil
}
