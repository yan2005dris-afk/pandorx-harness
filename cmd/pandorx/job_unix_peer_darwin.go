//go:build darwin

package main

import (
	"errors"
	"net"

	"golang.org/x/sys/unix"
)

func jobUnixPeerUID(conn *net.UnixConn) (uint32, error) {
	if conn == nil {
		return 0, errors.New("unix peer connection is nil")
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var uid uint32
	var credentialErr error
	if err := raw.Control(func(fd uintptr) {
		credentials, err := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		if err != nil {
			credentialErr = err
			return
		}
		if credentials == nil {
			credentialErr = errors.New("unix peer credentials are unavailable")
			return
		}
		uid = credentials.Uid
	}); err != nil {
		return 0, err
	}
	if credentialErr != nil {
		return 0, credentialErr
	}
	return uid, nil
}
