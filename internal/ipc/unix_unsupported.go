//go:build !linux && !darwin && !windows

package ipc

import (
	"context"
	"errors"
	"io"
)

// ServeUnixBroker reports that the Unix socket broker is unavailable here.
func ServeUnixBroker(context.Context, string, string, string, io.Writer) error {
	return errors.New("job broker is supported only on Linux and macOS")
}
