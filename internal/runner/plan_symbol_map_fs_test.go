package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanSymbolMapReadsWorkItemFormats(t *testing.T) {
	for _, test := range []struct {
		path string
		slug string
	}{
		{path: "pdd/active/example/plan.md", slug: "example"},
		{path: "pdd/progress/42-example.md", slug: "42-example"},
	} {
		t.Run(test.path, func(t *testing.T) {
			workspace := t.TempDir()
			plan := filepath.Join(workspace, test.path)
			if err := os.MkdirAll(filepath.Dir(plan), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(plan, []byte("## 7. Archivos afectados\n- sample.go\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(workspace, "sample.go"), []byte("package sample\nfunc ObservedSymbol() {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := (PlanSymbolMapFS{}).Resolve(t.Context(), workspace, test.slug); !strings.Contains(got, "ObservedSymbol") {
				t.Fatalf("plan %q (slug %q): symbol map = %q", test.path, test.slug, got)
			}
		})
	}
}
