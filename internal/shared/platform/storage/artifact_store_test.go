package storage

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func newTestArtifactStore(t *testing.T) *ArtifactStore {
	t.Helper()
	store, err := NewArtifactStore(filepath.Join(t.TempDir(), "store"), "reports")
	if err != nil {
		t.Fatalf("NewArtifactStore: %v", err)
	}
	return store
}

func mustWriteArtifact(t *testing.T, store *ArtifactStore, content string) domain.ArtifactRef {
	t.Helper()
	ref, err := store.Write("text/markdown", []byte(content))
	if err != nil {
		t.Fatalf("Write(%q): %v", content, err)
	}
	return ref
}

func regularFiles(t *testing.T, root string) int {
	t.Helper()
	count := 0
	_ = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			count++
		}
		return nil
	})
	return count
}

func assertNoTemporaryFiles(t *testing.T, root string) {
	t.Helper()
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(entry.Name(), ".tmp-") {
			t.Errorf("leftover temporary file %q", path)
		}
		return nil
	})
}

func TestArtifactStoreIsContentAddressedAndIdempotent(t *testing.T) {
	store := newTestArtifactStore(t)
	first := mustWriteArtifact(t, store, "same bytes")
	second := mustWriteArtifact(t, store, "same bytes")
	other := mustWriteArtifact(t, store, "other bytes")

	if first != second {
		t.Errorf("same content gave different references: %+v vs %+v", first, second)
	}
	if first.Hash == other.Hash {
		t.Error("different content gave the same identity")
	}
	if got := regularFiles(t, store.root); got != 2 {
		t.Errorf("objects on disk = %d, want 2 (one per distinct content)", got)
	}
	content, err := store.Resolve(context.Background(), first)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if string(content) != "same bytes" {
		t.Errorf("content = %q, want %q", content, "same bytes")
	}

	registry := domain.NewArtifactResolverRegistry()
	if err := store.Register(registry); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if content, err := registry.Resolve(context.Background(), first); err != nil || string(content) != "same bytes" {
		t.Errorf("registry content = %q (%v), want %q", content, err, "same bytes")
	}
	if _, err := store.Write("text/markdown", nil); err == nil {
		t.Error("Write accepted empty content")
	}
	if _, err := NewArtifactStore(t.TempDir(), "../escape"); err == nil {
		t.Error("NewArtifactStore accepted an invalid owner")
	}
}

func TestArtifactStoreWritesMinimalPermissions(t *testing.T) {
	store := newTestArtifactStore(t)
	path, err := store.Path(mustWriteArtifact(t, store, "permissions"))
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	file, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat object: %v", err)
	}
	if got := file.Mode().Perm(); got != 0o600 {
		t.Errorf("object mode = %o, want 600", got)
	}
	for _, dir := range []string{store.root, filepath.Join(store.root, artifactObjectDir), filepath.Dir(path)} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat %q: %v", dir, err)
		}
		if got := info.Mode().Perm(); got != 0o700 {
			t.Errorf("directory %q mode = %o, want 700", dir, got)
		}
	}
}

func TestArtifactStoreNeverOverwritesAnExistingObject(t *testing.T) {
	store := newTestArtifactStore(t)
	ref := mustWriteArtifact(t, store, "the real bytes")
	path, err := store.Path(ref)
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	if err := os.WriteFile(path, []byte("tampered"), 0o600); err != nil {
		t.Fatalf("tamper: %v", err)
	}
	if _, err := store.Write("text/markdown", []byte("the real bytes")); !errors.Is(err, domain.ErrArtifactCorrupt) {
		t.Fatalf("Write over a corrupt object = %v, want ErrArtifactCorrupt", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "tampered" {
		t.Errorf("object = %q (%v), want the existing bytes untouched", got, err)
	}
	assertNoTemporaryFiles(t, store.root)
}

func TestArtifactStoreResolveReturnsTypedErrors(t *testing.T) {
	store := newTestArtifactStore(t)
	ctx := context.Background()

	absent, err := domain.NewArtifactRef("reports", "text/markdown", []byte("absent"), time.Unix(1, 0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Resolve(ctx, absent); !errors.Is(err, domain.ErrArtifactNotFound) || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing = %v, want ErrArtifactNotFound wrapping fs.ErrNotExist", err)
	}

	ref := mustWriteArtifact(t, store, "content")
	path, err := store.Path(ref)
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	if err := os.WriteFile(path, []byte("damaged"), 0o600); err != nil {
		t.Fatalf("corrupt: %v", err)
	}
	if _, err := store.Resolve(ctx, ref); !errors.Is(err, domain.ErrArtifactCorrupt) {
		t.Errorf("corrupt = %v, want ErrArtifactCorrupt", err)
	}
	foreign := ref
	foreign.Owner = "lineage"
	if _, err := store.Resolve(ctx, foreign); !errors.Is(err, domain.ErrArtifactOwnerUnknown) {
		t.Errorf("foreign owner = %v, want ErrArtifactOwnerUnknown", err)
	}
}

func TestArtifactStoreRejectsSymlinks(t *testing.T) {
	outside := t.TempDir()
	root := filepath.Join(t.TempDir(), "store")
	store, err := NewArtifactStore(root, "reports")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, artifactObjectDir)); err != nil {
		t.Skipf("the machine does not allow symlinks: %v", err)
	}
	if _, err := store.Write("text/markdown", []byte("content")); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("Write below a symlinked directory = %v, want ErrUnsafePath", err)
	}

	cleanRoot := filepath.Join(t.TempDir(), "store")
	clean, err := NewArtifactStore(cleanRoot, "reports")
	if err != nil {
		t.Fatal(err)
	}
	ref := mustWriteArtifact(t, clean, "inside")
	rel, err := objectRel(ref.Hash)
	if err != nil {
		t.Fatal(err)
	}
	objectPath := filepath.Join(cleanRoot, rel)
	outsideFile := filepath.Join(outside, "secret")
	if err := os.WriteFile(outsideFile, []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(objectPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, objectPath); err != nil {
		t.Fatalf("symlink object: %v", err)
	}
	if _, err := clean.Resolve(context.Background(), ref); !errors.Is(err, ErrUnsafePath) {
		t.Errorf("Resolve through a symlink = %v, want ErrUnsafePath", err)
	}
}

func TestArtifactStoreConcurrentWritersDoNotClobber(t *testing.T) {
	store := newTestArtifactStore(t)
	const writers = 8
	content := []byte("shared bytes")
	refs := make([]domain.ArtifactRef, writers)
	errs := make([]error, writers)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			refs[i], errs[i] = store.Write("text/markdown", content)
		}(i)
	}
	wg.Wait()

	for i := range writers {
		if errs[i] != nil {
			t.Fatalf("writer %d: %v", i, errs[i])
		}
		if refs[i] != refs[0] {
			t.Errorf("writer %d reference = %+v, want %+v", i, refs[i], refs[0])
		}
	}
	if got := regularFiles(t, store.root); got != 1 {
		t.Errorf("objects on disk = %d, want 1", got)
	}
	assertNoTemporaryFiles(t, store.root)
}
