package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPddDoctorReportsAndFixesColumnStatus(t *testing.T) {
	columns := []string{"plan", "progress", "review", "archive"}
	canonicalStatuses := map[string]string{
		"plan":     "plan",
		"progress": "progress",
		"review":   "review",
		"archive":  "done",
	}
	rootDir := t.TempDir()
	for _, column := range columns {
		status := "wrong"
		if column == "archive" {
			status = "archive"
		}
		writePDDTestFile(t, rootDir, "pdd/"+column+"/"+column+".md", "# "+column+"\nStatus: "+status+"\n\nKeep this text.\n")
	}
	noStatusPath := "pdd/progress/legacy-without-status.md"
	noStatusContent := "# Legacy item\n\nNo Status field here.\n"
	writePDDTestFile(t, rootDir, noStatusPath, noStatusContent)
	initPDDTestRepo(t, rootDir)

	output, err := executePDDTestCommand(t, rootDir, "pdd", "doctor")
	if err == nil {
		t.Fatalf("doctor should report inconsistent statuses (output: %s)", output)
	}
	for _, column := range columns {
		if !strings.Contains(output, "pdd/"+column+"/"+column+".md") {
			t.Errorf("doctor output omitted %s: %s", column, output)
		}
	}
	if strings.Contains(output, noStatusPath) {
		t.Errorf("doctor reported a document without Status: %s", output)
	}

	output, err = executePDDTestCommand(t, rootDir, "pdd", "doctor", "--fix")
	if err == nil {
		t.Fatalf("doctor --fix should preserve the existing findings exit code (output: %s)", output)
	}
	for _, column := range columns {
		path := filepath.Join(rootDir, "pdd", column, column+".md")
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !strings.Contains(string(content), "Status: "+canonicalStatuses[column]+"\n") {
			t.Errorf("doctor --fix did not normalize %s: %s", column, content)
		}
		if !strings.Contains(string(content), "Keep this text.") {
			t.Errorf("doctor --fix changed unrelated content in %s", path)
		}
	}
	legacyContent, err := os.ReadFile(filepath.Join(rootDir, filepath.FromSlash(noStatusPath)))
	if err != nil {
		t.Fatal(err)
	}
	if string(legacyContent) != noStatusContent {
		t.Errorf("doctor --fix changed a document without Status: %s", legacyContent)
	}

	output, err = executePDDTestCommand(t, rootDir, "pdd", "doctor")
	if err != nil {
		t.Fatalf("doctor should have no findings after --fix (output: %s): %v", output, err)
	}
	if !strings.Contains(output, "No stale items found.") {
		t.Fatalf("doctor output = %q, want no findings", output)
	}
}
