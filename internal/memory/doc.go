// Package memory is the project memory context: the decisions, work log and
// state of a project, the knowledge it has learned, and the search, recall,
// documentation cache, inspection, symbol, navigation, profile and wizard
// services that read and write them.
//
// The SQLite, filesystem and orchestrator adapters live in this package too:
// the context is cohesive, so consumers depend on one package instead of on a
// domain/app/adapters tree. The community, context7, lsp and terminal adapters
// stay in subpackages because they are external frontiers with their own
// dependencies (HTTP APIs, a language server, Bubble Tea).
package memory
