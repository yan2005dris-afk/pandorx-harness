package delegation

import (
	"os"
	"testing"
)

func TestDelegateMaterializerStoresContentAddressed(t *testing.T) {
	materializer := DelegateMaterializerFactoryFS{}.New(t.TempDir())
	first, err := materializer.Materialize("step-1", "the work")
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	if second, err := materializer.Materialize("step-2", "the work"); err != nil || second != first {
		t.Errorf("same content = %q (%v), want %q", second, err, first)
	}
	if other, err := materializer.Materialize("step-3", "other work"); err != nil || other == first {
		t.Errorf("different content = %q (%v), want a new object", other, err)
	}
	content, err := os.ReadFile(first)
	if err != nil || string(content) != "the work" {
		t.Errorf("content = %q (%v), want %q", content, err, "the work")
	}
	if info, err := os.Stat(first); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v (%v), want 600", info.Mode().Perm(), err)
	}
	ticket, err := materializer.MaterializeTicket("T-1", "ticket body")
	if err != nil {
		t.Fatalf("MaterializeTicket: %v", err)
	}
	if content, err := os.ReadFile(ticket); err != nil || string(content) != "ticket body" {
		t.Errorf("ticket = %q (%v), want %q", content, err, "ticket body")
	}
}
