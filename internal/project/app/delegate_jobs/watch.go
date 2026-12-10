package delegate_jobs

import (
	"context"
	"io"
	"os"
	"time"
)

// WatchOptions configures WatchLog.
type WatchOptions struct {
	// LogDir is the directory where the job log is stored. If empty, JobLogDir() is used.
	LogDir string
	// PollInterval is the pause between checking for new content or file creation.
	// Defaults to 100ms if <= 0.
	PollInterval time.Duration
}

// WatchLog streams appended lines of jobID's log to out until ctx is done or stop returns true.
// If the file does not exist yet, WatchLog waits for it until ctx expires.
// It returns lines streamed and any error encountered.
func WatchLog(ctx context.Context, jobID string, out io.Writer, isTerminal func() bool, opts WatchOptions) error {
	dir := opts.LogDir
	if dir == "" {
		dir = JobLogDir()
	}
	logPath, err := JobLogPathInDir(dir, jobID)
	if err != nil {
		return err
	}
	poll := opts.PollInterval
	if poll <= 0 {
		poll = 100 * time.Millisecond
	}

	var f *os.File
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		file, err := os.Open(logPath)
		if err == nil {
			f = file
			break
		}
		if isTerminal != nil && isTerminal() {
			// Job finished without creating a log file or before we could open it.
			// Try one last open.
			file, err := os.Open(logPath)
			if err == nil {
				f = file
				break
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
	defer func() { _ = f.Close() }()

	buf := make([]byte, 4096)
	var lineBuf []byte

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		n, rerr := f.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			for _, b := range chunk {
				lineBuf = append(lineBuf, b)
				if b == '\n' {
					if out != nil {
						_, _ = out.Write(lineBuf)
					}
					lineBuf = lineBuf[:0]
				}
			}
		}

		if rerr == io.EOF || n == 0 {
			if isTerminal != nil && isTerminal() {
				// Flush any remaining partial line
				if len(lineBuf) > 0 && out != nil {
					lineBuf = append(lineBuf, '\n')
					_, _ = out.Write(lineBuf)
					lineBuf = lineBuf[:0]
				}
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(poll):
			}
			continue
		} else if rerr != nil {
			return rerr
		}
	}
}
