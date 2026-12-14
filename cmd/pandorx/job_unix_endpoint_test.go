//go:build linux || darwin

package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestJobUnixEndpointRestrictsSocketAndAuthenticatesPeer(t *testing.T) {
	path := tempJobUnixSocketPath(t)
	endpoint, err := listenJobUnixEndpoint(path)
	if err != nil {
		t.Fatal(err)
	}
	defer endpoint.Close()

	dirInfo, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0700 {
		t.Fatalf("socket directory mode = %v, want 0700", dirInfo.Mode())
	}
	if uid, err := unixFileUID(dirInfo); err != nil || uid != uint32(os.Getuid()) {
		t.Fatalf("socket directory owner uid = %d, err = %v; want %d", uid, err, os.Getuid())
	}
	if err := verifyJobUnixDirectory(filepath.Dir(path), uint32(os.Getuid())+1); err == nil {
		t.Fatal("socket directory owner mismatch was accepted")
	}

	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0600 {
		t.Fatalf("socket mode = %v, want socket 0600", info.Mode())
	}
	if uid, err := unixFileUID(info); err != nil || uid != uint32(os.Getuid()) {
		t.Fatalf("socket owner uid = %d, err = %v; want %d", uid, err, os.Getuid())
	}

	client, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	peer, err := endpoint.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()

	uid := uint32(os.Getuid())
	if err := verifyJobUnixPeer(peer, uid); err != nil {
		t.Fatalf("authorized peer rejected: %v", err)
	}
	otherUID := uid + 1
	if otherUID == 0 {
		otherUID = uid - 1
	}
	if err := verifyJobUnixPeer(peer, otherUID); err == nil {
		t.Fatalf("peer uid %d accepted when expecting %d", uid, otherUID)
	}
	if err := verifyJobUnixPeer(nil, uid); err == nil {
		t.Fatal("nil peer was accepted")
	}
}

func TestListenJobUnixEndpointRejectsOccupiedSocket(t *testing.T) {
	path := tempJobUnixSocketPath(t)
	endpoint, err := listenJobUnixEndpoint(path)
	if err != nil {
		t.Fatal(err)
	}
	defer endpoint.Close()

	if _, err := listenJobUnixEndpoint(path); err == nil {
		t.Fatal("existing listener was accepted")
	}
}

func TestListenJobUnixEndpointReplacesStaleSocket(t *testing.T) {
	path := tempJobUnixSocketPath(t)
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	if err := stale.Close(); err != nil {
		t.Fatal(err)
	}

	endpoint, err := listenJobUnixEndpoint(path)
	if err != nil {
		t.Fatalf("listen with stale socket: %v", err)
	}
	if err := endpoint.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("socket remains after close, lstat err = %v", err)
	}
}

func TestListenJobUnixEndpointRejectsSymlinkAndArbitraryFile(t *testing.T) {
	dir := filepath.Dir(tempJobUnixSocketPath(t))
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "job.sock")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := listenJobUnixEndpoint(path); err == nil {
		t.Fatal("socket symlink was accepted")
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "preserve" {
		t.Fatalf("symlink target changed: data = %q, err = %v", data, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := listenJobUnixEndpoint(path); err == nil {
		t.Fatal("regular file at socket path was accepted")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
		t.Fatalf("arbitrary file changed: data = %q, err = %v", data, err)
	}
}

func TestListenJobUnixEndpointRejectsSymlinkAndUnsafeDirectory(t *testing.T) {
	targetDir := t.TempDir()
	linkDir := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(targetDir, linkDir); err != nil {
		t.Fatal(err)
	}
	if _, err := listenJobUnixEndpoint(filepath.Join(linkDir, "job.sock")); err == nil {
		t.Fatal("symlink parent directory was accepted")
	}
	if _, err := listenJobUnixEndpoint(filepath.Join(linkDir, "new", "job.sock")); err == nil {
		t.Fatal("missing directory through symlink parent was accepted")
	}
	if _, err := os.Lstat(filepath.Join(targetDir, "new")); !os.IsNotExist(err) {
		t.Fatalf("symlink target was mutated, lstat err = %v", err)
	}

	unsafeDir := t.TempDir()
	if err := os.Chmod(unsafeDir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := listenJobUnixEndpoint(filepath.Join(unsafeDir, "job.sock")); err == nil {
		t.Fatal("directory with broad permissions was accepted")
	}
}

func TestJobUnixEndpointClosePreservesReplacement(t *testing.T) {
	path := tempJobUnixSocketPath(t)
	endpoint, err := listenJobUnixEndpoint(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := endpoint.Close(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "replacement" {
		t.Fatalf("replacement was removed: data = %q, err = %v", data, err)
	}
}

func tempJobUnixSocketPath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if len(filepath.Join(dir, "s")) >= 90 {
		// Keep test sockets below the platform sockaddr path limit.
		var err error
		dir, err = os.MkdirTemp("/tmp", "a28-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "s")
}
