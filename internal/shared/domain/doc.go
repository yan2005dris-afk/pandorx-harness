// Package domain holds value objects and invariants that are shared
// across more than one bounded context in the pandorx harness.
//
// Today only the lineage state machine lives here. As R2+ of the
// bounded-contexts migration progresses, other context-neutral types
// (id generators, hashing helpers, generic error sentinels) will land
// in this package too.
//
// Cross-context types MUST NOT depend on any internal/<context>/**
// package; the dependency direction is one-way:
//
//	internal/<context>/...  →  shared/domain
package domain
