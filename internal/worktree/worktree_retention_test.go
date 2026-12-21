package worktree_test

import (
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/worktree"
)

func TestParseWorktreeRetention(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    worktree.WorktreeRetention
		wantErr bool
	}{
		{name: "empty is the default", value: "", want: worktree.WorktreeRetentionPreserve},
		{name: "preserve", value: "preserve", want: worktree.WorktreeRetentionPreserve},
		{name: "cleanup with spaces", value: " cleanup ", want: worktree.WorktreeRetentionCleanup},
		{name: "unknown", value: "delete", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := worktree.ParseWorktreeRetention(tc.value)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseWorktreeRetention(%q) = %q, want an error", tc.value, got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("ParseWorktreeRetention(%q) = %q, %v; want %q", tc.value, got, err, tc.want)
			}
		})
	}
}
