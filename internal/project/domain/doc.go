// Package domain holds the pure types of the project context: what the
// project decided, what was done in it, and where it stands right now.
//
// The three families are deliberately separate. A Decision is an architectural
// statement that survives the session that produced it. A WorkLogEntry is one
// unit of work, appended and never rewritten. A ProjectState is the cursor
// that says where the project is, not where a single run is.
//
// The package imports nothing outside the context. It carries no I/O and no
// knowledge of bbolt; the ordering of the persisted records lives in the
// adapter, in the key itself.
package domain
