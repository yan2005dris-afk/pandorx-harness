package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewCmd_Integration(t *testing.T) {
	tmpDir := t.TempDir()
	reviewPath := filepath.Join(tmpDir, "review.md")
	content := `# Review — integration-test

## Dictamen
approved

## Specs
- S1 ✅ — validated

## Verificación observada
- go test ./... → ok
`
	if err := os.WriteFile(reviewPath, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write review: %v", err)
	}

	cmd := newRootCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"review", "validate", reviewPath})

	err := cmd.Execute()
	if err != nil {
		t.Fatalf("expected review validate command to succeed in root CLI, got: %v", err)
	}

	if !strings.Contains(buf.String(), "satisfies canonical PDD review structure") {
		t.Errorf("unexpected output from root CLI: %s", buf.String())
	}
}
