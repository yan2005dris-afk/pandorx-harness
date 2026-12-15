//go:build linux || darwin

package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

type jobUnixEndpoint struct {
	listener  *net.UnixListener
	path      string
	ownerUID  uint32
	socket    os.FileInfo
	closeOnce sync.Once
	closeErr  error
}

// listenJobUnixEndpoint requires an existing private parent and never creates path components.
func listenJobUnixEndpoint(path string) (*jobUnixEndpoint, error) {
	if path == "" {
		return nil, errors.New("unix socket path is empty")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve unix socket path: %w", err)
	}
	path = filepath.Clean(path)
	uid := uint32(os.Getuid())
	dir := filepath.Dir(path)
	if err := verifyJobUnixDirectory(dir, uid); err != nil {
		return nil, err
	}
	if err := removeStaleJobUnixSocket(path, uid); err != nil {
		return nil, err
	}

	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("listen on unix socket: %w", err)
	}
	listener.SetUnlinkOnClose(false)
	endpoint := &jobUnixEndpoint{listener: listener, path: path, ownerUID: uid}
	if err := endpoint.secureSocket(); err != nil {
		_ = endpoint.Close()
		return nil, err
	}
	return endpoint, nil
}

func verifyJobUnixDirectory(path string, uid uint32) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect unix socket directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("unix socket parent is not a real directory")
	}
	if info.Mode().Perm() != 0700 {
		return fmt.Errorf("unix socket parent must have mode 0700, got %04o", info.Mode().Perm())
	}
	owner, err := unixFileUID(info)
	if err != nil {
		return err
	}
	if owner != uid {
		return fmt.Errorf("unix socket parent is owned by uid %d, want %d", owner, uid)
	}
	return nil
}

func removeStaleJobUnixSocket(path string, uid uint32) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect existing unix socket: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeSocket == 0 {
		return errors.New("unix socket path is occupied by a non-socket")
	}
	owner, err := unixFileUID(info)
	if err != nil {
		return err
	}
	if owner != uid {
		return fmt.Errorf("existing unix socket is owned by uid %d, want %d", owner, uid)
	}

	conn, dialErr := net.DialTimeout("unix", path, 100*time.Millisecond)
	if dialErr == nil {
		_ = conn.Close()
		return errors.New("unix socket is already accepting connections")
	}
	if errors.Is(dialErr, syscall.ENOENT) {
		return nil
	}
	if !errors.Is(dialErr, syscall.ECONNREFUSED) {
		return fmt.Errorf("could not verify existing unix socket is stale: %w", dialErr)
	}

	current, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("recheck stale unix socket: %w", err)
	}
	if !os.SameFile(info, current) || current.Mode()&os.ModeSocket == 0 {
		return errors.New("unix socket changed during stale check")
	}
	owner, err = unixFileUID(current)
	if err != nil {
		return err
	}
	if owner != uid {
		return fmt.Errorf("stale unix socket is owned by uid %d, want %d", owner, uid)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove stale unix socket: %w", err)
	}
	return nil
}

func (e *jobUnixEndpoint) secureSocket() error {
	info, err := os.Lstat(e.path)
	if err != nil {
		return fmt.Errorf("inspect created unix socket: %w", err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return errors.New("created unix endpoint is not a socket")
	}
	e.socket = info
	owner, err := unixFileUID(info)
	if err != nil {
		return err
	}
	if owner != e.ownerUID {
		return fmt.Errorf("created unix socket is owned by uid %d, want %d", owner, e.ownerUID)
	}
	if err := os.Chmod(e.path, 0600); err != nil {
		return fmt.Errorf("restrict unix socket permissions: %w", err)
	}
	info, err = os.Lstat(e.path)
	if err != nil {
		return fmt.Errorf("verify unix socket permissions: %w", err)
	}
	if !os.SameFile(e.socket, info) || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0600 {
		return errors.New("unix socket changed while setting permissions")
	}
	e.socket = info
	return nil
}

// AcceptUnix returns connections only after checking the peer's OS UID.
func (e *jobUnixEndpoint) AcceptUnix() (*net.UnixConn, error) {
	if e == nil || e.listener == nil {
		return nil, errors.New("unix endpoint is not listening")
	}
	conn, err := e.listener.AcceptUnix()
	if err != nil {
		return nil, err
	}
	if err := verifyJobUnixPeer(conn, e.ownerUID); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func (e *jobUnixEndpoint) Accept() (net.Conn, error) {
	return e.AcceptUnix()
}

func (e *jobUnixEndpoint) Addr() net.Addr {
	if e == nil || e.listener == nil {
		return nil
	}
	return e.listener.Addr()
}

func (e *jobUnixEndpoint) Close() error {
	if e == nil {
		return nil
	}
	e.closeOnce.Do(func() {
		var listenerErr error
		if e.listener != nil {
			listenerErr = e.listener.Close()
		}
		var removeErr error
		if e.socket != nil {
			info, err := os.Lstat(e.path)
			if err != nil && !os.IsNotExist(err) {
				removeErr = err
			} else if err == nil && os.SameFile(e.socket, info) && info.Mode()&os.ModeSocket != 0 {
				owner, ownerErr := unixFileUID(info)
				if ownerErr != nil {
					removeErr = ownerErr
				} else if owner == e.ownerUID {
					removeErr = os.Remove(e.path)
				} else {
					removeErr = fmt.Errorf("refusing to remove unix socket owned by uid %d", owner)
				}
			}
		}
		e.closeErr = errors.Join(listenerErr, removeErr)
	})
	return e.closeErr
}

func unixFileUID(info os.FileInfo) (uint32, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		return 0, errors.New("unix file owner is unavailable")
	}
	return stat.Uid, nil
}

func verifyJobUnixPeer(conn *net.UnixConn, expectedUID uint32) error {
	if conn == nil {
		return errors.New("unix peer connection is nil")
	}
	uid, err := jobUnixPeerUID(conn)
	if err != nil {
		return fmt.Errorf("read unix peer credentials: %w", err)
	}
	if uid != expectedUID {
		return fmt.Errorf("unauthorized unix peer uid %d, want %d", uid, expectedUID)
	}
	return nil
}
