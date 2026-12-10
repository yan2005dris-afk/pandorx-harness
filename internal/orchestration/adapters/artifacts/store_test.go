package artifacts

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/report"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func TestSaveArtifactWritesTheFileOfTheStage(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)

	artifact := orchestration.Artifact{
		WorkItem: "Add a /ping endpoint",
		Stage:    orchestration.ArtifactStagePlan,
		Title:    "claude-flow",
		Body:     "the plan of the work",
	}
	path, err := store.SaveArtifact(context.Background(), artifact)
	if err != nil {
		t.Fatalf("SaveArtifact: %v", err)
	}

	want := filepath.Join(root, "active", "add-a-ping-endpoint", "plan.md")
	if path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(data) != report.Render(artifact) {
		t.Fatalf("the file is not the rendered artifact:\n%s", data)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %v, want 0644", info.Mode().Perm())
	}
}

func TestSaveArtifactRefusesAnInvalidArtifact(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)

	_, err := store.SaveArtifact(context.Background(), orchestration.Artifact{
		WorkItem: "Add a /ping endpoint",
		Stage:    orchestration.ArtifactStagePlan,
		Title:    "",
		Body:     "the plan of the work",
	})
	if err == nil {
		t.Fatal("expected the artifact to be rejected")
	}
	if !strings.Contains(err.Error(), "title is required") {
		t.Fatalf("error %q does not name the missing title", err.Error())
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read %s: %v", root, err)
	}
	if len(entries) != 0 {
		t.Fatalf("the tree holds %d entries, want none", len(entries))
	}
}

func TestListArtifactsFindsEveryStageOfTheTree(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)

	for _, stage := range []orchestration.ArtifactStage{
		orchestration.ArtifactStagePlan,
		orchestration.ArtifactStageApply,
	} {
		if _, err := store.SaveArtifact(context.Background(), orchestration.Artifact{
			WorkItem: "Add a /ping endpoint",
			Stage:    stage,
			Title:    "claude-flow",
			Body:     "the content of the stage",
		}); err != nil {
			t.Fatalf("SaveArtifact(%s): %v", stage, err)
		}
	}

	refs, err := store.ListArtifacts(context.Background())
	if err != nil {
		t.Fatalf("ListArtifacts: %v", err)
	}
	if len(refs) != 2 {
		t.Fatalf("the tree holds %d artifacts, want 2", len(refs))
	}
	if refs[0].Stage != orchestration.ArtifactStagePlan || refs[1].Stage != orchestration.ArtifactStageApply {
		t.Fatalf("stages = %q, %q", refs[0].Stage, refs[1].Stage)
	}
	for _, ref := range refs {
		if ref.Slug != "add-a-ping-endpoint" {
			t.Fatalf("slug = %q", ref.Slug)
		}
		if ref.WorkItem != "Add a /ping endpoint" {
			t.Fatalf("work item = %q, want the name read back from the document", ref.WorkItem)
		}
		if ref.UpdatedAt.IsZero() {
			t.Fatalf("the artifact %s has no moment of the write", ref.Path)
		}
		if _, err := os.Stat(ref.Path); err != nil {
			t.Fatalf("stat %s: %v", ref.Path, err)
		}
	}
}

func TestListArtifactsOnATreeThatDoesNotExist(t *testing.T) {
	root := t.TempDir()
	store := NewStore(filepath.Join(root, "pdd"))

	refs, err := store.ListArtifacts(context.Background())
	if err != nil {
		t.Fatalf("ListArtifacts: %v", err)
	}
	if len(refs) != 0 {
		t.Fatalf("the tree holds %d artifacts, want none", len(refs))
	}
}

func TestASecondStageAppearsInTheListing(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)

	for _, stage := range []orchestration.ArtifactStage{
		orchestration.ArtifactStagePlan,
		orchestration.ArtifactStageApply,
	} {
		if _, err := store.SaveArtifact(context.Background(), orchestration.Artifact{
			WorkItem: "Add a /ping endpoint",
			Stage:    stage,
			Title:    "claude-flow",
			Body:     "the content of the stage",
		}); err != nil {
			t.Fatalf("SaveArtifact(%s): %v", stage, err)
		}
	}

	refs, err := store.ListArtifacts(context.Background())
	if err != nil {
		t.Fatalf("ListArtifacts: %v", err)
	}
	if len(entriesOf(refs)) != 1 || len(entriesOf(refs)[0].Stages) != 2 {
		t.Fatalf("the tree does not carry both stages: %+v", refs)
	}
	if _, err := os.Stat(filepath.Join(root, "board.md")); !os.IsNotExist(err) {
		t.Fatalf("the store must not write board.md, stat err = %v", err)
	}
}

func TestDefaultRootPrefersPddAndFallsBackToLegacy(t *testing.T) {
	t.Run("the empty workspace resolves to pdd", func(t *testing.T) {
		if got, want := DefaultRoot(""), PddDirName; got != want {
			t.Fatalf("DefaultRoot = %q, want %q", got, want)
		}
	})

	t.Run("a fresh workspace resolves to pdd", func(t *testing.T) {
		workspace := t.TempDir()
		if got, want := DefaultRoot(workspace), filepath.Join(workspace, PddDirName); got != want {
			t.Fatalf("DefaultRoot = %q, want %q", got, want)
		}
	})

	t.Run("a workspace with only the legacy tree keeps reading it", func(t *testing.T) {
		workspace := t.TempDir()
		if err := os.Mkdir(filepath.Join(workspace, LegacyDirName), dirMode); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if got, want := DefaultRoot(workspace), filepath.Join(workspace, LegacyDirName); got != want {
			t.Fatalf("DefaultRoot = %q, want %q", got, want)
		}
	})

	t.Run("pdd wins when both trees exist", func(t *testing.T) {
		workspace := t.TempDir()
		for _, name := range []string{PddDirName, LegacyDirName} {
			if err := os.Mkdir(filepath.Join(workspace, name), dirMode); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
		}
		if got, want := DefaultRoot(workspace), filepath.Join(workspace, PddDirName); got != want {
			t.Fatalf("DefaultRoot = %q, want %q", got, want)
		}
	})
}

// entriesOf folds the artifacts of the tree into one entry per work item,
// the way the use case does before it writes the board.
func entriesOf(refs []orchestration.ArtifactRef) []orchestration.BoardEntry {
	var out []orchestration.BoardEntry
	for _, ref := range refs {
		found := false
		for i := range out {
			if out[i].Slug == ref.Slug {
				out[i].Stages = append(out[i].Stages, ref.Stage)
				found = true
				break
			}
		}
		if !found {
			out = append(out, orchestration.BoardEntry{
				WorkItem: ref.WorkItem,
				Slug:     ref.Slug,
				Stages:   []orchestration.ArtifactStage{ref.Stage},
			})
		}
	}
	return out
}

func TestStoreSaveTaskCreatesFileAndPreservesExisting(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)

	// WU1: primera llamada crea el archivo y el directorio tasks/
	content := "# Tarea — add a ping endpoint\n\nObjective: add a ping endpoint\n"
	path, err := store.SaveTask(context.Background(), "add-a-ping-endpoint", content)
	if err != nil {
		t.Fatalf("SaveTask: %v", err)
	}
	want := filepath.Join(root, "tasks", "add-a-ping-endpoint.md")
	if path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}
	data, err := os.ReadFile(want)
	if err != nil {
		t.Fatalf("read %s: %v", want, err)
	}
	if string(data) != content {
		t.Fatalf("the file does not carry the content:\n%s", data)
	}
	info, err := os.Stat(want)
	if err != nil {
		t.Fatalf("stat %s: %v", want, err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %v, want 0644", info.Mode().Perm())
	}

	// Segunda llamada con contenido distinto NO debe sobreescribir
	path2, err := store.SaveTask(context.Background(), "add-a-ping-endpoint", "different content")
	if err != nil {
		t.Fatalf("SaveTask (second call): %v", err)
	}
	if path2 != want {
		t.Fatalf("second path = %q, want %q", path2, want)
	}
	data2, err := os.ReadFile(want)
	if err != nil {
		t.Fatalf("read %s after second call: %v", want, err)
	}
	if string(data2) != content {
		t.Fatalf("the existing file was overwritten:\n%s", data2)
	}
}

func TestAddArchiveWorkItemMovesFromActiveToArchive(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)

	if _, err := store.SaveArtifact(context.Background(), orchestration.Artifact{
		WorkItem: "Add a /ping endpoint",
		Stage:    orchestration.ArtifactStagePlan,
		Title:    "claude-flow",
		Body:     "the plan of the work",
	}); err != nil {
		t.Fatalf("SaveArtifact: %v", err)
	}

	if err := store.AddArchiveWorkItem(context.Background(), "add-a-ping-endpoint"); err != nil {
		t.Fatalf("AddArchiveWorkItem: %v", err)
	}

	activePath := filepath.Join(root, ActiveDirName, "add-a-ping-endpoint", "plan.md")
	if _, err := os.Stat(activePath); !os.IsNotExist(err) {
		t.Fatalf("expected active path %s to be removed, err = %v", activePath, err)
	}

	archivePath := filepath.Join(root, ArchiveDirName, "add-a-ping-endpoint", "plan.md")
	if _, err := os.Stat(archivePath); err != nil {
		t.Fatalf("expected archive path %s to exist: %v", archivePath, err)
	}

	refs, err := store.ListArtifacts(context.Background())
	if err != nil {
		t.Fatalf("ListArtifacts: %v", err)
	}
	if len(refs) != 0 {
		t.Fatalf("expected ListArtifacts to ignore archived items, got %d", len(refs))
	}
}
