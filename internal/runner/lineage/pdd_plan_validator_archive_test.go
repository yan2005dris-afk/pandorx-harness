package lineage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidatePlan_ArchivedCanonicalPlans(t *testing.T) {
	// Root of repo is 2 levels up from internal/orchestration
	rootRepo := filepath.Join("..", "..")
	archiveDir := filepath.Join(rootRepo, "pdd", "archive")

	entries, err := os.ReadDir(archiveDir)
	if err != nil {
		t.Skipf("cannot read %s: %v", archiveDir, err)
	}

	canonicalCount := 0
	for _, entry := range entries {
		var content []byte
		var planPath string

		if entry.IsDir() {
			planPath = filepath.Join(archiveDir, entry.Name(), "plan.md")
			content, err = os.ReadFile(planPath)
			if err != nil {
				continue
			}
		} else if filepath.Ext(entry.Name()) == ".md" {
			planPath = filepath.Join(archiveDir, entry.Name())
			content, err = os.ReadFile(planPath)
			if err != nil {
				continue
			}
		} else {
			continue
		}

		// Check if this plan was authored with canonical section names
		// If it has all 7 canonical sections, ValidatePlanContent MUST pass.
		s := string(content)
		if hasCanonicalMarkers(s) {
			canonicalCount++
			if err := ValidatePlanContent(content); err != nil {
				t.Errorf("archived canonical plan %s failed validation: %v", planPath, err)
			}
		}
	}

	if canonicalCount == 0 {
		t.Fatal("expected to find at least one canonical plan in pdd/archive")
	}
	t.Logf("validated %d canonical plans from pdd/archive successfully", canonicalCount)
}

func hasCanonicalMarkers(content string) bool {
	required := []string{
		"## 1. Descripción y alcance",
		"## 2. Dependencias previas",
		"## 3. Specs numeradas",
		"## 4. Contrato de entrada",
		"## 5. Contrato de salida",
		"## 6. Seguridad y resiliencia",
		"## 7. Archivos afectados",
	}
	for _, r := range required {
		if !containsLineStartingWith(content, r) {
			return false
		}
	}
	return true
}

func containsLineStartingWith(content, prefix string) bool {
	for _, l := range splitLines(content) {
		if l == prefix || (len(l) > len(prefix) && l[:len(prefix)] == prefix) {
			return true
		}
	}
	return false
}

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			line := s[start:i]
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
			lines = append(lines, line)
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}
