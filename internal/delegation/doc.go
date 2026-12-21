// Package delegation is the delegation context: the server that runs work in
// background jobs, the delegate service that resolves roles and tickets, the
// worker spawner and concurrency control, native fallback and overflow, and the
// task-status and wait entrypoints.
//
// It sits above the runner core and the worktree and verifier contexts; the
// runner never imports it.
package delegation
