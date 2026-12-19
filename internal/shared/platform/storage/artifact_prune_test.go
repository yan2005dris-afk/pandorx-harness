package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// ageObject moves one stored object before a cutoff.
func ageObject(t *testing.T, store *ArtifactStore, hash string, at time.Time) {
	t.Helper()
	rel, err := objectRel(hash)
	if err != nil {
		t.Fatalf("objectRel(%q): %v", hash, err)
	}
	if err := os.Chtimes(filepath.Join(store.root, rel), at, at); err != nil {
		t.Fatalf("age %q: %v", hash, err)
	}
}

func pruneOptions(cutoff time.Time, class domain.ArtifactRetention) PruneOptions {
	return PruneOptions{Before: cutoff, Retention: class}
}

func TestArtifactPruneDryRunThenApplyHonorsCutoff(t *testing.T) {
	store := newTestArtifactStore(t)
	ctx := context.Background()
	old := mustWriteArtifact(t, store, "old")
	recent := mustWriteArtifact(t, store, "recent")
	ageObject(t, store, old.Hash, time.Now().Add(-48*time.Hour))
	cutoff := time.Now().Add(-24 * time.Hour)

	dry, err := store.Prune(pruneOptions(cutoff, domain.ArtifactRetentionPrunable))
	if err != nil || dry.WouldPrune != 1 || dry.Pruned != 0 {
		t.Fatalf("dry run = %+v, %v; want one would-prune and no deletion", dry, err)
	}
	if _, err := store.Resolve(ctx, old); err != nil {
		t.Fatalf("the dry run deleted content: %v", err)
	}

	opts := pruneOptions(cutoff, domain.ArtifactRetentionPrunable)
	opts.Apply = true
	applied, err := store.Prune(opts)
	if err != nil || applied.Pruned != 1 || applied.Scanned != 2 {
		t.Fatalf("apply = %+v, %v; want exactly the old object pruned", applied, err)
	}
	if _, err := store.Resolve(ctx, old); !errors.Is(err, domain.ErrArtifactNotFound) {
		t.Fatalf("old object = %v, want ErrArtifactNotFound", err)
	}
	if _, err := store.Resolve(ctx, recent); err != nil {
		t.Fatalf("recent object was pruned: %v", err)
	}
}

func TestArtifactPruneProtectsReferencesAndRetention(t *testing.T) {
	store := newTestArtifactStore(t)
	ctx := context.Background()
	ref := mustWriteArtifact(t, store, "referenced")
	ageObject(t, store, ref.Hash, time.Now().Add(-48*time.Hour))
	references := map[string][]domain.ArtifactReference{
		ref.Hash: {{Owner: "lineage", Hash: ref.Hash, Source: "step_records/s1.output_ref"}},
	}

	opts := pruneOptions(time.Now().Add(-24*time.Hour), domain.ArtifactRetentionPrunable)
	opts.Apply, opts.References = true, references
	if report, err := store.Prune(opts); err != nil || report.Protected != 1 || report.Pruned != 0 {
		t.Fatalf("protected = %+v, %v; want the referenced object protected", report, err)
	}
	if _, err := store.Resolve(ctx, ref); err != nil {
		t.Fatalf("a live reference was pruned: %v", err)
	}

	// A durable store keeps even unreferenced content until it is forced.
	durable := pruneOptions(time.Now().Add(-24*time.Hour), domain.ArtifactRetentionDurable)
	durable.Apply, durable.References = true, references
	if report, err := store.Prune(durable); !errors.Is(err, domain.ErrArtifactRetentionRefused) || report.Pruned != 0 {
		t.Fatalf("durable = %+v, %v; want retention refused and nothing pruned", report, err)
	}
	durable.Force = true
	if report, err := store.Prune(durable); err != nil || report.Pruned != 1 || len(report.BrokenReferences) != 1 ||
		report.BrokenReferences[0].Source != "step_records/s1.output_ref" {
		t.Fatalf("forced = %+v, %v; want the broken reference reported", report, err)
	}
	if _, err := store.Resolve(ctx, ref); !errors.Is(err, domain.ErrArtifactNotFound) {
		t.Fatalf("forced object = %v, want ErrArtifactNotFound", err)
	}

	// A second prune (even one racing another) is empty and succeeds: a
	// missing object is already the wanted state.
	if report, err := store.Prune(opts); err != nil || report.Scanned != 0 || report.Pruned != 0 {
		t.Fatalf("second prune = %+v, %v; want an empty idempotent run", report, err)
	}
}
