//go:build linux || darwin

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestJobStdioCursorStoreCanonicalizesNonexistentDatabaseThroughSymlink(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.Mkdir(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	aliasDir := filepath.Join(root, "alias")
	if err := os.Symlink(dataDir, aliasDir); err != nil {
		t.Fatal(err)
	}

	const protocol, filter = "pandorx.job-subscription/1", "job_id"
	canonical, err := newJobCursorStore(root, filepath.Join(dataDir, "jobs.db"), "job", protocol, filter)
	if err != nil {
		t.Fatal(err)
	}
	throughAlias, err := newJobCursorStore(root, filepath.Join(aliasDir, "jobs.db"), "job", protocol, filter)
	if err != nil {
		t.Fatal(err)
	}
	if throughAlias.path != canonical.path {
		t.Fatalf("cursor path via symlink = %q, want canonical path %q", throughAlias.path, canonical.path)
	}
	workspaceAlias := filepath.Join(root, "workspace-alias")
	if err := os.Symlink(root, workspaceAlias); err != nil {
		t.Fatal(err)
	}
	throughWorkspaceAlias, err := newJobCursorStore(workspaceAlias, filepath.Join(dataDir, "jobs.db"), "job", protocol, filter)
	if err != nil {
		t.Fatal(err)
	}
	if throughWorkspaceAlias.path != canonical.path {
		t.Fatalf("cursor path via workspace symlink = %q, want canonical path %q", throughWorkspaceAlias.path, canonical.path)
	}
}

func TestJobStdioCursorStoreSavesAtomicallyAndNeverMovesBackward(t *testing.T) {
	root := t.TempDir()
	store, err := newJobCursorStore(root, filepath.Join(root, "jobs.db"), "job", "protocol/1", "job_id")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := newJobCursorStore(root, filepath.Join(root, "jobs.db"), "job", "protocol/1", "job_id")
	if err != nil {
		t.Fatal(err)
	}
	if cursor, err := store.load(); err != nil || cursor != 0 {
		t.Fatalf("initial cursor = %d, %v; want 0", cursor, err)
	}
	if err := store.save(10); err != nil {
		t.Fatal(err)
	}
	if err := store.save(3); err != nil {
		t.Fatal(err)
	}
	if err := store.save(-1); err == nil {
		t.Fatal("negative cursor was accepted")
	}
	if cursor, err := store.load(); err != nil || cursor != 10 {
		t.Fatalf("cursor after backward/negative saves = %d, %v; want 10", cursor, err)
	}

	done := make(chan error, 1)
	go func() {
		for cursor := int64(11); cursor <= 1000; cursor++ {
			if err := store.save(cursor); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			goto finished
		default:
			if cursor, err := reader.load(); err != nil || cursor < 0 || cursor > 1000 {
				t.Fatalf("cursor read during atomic replacements = %d, %v", cursor, err)
			}
		}
	}

finished:
	if cursor, err := reader.load(); err != nil || cursor != 1000 {
		t.Fatalf("final cursor = %d, %v; want 1000", cursor, err)
	}
	data, err := os.ReadFile(store.path)
	if err != nil || string(data) != "1000\n" {
		t.Fatalf("cursor file = %q, %v; want numeric cursor only", data, err)
	}
	dirInfo, err := os.Stat(filepath.Dir(store.path))
	if err != nil || dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("cursor directory mode = %v, %v; want 0700", dirInfo, err)
	}
	fileInfo, err := os.Stat(store.path)
	if err != nil || fileInfo.Mode().Perm() != 0o600 {
		t.Fatalf("cursor file mode = %v, %v; want 0600", fileInfo, err)
	}
	entries, err := os.ReadDir(filepath.Dir(store.path))
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(store.path) {
		t.Fatalf("cursor directory entries = %v, %v; want only durable cursor", entries, err)
	}
}

func TestJobStdioCursorStoreIsolatesSubscriptionScopes(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "jobs.db")
	scopes := [][5]string{
		{root, dbPath, "job-a", "protocol/1", "job_id"},
		{root, dbPath, "job-b", "protocol/1", "job_id"},
		{root, dbPath, "job-a", "protocol/2", "job_id"},
		{root, dbPath, "job-a", "protocol/1", "group_id"},
		{root + "-other", dbPath, "job-a", "protocol/1", "job_id"},
		{root, dbPath + ".other", "job-a", "protocol/1", "job_id"},
	}
	stores := make([]*jobCursorStore, len(scopes))
	for i, scope := range scopes {
		store, err := newJobCursorStore(scope[0], scope[1], scope[2], scope[3], scope[4])
		if err != nil {
			t.Fatal(err)
		}
		stores[i] = store
		if err := store.save(int64(i + 1)); err != nil {
			t.Fatal(err)
		}
	}
	for i, store := range stores {
		for j := 0; j < i; j++ {
			if store.path == stores[j].path {
				t.Fatalf("scope %d shares cursor path with scope %d", i, j)
			}
		}
		if cursor, err := store.load(); err != nil || cursor != int64(i+1) {
			t.Fatalf("scope %d cursor = %d, %v; want %d", i, cursor, err, i+1)
		}
	}
}

func TestJobStdioCursorStoreRejectsCorruptAndInsecureState(t *testing.T) {
	t.Run("corrupt cursor is not treated as empty", func(t *testing.T) {
		root := t.TempDir()
		store, err := newJobCursorStore(root, filepath.Join(root, "jobs.db"), "job", "protocol/1", "job_id")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.save(7); err != nil {
			t.Fatal(err)
		}
		for _, data := range []string{"", "payload", "-1\n", "07\n", "8"} {
			if err := os.WriteFile(store.path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if cursor, err := store.load(); err == nil {
				t.Errorf("corrupt cursor %q loaded as %d without error", data, cursor)
			}
			if err := store.save(8); err == nil {
				t.Errorf("save overwrote corrupt cursor %q", data)
			}
		}
	})

	t.Run("file permissions and symlinks", func(t *testing.T) {
		root := t.TempDir()
		store, err := newJobCursorStore(root, filepath.Join(root, "jobs.db"), "job", "protocol/1", "job_id")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.save(1); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(store.path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := store.load(); err == nil {
			t.Fatal("world-readable cursor file was accepted")
		}
		if err := os.Chmod(store.path, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Dir(store.path), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := store.load(); err == nil {
			t.Fatal("insecure cursor directory was accepted")
		}
		if err := os.Chmod(filepath.Dir(store.path), 0o700); err != nil {
			t.Fatal(err)
		}

		outside := filepath.Join(root, "outside.cursor")
		if err := os.Rename(store.path, outside); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, store.path); err != nil {
			t.Fatal(err)
		}
		if _, err := store.load(); err == nil {
			t.Fatal("symlink cursor file was accepted")
		}
	})

	t.Run("directory symlink", func(t *testing.T) {
		root := t.TempDir()
		store, err := newJobCursorStore(root, filepath.Join(root, "jobs.db"), "job", "protocol/1", "job_id")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.save(1); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(store.path)
		backup := filepath.Join(root, "saved-cursors")
		if err := os.Rename(dir, backup); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(backup, dir); err != nil {
			t.Fatal(err)
		}
		if _, err := store.load(); err == nil {
			t.Fatal("symlink cursor directory was accepted")
		}
		if err := os.Remove(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(backup, dir); err != nil {
			t.Fatal(err)
		}
	})
}
