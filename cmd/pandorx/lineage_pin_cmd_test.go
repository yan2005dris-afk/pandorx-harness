package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// TestLineageShowPrintsThePinnedTemplate covers S8: the operator sees which
// template an instance fixed, and a legacy unpinned lineage stays honest.
func TestLineageShowPrintsThePinnedTemplate(t *testing.T) {
	db := filepath.Join(t.TempDir(), "p.db")
	sink, err := orchsqlite.Open(db)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	pinned := orchdomain.NewLineage("pinned123", "flow", "task")
	if _, err := pinned.PinFlow(orchdomain.FlowSpec{Schema: orchdomain.FlowSchemaV1, Version: "1", Name: "flow"}); err != nil {
		t.Fatalf("pin: %v", err)
	}
	plain := orchdomain.NewLineage("plain123", "flow", "task")
	for _, l := range []*orchdomain.Lineage{pinned, plain} {
		if err := sink.Save(context.Background(), l); err != nil {
			t.Fatalf("save: %v", err)
		}
	}
	sink.Close()

	out, err := executeCapability(t, "lineage", "show", "pinned123", "--db", db)
	if err != nil {
		t.Fatalf("show pinned: %v", err)
	}
	pin, _ := pinned.PinnedTemplate()
	for _, want := range []string{"flow_schema: " + pin.Schema, "flow_version: " + pin.Version, "flow_hash: " + pin.Hash} {
		if !strings.Contains(out, want) {
			t.Errorf("lineage show does not print %q:\n%s", want, out)
		}
	}

	out, err = executeCapability(t, "lineage", "show", "plain123", "--db", db)
	if err != nil {
		t.Fatalf("show plain: %v", err)
	}
	if strings.Contains(out, "flow_hash:") {
		t.Errorf("an unpinned lineage printed a pin:\n%s", out)
	}
}
