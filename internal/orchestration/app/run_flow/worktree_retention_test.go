package run_flow_test

import (
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestParseWorktreeRetention(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    run_flow.WorktreeRetention
		wantErr bool
	}{
		{name: "empty is the default", value: "", want: run_flow.WorktreeRetentionPreserve},
		{name: "preserve", value: "preserve", want: run_flow.WorktreeRetentionPreserve},
		{name: "cleanup with spaces", value: " cleanup ", want: run_flow.WorktreeRetentionCleanup},
		{name: "unknown", value: "delete", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := run_flow.ParseWorktreeRetention(tc.value)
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
