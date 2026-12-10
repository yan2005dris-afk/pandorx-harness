# 0026. Pure Embedded SQLite FTS5 BM25 Search Engine

- **Status:** Accepted
- **Deciders:** Pandorx Architecture Team
- **Date:** 2026-11-18
- **Consulted:** Issue #322, ADR 0007, ADR 0022, ADR 0023, ADR 0025

---

## Context and Problem Statement

Pandorx previously introduced a hybrid search engine combining BM25 lexical search with dense vector embeddings (via Gemini API `text-embedding-004` and local Ollama `nomic-embed-text`) fused via Reciprocal Rank Fusion (RRF $k=60$).

In production practice:
1. **Low Cardinality**: Project memory (ADRs, decisions, gotchas, work logs) contains dozens to low hundreds of records per workspace.
2. **Operational Overhead**: Requiring `GEMINI_API_KEY` or an active Ollama background daemon with several gigabytes of model weights contradicts Pandorx's core value proposition of lightweight, zero-dependency, pure Go operation (`modernc.org/sqlite`, `CGO_ENABLED=0`).
3. **Flaky Reindexing**: Vector reindexing required external network calls, was prone to rate limits, and introduced non-deterministic test suites.
4. **FTS5 BM25 Superiority**: Pure Go SQLite FTS5 with native `bm25()` ranking, combined with Pandorx's deterministic obsolescence penalty (`supersedes` factor 0.25) and 1-hop explicit relation boosts (ADR 0025), delivers immediate sub-millisecond search results with 100% offline reliability.

## Decision Drivers

- **Zero External Dependencies**: Pandorx must execute without requiring external AI APIs or local model daemons for core memory retrieval.
- **Performance & Determinism**: Search must be instant, reproducible, and fully testable in air-gapped CI environments.
- **Simplicity**: Eliminate dual indexing pipelines, vector serialization in JSON payloads, and RRF rank merging.

## Considered Options

1. **Option 1**: Keep hybrid vector + BM25 engine with lazy degradation.
2. **Option 2 (Selected)**: Sunset external vector embeddings and RRF completely in favor of pure embedded SQLite FTS5 BM25 with obsolescence penalties and explicit relation boosts.

## Decision Outcome

Chosen option: **Option 2**.
- Delete `GeminiEmbedder` and `OllamaEmbedder`.
- Remove vector fields and RRF rank fusion from `search.Engine`.
- Route free text and semantic queries directly through SQLite FTS5 `MATCH` and `bm25()` scoring.
- Repurpose `reindex-knowledge` as a pure offline FTS5 index maintenance/rebuild tool.

### Positive Consequences
- Pandorx has 0 external runtime requirements for memory and knowledge searches.
- Codebase footprint reduced; deleted over 400 lines of complex embedding HTTP clients and mocks.
- `go test ./...` runs significantly faster without mocking embedding endpoints.
- Database payloads are smaller without high-dimension float32 vector arrays.

### Negative Consequences
- True semantic synonyms not present in lexical text or relations will rely on explicit project relations (ADR 0025) rather than high-dimensional vector embeddings. This is mitigated by explicit cross-linking in PDD.
