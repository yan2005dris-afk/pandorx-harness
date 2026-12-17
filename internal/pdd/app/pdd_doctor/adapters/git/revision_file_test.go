package git

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

func TestUpdateRevisionFileCAS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo.md")
	if err := os.WriteFile(path, []byte("# Demo\nStatus: plan\nRevision: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	expected := int64(2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, errs[i] = UpdateRevisionFile(path, &expected, "progress")
		}(i)
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("writers = %v, want one win and one conflict", errs)
	}
	for _, err := range errs {
		if err != nil && !errors.Is(err, pdddomain.ErrRevisionConflict) {
			t.Fatalf("conflict = %v, want ErrRevisionConflict", err)
		}
	}
	if content, _ := os.ReadFile(path); string(content) != "# Demo\nStatus: progress\nRevision: 3\n" {
		t.Fatalf("document = %q, want the single winning revision", content)
	}
}
