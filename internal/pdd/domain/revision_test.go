package domain

import "testing"

func TestDocumentRevisionAndRewrite(t *testing.T) {
	cases := []struct {
		content  string
		status   string
		revision int64
		want     string
	}{
		{"# Plan: Demo\n\nStatus: progress\n\nBody\n", "review", 3, "# Plan: Demo\n\nStatus: review\nRevision: 3\n\nBody\n"},
		{"---\nstatus: plan\n---\n# Plan\n", "progress", 1, "---\nstatus: progress\nrevision: 1\n---\n# Plan\n"},
	}
	for _, tc := range cases {
		got, err := RewriteStatusAndRevision([]byte(tc.content), tc.status, tc.revision)
		if err != nil || string(got) != tc.want {
			t.Fatalf("RewriteStatusAndRevision(%q) = %q, %v; want %q", tc.content, got, err, tc.want)
		}
		if revision, err := DocumentRevision(got); err != nil || revision != tc.revision {
			t.Fatalf("DocumentRevision = %d, %v; want %d", revision, err, tc.revision)
		}
	}
	if revision, err := DocumentRevision([]byte("# Plan\nStatus: plan\n")); err != nil || revision != 0 {
		t.Fatalf("DocumentRevision(absent) = %d, %v; want 0", revision, err)
	}
}

func TestDocumentRevisionRejectsInvalidValues(t *testing.T) {
	for _, content := range []string{
		"Status: plan\nRevision: 1\nRevision: 2\n",
		"Status: plan\nRevision: 9223372036854775808\n",
	} {
		if _, err := DocumentRevision([]byte(content)); err == nil {
			t.Fatalf("DocumentRevision(%q) succeeded, want an error", content)
		}
	}
	if _, err := RewriteStatusAndRevision([]byte("Status: plan\nStatus: review\n"), "progress", 1); err == nil {
		t.Fatal("RewriteStatusAndRevision with duplicate Status succeeded, want an error")
	}
}
