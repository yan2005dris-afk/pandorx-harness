package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func TestBoltSinkStoresContextManifestsNextToTheDatabase(t *testing.T) {
	dir := t.TempDir()
	sink, err := orchsqlite.Open(filepath.Join(dir, "pandorx.db"))
	if err != nil {
		t.Fatalf("open sink: %v", err)
	}
	t.Cleanup(func() { _ = sink.Close() })
	ctx := context.Background()

	pkg := &run_flow.ContextPackage{
		Schema: run_flow.ContextPackageSchema, PackageID: "pkg_fixture",
		PromptHash: run_flow.HashPrompt("the prompt"), PromptBytes: len("the prompt"),
	}
	first, err := sink.SaveContextManifest(ctx, pkg)
	if err != nil {
		t.Fatalf("save manifest: %v", err)
	}

	registry := sdomain.NewArtifactResolverRegistry()
	if err := registry.Register(run_flow.ContextManifestOwner, sink); err != nil {
		t.Fatalf("register owner: %v", err)
	}
	step := &orchestration.StepRecord{StepID: "s_manifest", PackageID: pkg.PackageID, PromptHash: pkg.PromptHash, PackageRef: &first}
	got, err := run_flow.ContextManifestOf(ctx, registry, step)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if got.PackageID != pkg.PackageID || got.PromptHash != pkg.PromptHash {
		t.Errorf("read %s/%s, want %s/%s", got.PackageID, got.PromptHash, pkg.PackageID, pkg.PromptHash)
	}
}
