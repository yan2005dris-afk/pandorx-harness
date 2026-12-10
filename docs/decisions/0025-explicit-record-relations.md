# ADR 0025: Explicit Relations Between Project Memory and Knowledge

- **Status:** Accepted
- **Date:** 2026-11-11
- **Tracks:** Issue #315

## Context

Project decisions, work logs, PDD artifacts, execution lineages, receipts, and reusable technical knowledge are stored and searched through distinct surfaces. Search alone does not express why records are connected, and copying record bodies into one another would create stale, duplicated context. Project memory and global knowledge also have different privacy scopes.

## Decision

- Identify records with typed `(scope, kind, id)` references. PDD documents remain Markdown source artifacts; SQLite stores only their metadata and repository-relative locators. The former derived `board.md` index was retired (ADR 0027).
- Store normalized typed relations in the database that owns the source record. Project records may link to global knowledge; global knowledge relations cannot point into project scope, and global knowledge search does not inspect project relation rows.
- Support `depends_on`, `decided_by`, `supersedes`, `evidenced_by`, and symmetric `related_to` relations. Relation creation is explicit and records whether provenance is user or agent supplied.
- Require local source and target records to resolve when creating a relation. GitHub references are validated syntactically and may remain unresolved without remote lookup. Retrieval labels missing or unresolved targets rather than discarding links.
- Keep retrieval to one hop, with a default limit of 10 and a hard maximum of 25 linked records.

## Consequences

- Relation rows do not duplicate record bodies; linked PDD results return metadata and the original path.
- PDD metadata is refreshed from the repository when relation tools are used, so moved artifacts update their locator and removed artifacts stop resolving while relation history remains queryable.
- Search clients can request incoming, outgoing, or both directions through the related-record tools while preserving the referenced record's scope and relation provenance.
- Cross-scope traversal is explicit and bounded. It does not make project records discoverable through global knowledge search.
