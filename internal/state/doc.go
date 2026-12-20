// Package state holds small cross-cutting value objects and invariants
// shared across more than one bounded context in the pandorx harness:
// lineage state, execution budget, artifact references and bounded output.
//
// It is a pure leaf package: state MUST NOT import any other
// internal/<context> package; the dependency direction is one-way:
//
//	internal/<context>/...  →  internal/state
package state
