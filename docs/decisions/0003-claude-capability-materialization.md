# ADR 0003: Claude capability materialization

- **Status:** Accepted

Claude Code profiles are materialized per run under
`.pandorx/materialized/claude/`. Selected skills become deterministic
`SKILL.md` directories passed with `--add-dir`; selected MCP servers become a
restricted `mcp.json` passed with `--mcp-config`. Environment references remain
placeholders (`${REF}`); no secret is resolved or persisted.

The run-flow boundary optionally supplies full catalog records while retaining
resolved IDs and versions as the lineage provenance contract. Profile-less runs
remain unchanged. Antigravity capability flags are deferred because the
installed CLI does not expose an MCP configuration option.
