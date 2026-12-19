package main

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

func runArtifactCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newArtifactCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestArtifactPruneCommandProtectsReferencesAndPrunesOrphans(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.NewArtifactStore(orchsqlite.ContextManifestRoot(dbPath), orchsqlite.LineageArtifactOwner)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	referenced, err := store.Write("text/plain", []byte("referenced output"))
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := store.Write("text/plain", []byte("orphan output"))
	if err != nil {
		t.Fatal(err)
	}
	payload := fmt.Sprintf(`{"steps":[{"output_ref":{"schema":%q,"owner":%q,"hash":%q}}]}`,
		sdomain.ArtifactRefSchemaV1, referenced.Owner, referenced.Hash)
	if _, err := db.ExecContext(ctx,
		`INSERT INTO lineages (id, flow_name, task, state, status, created_at, payload) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"lin-cli", "f", "t", "planning", "in_progress", time.Now().UTC(), payload); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PANDORX_DB", dbPath)
	cutoff := time.Now().Add(time.Hour).Format(time.RFC3339)
	args := []string{"prune", "--workspace", t.TempDir(), "--owner", "lineage", "--before", cutoff}

	if text, err := runArtifactCommand(t, args...); err != nil || !strings.Contains(text, "applied=false") ||
		!strings.Contains(text, "would_prune=1") || !strings.Contains(text, "protected=1") {
		t.Fatalf("dry run = %q, %v; want one reported, one protected and nothing applied", text, err)
	}
	if _, err := store.Resolve(ctx, orphan); err != nil {
		t.Fatalf("the dry run deleted the orphan: %v", err)
	}

	apply := append(args, "--apply")
	if text, err := runArtifactCommand(t, apply...); err != nil || !strings.Contains(text, "pruned=1") ||
		!strings.Contains(text, "protected=1") {
		t.Fatalf("apply = %q, %v; want the orphan pruned and the referenced artifact protected", text, err)
	}
	if _, err := store.Resolve(ctx, referenced); err != nil {
		t.Fatalf("a live reference was pruned: %v", err)
	}
	if _, err := store.Resolve(ctx, orphan); err == nil {
		t.Fatal("the orphan artifact was not pruned")
	}
	if text, err := runArtifactCommand(t, "prune", "--workspace", t.TempDir(), "--owner", "context", "--before", cutoff, "--apply"); err == nil ||
		!strings.Contains(text, "retention=durable") {
		t.Fatalf("durable apply = %q, %v; want a retention refusal", text, err)
	}
	if text, err := runArtifactCommand(t, apply...); err != nil || !strings.Contains(text, "scanned=1") {
		t.Fatalf("second apply = %q, %v; want only the referenced object left", text, err)
	}
}
