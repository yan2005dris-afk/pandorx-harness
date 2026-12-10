# ADR 0022: Migration Path from bbolt to Pure-Go SQLite (modernc.org/sqlite)

- **Status:** Proposed
- **Date:** 2026-11-04
- **Supersedes:** ADR 0007 (gradual transition)

## Context

Pandorx currently uses `bbolt` (`go.etcd.io/bbolt`) as its embedded storage engine for lineages, receipts, capability catalogs, and project memory (ADR 0007).
While `bbolt` provides ACID transactions, zero CGO dependencies, and fast single-process reads via `mmap`, operational experience and community consensus (including migrations in projects like Podman, Semaphore, and Kubernetes ecosystem tools) have surfaced major structural limitations:

1. **File Locking (`flock`) & Concurrency Contention:**
   - `bbolt` enforces an exclusive OS-level advisory lock on the entire file.
   - Concurrent opens across CLI commands, MCP server daemons, TUI flows, and background workers fail immediately with file lock errors.
   - Workarounds like opening/closing the DB per call or coarse process mutexes (`runMu`) create latency and fragile lifecycle management.

2. **Absence of Query Engine & Relational Indexing:**
   - Filtering lineages by tags, dates, actors, or status requires cursor iterations over binary buckets and full deserialization in Go memory.
   - Complex relational views (e.g., joins between lineages, steps, and receipts) must be implemented imperatively.

3. **Maintenance Status of Bolt Ecosystem:**
   - The original BoltDB is archived. While `etcd-io/bbolt` is maintained, its design remains strictly key-value with no evolution toward concurrent multi-reader/writer models.

## Decision

Adopt **SQLite** via `modernc.org/sqlite` (pure Go, CGO-free) as the canonical embedded database engine for Pandorx, migrating adapters progressively behind existing Hexagonal ports.

### Architectural Blueprint

```
                      +-----------------------------+
                      |   Core Domain / Ports       |
                      | (Lineage, Memory, Catalog)  |
                      +--------------+--------------+
                                     |
               +---------------------+---------------------+
               |                                           |
     [Current Adapter]                             [Target Adapter]
  internal/*/adapters/bbolt/                     internal/*/adapters/sqlite/
  - bbolt.DB (mmap, flock)                       - *sql.DB (WAL mode)
  - Key-Value Buckets                            - Structured Relational Schema
  - Manual Cursor Scans                          - SQL Queries & Indexes
```

1. **Pure Go / CGO_ENABLED=0 Integrity:**
   - Use `modernc.org/sqlite` instead of `mattn/go-sqlite3`.
   - Preserves instant cross-compilation and static binary generation without requiring C toolchains (`gcc`, `musl`).

2. **Concurrency Configuration:**
   - Enable WAL mode: `PRAGMA journal_mode = WAL;` (allows concurrent readers without blocking writers).
   - Configure connection pool to prevent `SQLITE_BUSY`:
     - Dedicated single writer connection (`SetMaxOpenConns(1)` for writes) or busy timeout handling (`PRAGMA busy_timeout = 5000;`).
     - Scalable pool for reads (`SetMaxOpenConns(runtime.NumCPU())`).

3. **Hexagonal Coexistence & Phased Migration:**
   - Ports remain unchanged (`internal/project/project_repository.go`, `internal/orchestration/lineage_store.go`, etc.).
   - Phase 1: Implement SQLite adapters alongside bbolt adapters.
   - Phase 2: Add streaming bucket-to-table data migration command (`pandorx storage migrate`).
   - Phase 3: Switch default adapter from bbolt to SQLite.
   - Phase 4: Deprecate bbolt adapters.

## Consequences

### Positive
- Solves `flock` contention between Pandorx CLI, MCP server daemon, and background agents.
- Enables rich SQL queries (filter lineages, search memory by metadata, aggregate receipt metrics).
- Maintains CGO-free portability.
- Aligns with modern industry standards for embedded application storage.

### Negative / Tradeoffs
- `modernc.org/sqlite` compilation times are slightly longer than `bbolt` due to translated C AST size.
- SQL schema migrations (via embedded SQL migrations) must be managed across versions.
