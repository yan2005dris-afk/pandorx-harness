//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestJobWindowsCursorStorePersistsAtomicCursorAndScopes(t *testing.T) {
	root := t.TempDir()
	store, err := newJobCursorStore(root, filepath.Join(root, "jobs.db"), "job-a", "protocol/1", "job_id")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := newJobCursorStore(root, filepath.Join(root, "jobs.db"), "job-a", "protocol/1", "job_id")
	if err != nil {
		t.Fatal(err)
	}
	other, err := newJobCursorStore(root, filepath.Join(root, "jobs.db"), "job-b", "protocol/1", "job_id")
	if err != nil {
		t.Fatal(err)
	}
	if store.path == other.path {
		t.Fatal("different jobs share a cursor path")
	}
	if cursor, err := reader.load(); err != nil || cursor != 0 {
		t.Fatalf("initial cursor = %d, %v; want 0", cursor, err)
	}

	done := make(chan error, 1)
	go func() {
		for cursor := int64(1); cursor <= 100; cursor++ {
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
			if cursor, err := reader.load(); err != nil || cursor < 0 || cursor > 100 {
				t.Fatalf("cursor during replacement = %d, %v", cursor, err)
			}
		}
	}

finished:
	if err := store.save(3); err != nil {
		t.Fatal(err)
	}
	if cursor, err := reader.load(); err != nil || cursor != 100 {
		t.Fatalf("reloaded cursor = %d, %v; want 100", cursor, err)
	}
	if err := other.save(7); err != nil {
		t.Fatal(err)
	}
	if cursor, err := store.load(); err != nil || cursor != 100 {
		t.Fatalf("cursor after saving another scope = %d, %v; want 100", cursor, err)
	}
	data, err := os.ReadFile(store.path)
	if err != nil || string(data) != "100\n" {
		t.Fatalf("cursor file = %q, %v; want numeric cursor only", data, err)
	}
	assertJobWindowsCursorSecurity(t, filepath.Dir(store.path), true)
	assertJobWindowsCursorSecurity(t, store.path, false)
	entries, err := os.ReadDir(filepath.Dir(store.path))
	wantNames := map[string]bool{filepath.Base(store.path): true, filepath.Base(other.path): true}
	if err != nil || len(entries) != len(wantNames) {
		t.Fatalf("cursor directory entries = %v, %v; want exactly the two scoped cursors", entries, err)
	}
	for _, entry := range entries {
		if !wantNames[entry.Name()] {
			t.Fatalf("unexpected cursor directory entry %q", entry.Name())
		}
		delete(wantNames, entry.Name())
	}
}

func TestJobWindowsCursorStoreRejectsCorruptAndInsecureState(t *testing.T) {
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

	t.Run("unexpected DACL is rejected", func(t *testing.T) {
		root := t.TempDir()
		store, err := newJobCursorStore(root, filepath.Join(root, "jobs.db"), "job", "protocol/1", "job_id")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.save(1); err != nil {
			t.Fatal(err)
		}
		sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;WD)")
		if err != nil {
			t.Fatal(err)
		}
		dacl, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		if err := windows.SetNamedSecurityInfo(store.path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := store.load(); err == nil {
			t.Fatal("cursor with an unexpected DACL was accepted")
		}
	})
}

func TestJobWindowsCursorStoreRejectsReparsePoint(t *testing.T) {
	root := t.TempDir()
	store, err := newJobCursorStore(root, filepath.Join(root, "jobs.db"), "job", "protocol/1", "job_id")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.save(1); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside.cursor")
	if err := os.Rename(store.path, outside); err != nil {
		t.Fatal(err)
	}
	link, err := windows.UTF16PtrFromString(store.path)
	if err != nil {
		t.Fatal(err)
	}
	target, err := windows.UTF16PtrFromString(outside)
	if err != nil {
		t.Fatal(err)
	}
	const allowUnprivilegedSymlink = 0x2
	if err := windows.CreateSymbolicLink(link, target, allowUnprivilegedSymlink); err != nil {
		t.Fatalf("create temporary reparse point: %v", err)
	}
	if _, err := store.load(); err == nil {
		t.Fatal("reparse-point cursor was accepted")
	}
}

func TestJobWindowsCursorSecurityDescriptorRejectsUnexpectedOwnerAndDACL(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	owner := user.User.Sid
	valid, err := newJobCursorSecurityDescriptor(owner, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateJobCursorSecurityDescriptor(valid, owner, false); err != nil {
		t.Fatalf("valid descriptor rejected: %v", err)
	}
	ownerString := owner.String()
	wrongOwner, err := windows.SecurityDescriptorFromString("O:WDD:P(A;;FA;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	if err := validateJobCursorSecurityDescriptor(wrongOwner, owner, false); err == nil {
		t.Fatal("descriptor with an unexpected owner was accepted")
	}
	wrongDACL, err := windows.SecurityDescriptorFromString(fmt.Sprintf("O:%sD:P(A;;FA;;;WD)", ownerString))
	if err != nil {
		t.Fatal(err)
	}
	if err := validateJobCursorSecurityDescriptor(wrongDACL, owner, false); err == nil {
		t.Fatal("descriptor with an unexpected DACL principal was accepted")
	}
}

func assertJobWindowsCursorSecurity(t *testing.T, path string, directory bool) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyCursorPath(path, info, directory, 0); err != nil {
		t.Fatalf("cursor security rejected for %q: %v", path, err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if owner == nil || !owner.Equals(user.User.Sid) {
		t.Fatalf("cursor owner = %v, want current account %v", owner, user.User.Sid)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if dacl == nil || dacl.AceCount != 1 {
		t.Fatalf("cursor DACL ACE count = %v, want exactly one", dacl)
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		t.Fatal(err)
	}
	sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || !sid.Equals(user.User.Sid) {
		t.Fatalf("cursor DACL grants access to unexpected ACE: type=%d sid=%v", ace.Header.AceType, sid)
	}
}
