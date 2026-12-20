package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestComplexityCmd_CleanCode(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "sample.go")
	content := []byte(`package sample

func Clean(a, b int) int {
	return a + b
}
`)
	if err := os.WriteFile(filePath, content, 0644); err != nil {
		t.Fatalf("failed to write sample file: %v", err)
	}

	cmd := NewReviewCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"complexity", filePath})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("expected clean exit, got error: %v", err)
	}
}

func TestComplexityCmd_BlockingViolations(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "deep.go")
	// Create a deeply nested function that exceeds nesting limit 4
	content := []byte(`package sample

func Deep() {
	if true {
		if true {
			if true {
				if true {
					if true {
						println("too deep")
					}
				}
			}
		}
	}
}
`)
	if err := os.WriteFile(filePath, content, 0644); err != nil {
		t.Fatalf("failed to write deep file: %v", err)
	}

	cmd := NewReviewCmd()
	cmd.SetArgs([]string{"complexity", filePath})

	err := cmd.Execute()
	if err == nil {
		t.Fatalf("expected blocking error on deep nesting, got nil")
	}
}
