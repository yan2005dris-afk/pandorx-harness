package cliexec

import "context"

type tempDirKey struct{}

// WithTempDir marks ctx as running inside a delegated job whose processes
// must use dir as their temporary directory. Agents run test suites and
// builds; on tmpfs systems the default /tmp is RAM, so the worker points them
// at a per-job directory on disk that it removes when the job ends.
func WithTempDir(ctx context.Context, dir string) context.Context {
	return context.WithValue(ctx, tempDirKey{}, dir)
}

// TempDirFrom returns the job temp dir set by WithTempDir, or "".
func TempDirFrom(ctx context.Context) string {
	dir, _ := ctx.Value(tempDirKey{}).(string)
	return dir
}

// tempDirEnv is the environment that points a process and its children at dir.
func tempDirEnv(dir string) []string {
	return []string{"TMPDIR=" + dir, "TMP=" + dir, "TEMP=" + dir, "GOTMPDIR=" + dir}
}
