// Package worktree is the Git workspace context: it creates, reopens,
// checkpoints and cleans the isolated worktrees of background jobs, resolves
// the workspace of the server and observes the changes a delegated agent makes.
//
// It is a leaf: it only speaks git, the filesystem and the storage helpers.
package worktree
