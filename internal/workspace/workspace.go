// Package workspace initializes the .pandorx metadata directory of a project.
package workspace

// Request carries the target directory.
type Request struct{ Dir string }

// Result confirms the path that was initialized.
type Result struct{ Path string }
