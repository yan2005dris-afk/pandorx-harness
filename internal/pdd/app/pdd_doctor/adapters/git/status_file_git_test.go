package git

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpdateStatusFile(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		status  string
		want    string
		wantErr bool
	}{
		{
			name:   "replaces only the status value",
			body:   "# Plan\r\nStatus: wrong\r\nKeep this text.\r\n",
			status: "progress",
			want:   "# Plan\r\nStatus: progress\r\nKeep this text.\r\n",
		},
		{
			name:   "inserts a missing status before first section",
			body:   "# Plan\n\n## 1. Scope\nKeep this text.\n",
			status: "progress",
			want:   "# Plan\n\nStatus: progress\n\n## 1. Scope\nKeep this text.\n",
		},
		{
			name:   "inserts a missing status into frontmatter",
			body:   "---\ntitle: Plan\n---\n# Plan\n\n## Scope\n",
			status: "progress",
			want:   "---\ntitle: Plan\nstatus: progress\n---\n# Plan\n\n## Scope\n",
		},
		{
			name:   "preserves CRLF when inserting a status",
			body:   "# Plan\r\n\r\n## Scope\r\n",
			status: "progress",
			want:   "# Plan\r\n\r\nStatus: progress\r\n\r\n## Scope\r\n",
		},
		{
			name:   "ignores status in fenced header code when inserting",
			body:   "# Plan\n```yaml\nStatus: example\n```\n## Scope\n",
			status: "progress",
			want:   "# Plan\n```yaml\nStatus: example\n```\nStatus: progress\n\n## Scope\n",
		},
		{
			name:   "preserves bold metadata format",
			body:   "- **Status:** wrong\n",
			status: "progress",
			want:   "- **Status:** progress\n",
		},
		{
			name:   "writes done for archive",
			body:   "Status: archive\n",
			status: "done",
			want:   "Status: done\n",
		},
		{
			name:   "updates frontmatter and preserves header metadata and body code",
			body:   "---\nstatus: ready\n---\n\n# Review\nStatus: active\n\n## Body\n\n```text\nStatus: 200 OK\n```\n- **Status:** preserve me\n",
			status: "done",
			want:   "---\nstatus: done\n---\n\n# Review\nStatus: active\n\n## Body\n\n```text\nStatus: 200 OK\n```\n- **Status:** preserve me\n",
		},
		{
			name:   "body metadata does not replace header status",
			body:   "# Plan\nStatus: old\n## Body\n- **Status:** keep this\n",
			status: "progress",
			want:   "# Plan\nStatus: progress\n## Body\n- **Status:** keep this\n",
		},
		{
			name:    "duplicate header fields return error and preserve bytes",
			body:    "# Plan\nStatus: plan\n- **Status:** progress\n## Body\nKeep this.\n",
			status:  "review",
			want:    "# Plan\nStatus: plan\n- **Status:** progress\n## Body\nKeep this.\n",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "item.md")
			if err := os.WriteFile(path, []byte(tt.body), 0o640); err != nil {
				t.Fatal(err)
			}
			err := UpdateStatusFile(path, tt.status)
			if tt.wantErr {
				if err == nil {
					t.Fatal("UpdateStatusFile() error = nil, want duplicate Status error")
				}
			} else if err != nil {
				t.Fatalf("UpdateStatusFile(): %v", err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Fatalf("content = %q, want %q", got, tt.want)
			}
		})
	}
}
