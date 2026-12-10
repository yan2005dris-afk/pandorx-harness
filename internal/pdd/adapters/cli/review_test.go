package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pddcli "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/cli"
)

func TestReviewValidateCmd_ValidFile(t *testing.T) {
	tmpDir := t.TempDir()
	reviewPath := filepath.Join(tmpDir, "review.md")
	content := `# Review — sample-item

## Dictamen
approved

## Specs
- S1 ✅ — tested

## Verificación observada
- go test ./... → ok
`
	if err := os.WriteFile(reviewPath, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	cmd := pddcli.NewReviewCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"validate", reviewPath})

	err := cmd.Execute()
	if err != nil {
		t.Fatalf("expected command to succeed, got error: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "satisfies canonical PDD review structure") {
		t.Errorf("expected success message in output, got: %q", output)
	}
}

func TestReviewValidateCmd_InvalidFile(t *testing.T) {
	tmpDir := t.TempDir()
	reviewPath := filepath.Join(tmpDir, "review.md")
	content := `# Review — sample-item

## Dictamen
invalid_status

## Specs
- S1 ✅

## Verificación observada
- ok
`
	if err := os.WriteFile(reviewPath, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	cmd := pddcli.NewReviewCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"validate", reviewPath})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected command to fail for invalid dictamen, got nil")
	}
}

func TestReviewValidateCmd_CrossValidation(t *testing.T) {
	tmpDir := t.TempDir()
	planPath := filepath.Join(tmpDir, "plan.md")
	applyPath := filepath.Join(tmpDir, "apply.md")
	reviewPath := filepath.Join(tmpDir, "review.md")

	planContent := `# Plan — Test
## 3. Specs numeradas
- **S1:** spec 1
- **S2:** spec 2
`
	applyContent := `# Apply — Test
### S1
Done.
### S2
Done.
`
	reviewContent := `# Review — Test
## Dictamen
approved

## Specs
- S1 ✅ — done
- S2 ✅ — done

## Verificación observada
- ok
`

	_ = os.WriteFile(planPath, []byte(planContent), 0644)
	_ = os.WriteFile(applyPath, []byte(applyContent), 0644)
	_ = os.WriteFile(reviewPath, []byte(reviewContent), 0644)

	cmd := pddcli.NewReviewCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"validate", reviewPath, "--cross-plan=" + planPath, "--cross-apply=" + applyPath})

	err := cmd.Execute()
	if err != nil {
		t.Fatalf("expected cross validation to succeed, got: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "cross-validation against plan and apply succeeded") {
		t.Errorf("expected cross validation success message, got: %q", output)
	}
}

func TestReviewValidateCmd_CrossValidationFailure(t *testing.T) {
	tmpDir := t.TempDir()
	planPath := filepath.Join(tmpDir, "plan.md")
	reviewPath := filepath.Join(tmpDir, "review.md")

	planContent := `# Plan — Test
## 3. Specs numeradas
- **S1:** spec 1
- **S2:** spec 2
`
	reviewContent := `# Review — Test
## Dictamen
approved

## Specs
- S1 ✅ — done

## Verificación observada
- ok
`

	_ = os.WriteFile(planPath, []byte(planContent), 0644)
	_ = os.WriteFile(reviewPath, []byte(reviewContent), 0644)

	cmd := pddcli.NewReviewCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"validate", reviewPath, "--cross-plan=" + planPath})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected cross validation to fail for missing S2 in review, got nil")
	}
}
