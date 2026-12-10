// Package domain provides pure types for workspace management.
package domain

// Request carries the target directory.
type Request struct{ Dir string }

// Result confirms the path that was initialized.
type Result struct{ Path string }
