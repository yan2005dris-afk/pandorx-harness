package pdd_doctor

import (
	"fmt"
	"testing"
)

func TestDoctorService_BoundedScan(t *testing.T) {
	t.Run("items beyond the per-directory limit are skipped and reported", func(t *testing.T) {
		extra := 3
		var active []string
		files := map[string][]byte{}
		for i := 0; i < MaxItemsPerDir+extra; i++ {
			p := fmt.Sprintf("pdd/active/item-%04d.md", i)
			active = append(active, p)
			files[p] = []byte("status: in_progress\n")
		}
		svc := NewDoctorService(&fakeReader{activeItems: active, files: files})

		findings, err := svc.Run()
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(findings) != 0 {
			t.Fatalf("Run() got %d findings, want 0", len(findings))
		}
		if got := len(svc.Skipped()); got != extra {
			t.Fatalf("Skipped() = %d entries, want %d", got, extra)
		}
	})

	t.Run("unreadable files are reported as skipped instead of silently ignored", func(t *testing.T) {
		svc := NewDoctorService(&fakeReader{
			activeItems: []string{"pdd/active/ghost.md"},
			files:       map[string][]byte{}, // ReadFile fails for every path
		})

		if _, err := svc.Run(); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		skipped := svc.Skipped()
		if len(skipped) == 0 {
			t.Fatal("Skipped() is empty, want the unreadable path to be reported")
		}
		if skipped[0] != "pdd/active/ghost.md" {
			t.Errorf("Skipped()[0] = %q, want pdd/active/ghost.md", skipped[0])
		}
	})

	t.Run("a second Run does not accumulate skipped entries", func(t *testing.T) {
		svc := NewDoctorService(&fakeReader{
			activeItems: []string{"pdd/active/ghost.md"},
			files:       map[string][]byte{},
		})
		_, _ = svc.Run()
		_, _ = svc.Run()
		if got := len(svc.Skipped()); got != 1 {
			t.Errorf("Skipped() = %d entries after two runs, want 1", got)
		}
	})
}
