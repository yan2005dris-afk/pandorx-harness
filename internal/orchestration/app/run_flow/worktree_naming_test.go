package run_flow

import (
	"testing"
)

func TestSynthesizeBranchName(t *testing.T) {
	tests := []struct {
		name     string
		account  string
		opts     WorktreeOptions
		wantType string
		wantSlug string
	}{
		{
			name:    "feat from plain task",
			account: "yan2005dris-afk",
			opts: WorktreeOptions{
				JobID: "job-1795006595384147594",
				Task:  "Implementar el Centralized Memory Engine",
			},
			wantType: "feat",
			wantSlug: "implementar-el-centralized-memory-engine-17950065",
		},
		{
			name:    "fix from bug report",
			account: "yan2005dris-afk",
			opts: WorktreeOptions{
				JobID: "job-998877665544332211",
				Task:  "Fix worker worktree naming convention",
			},
			wantType: "fix",
			wantSlug: "fix-worker-worktree-naming-convention-99887766",
		},
		{
			name:    "docs task with ticket",
			account: "yan2005dris-afk",
			opts: WorktreeOptions{
				JobID:    "job-11223344",
				TicketID: "docs-api-spec",
				Task:     "Document openapi schemas",
			},
			wantType: "docs",
			wantSlug: "docs-api-spec-11223344",
		},
		{
			name:    "empty account defaults to pandorx",
			account: "",
			opts: WorktreeOptions{
				JobID: "job-55667788",
				Task:  "Refactor sqlite storage engine",
			},
			wantType: "refactor",
			wantSlug: "refactor-sqlite-storage-engine-55667788",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SynthesizeBranchName(tc.account, tc.opts)
			wantPrefix := tc.account
			if wantPrefix == "" {
				wantPrefix = "pandorx"
			}
			expected := wantPrefix + "/" + tc.wantType + "/" + tc.wantSlug
			if got != expected {
				t.Errorf("got %q, want %q", got, expected)
			}
		})
	}
}

func TestParseRemoteAccount(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"https://github.com/yan2005dris-afk/pandorx.git", "yan2005dris-afk"},
		{"https://github.com/my-org/project", "my-org"},
		{"git@github.com:octocat/Hello-World.git", "octocat"},
		{"git@gitlab.com:team-alpha/service.git", "team-alpha"},
		{"", ""},
	}

	for _, tc := range tests {
		t.Run(tc.url, func(t *testing.T) {
			got := parseRemoteAccount(tc.url)
			if got != tc.want {
				t.Errorf("parseRemoteAccount(%q) = %q, want %q", tc.url, got, tc.want)
			}
		})
	}
}
