package pdd_doctor

import "io/fs"

// Reader declares the port the DoctorService uses to inspect the
// workspace filesystem and git metadata. The adapter lives in
// adapters/git/ and satisfies this interface with a compile-time assertion.
type Reader interface {
	// ListActiveItems returns the relative paths of markdown files in
	// pdd/active/ (e.g. ["pdd/active/foo.md", "pdd/active/bar.md"]).
	// An absent pdd/active/ directory returns an empty slice, not an error.
	ListActiveItems() ([]string, error)

	// ListPlanItems returns markdown files in pdd/plan/.
	ListPlanItems() ([]string, error)

	// ListProgressItems returns markdown files in pdd/progress/.
	ListProgressItems() ([]string, error)

	// ListReviewItems returns markdown files in pdd/review/.
	ListReviewItems() ([]string, error)

	// ListArchiveItems returns the relative paths of markdown files in
	// pdd/archive/ (e.g. ["pdd/archive/foo.md"]).
	// An absent pdd/archive/ directory returns an empty slice, not an error.
	ListArchiveItems() ([]string, error)

	// ReadFile returns the content of a file at the given relative path.
	ReadFile(path string) ([]byte, error)

	// MergedBranches returns the list of branch names merged into develop.
	MergedBranches() ([]string, error)

	// SlugInDevelopCommits checks whether the given slug appears in any
	// commit message on the develop branch.
	SlugInDevelopCommits(slug string) (bool, error)

	// FileMode returns the fs.FileMode for a path (used to distinguish
	// files from directories).
	FileMode(path string) (fs.FileMode, error)

	// Rename moves a file from src to dst (wraps git mv).
	Rename(src, dst string) error

	// Remove deletes a file (wraps git rm).
	Remove(path string) error

	// UpdateStatus updates only the Status field in a work-item document.
	UpdateStatus(path, status string) error
}
