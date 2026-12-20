// Package memory is the project memory context: the search, recall, lifecycle,
// supersede, relation and mirror services over what a project remembers.
//
// It also carries the shared value objects (references, relations, scopes) and
// the FTS5/BM25 search engine that the knowledge and project contexts build on.
// The SQLite, filesystem and orchestrator adapters live in this package too:
// the context is cohesive, so consumers depend on one package instead of on a
// domain/app/adapters tree.
package memory
