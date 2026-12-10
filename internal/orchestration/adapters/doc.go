// Package adapters holds the concrete adapters of the orchestration context:
// the code that talks to the world on behalf of that context's use cases.
//
// In accordance with ADR 0020, each adapter technology lives in its dedicated
// subpackage:
//   - artifacts/: artifact sealing and receipt store adapters.
//   - cli/: Cobra commands (`run`, `lineage`, `mcp`, `apply`, `workspace`) and delegation CLI wiring.
//   - docker/: Docker container sandbox runner for verifier.
//   - docretriever/: documentation retrieval adapters.
//   - fs/: filesystem workspace loaders and observers.
//   - modelcatalog/: model catalog adapters.
//   - process/: detached OS worker process spawner.
//   - providers/: model provider clients and runners.
//   - sqlite/: SQLite lineage store, capability sink, and search sources.
//   - tui/: Bubble Tea TUI components.
//
// The package is the outer layer: it implements the ports declared by the
// context's application layer and imports it, never the other way around.
package adapters
