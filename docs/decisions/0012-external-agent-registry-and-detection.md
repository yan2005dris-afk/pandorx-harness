# ADR 0012: External agent registry with read-only detection first

- **Status:** Accepted
- **Date:** 2026-10-19
- **Tracks:** [#14](https://github.com/yan2005dris-afk/pandorx/issues/14)

## Context

pandorx must be able to work with the coding agents the user already has
installed. The product direction is explicit: the binary should find the
installed agents and apply pandorx's own configuration to them, the way
gentle-ai does.

Three properties make this harder than it looks.

1. **Every agent owns a different configuration format.** Claude Code uses
   `~/.claude/settings.json`, Codex uses `~/.codex/config.toml`, and
   Antigravity uses `~/.gemini/antigravity-cli/settings.json`. There is no
   common schema.
2. **These files belong to the user.** They hold permissions, hooks, plugins
   and, in some cases, credentials. Rewriting one wholesale would destroy
   settings pandorx never intended to touch.
3. **The formats are not ours to extend.** Some of these files are validated
   against a third-party schema. Writing a pandorx-owned key into them is a
   foreign change in a format we do not control.

## Decision

Introduce a new bounded context, `internal/agents`, that models an *external
agent* — a third-party coding-agent CLI installed on the machine. It is
distinct from the governance *agent profile*, which is a capability bundle
pandorx resolves and records as provenance.

**The registry is explicit.** pandorx supports exactly three agents in this
slice: Claude Code, Codex and Antigravity. It never infers support for
every executable found on `PATH`. Each descriptor owns its own binaries,
configuration locations, merge strategy, validation and capability limits.

**A descriptor is a real configuration contract, not a guess.** Every location
it declares comes from that agent's own documentation, verified against a real
installation. An agent that has no documented contract does not get a
descriptor.

**A configuration root that the user can move is declared, not assumed.**
Claude Code reads `CLAUDE_CONFIG_DIR` and Codex reads `CODEX_HOME`; either
variable relocates the whole configuration directory. A descriptor declares
that variable, and detection inspects the relocated path. Without it, a machine
that keeps its configuration elsewhere would report every location as absent,
which is a false negative about where the agent really keeps its settings.

**Detection comes first, and it is read-only.** `pandorx agent list` describes
the registry. `pandorx agent detect` reports, per agent: whether it is
installed, the resolved executable, the version it reports, and which
configuration locations exist. It runs exactly one external process per agent,
the agent's own `--version`, under a bounded deadline, with a bounded output
buffer and a bounded wait for a descendant that keeps the output pipe open.
It never writes to an agent configuration.

**A failure is never reported as a negative fact.** A location that cannot be
inspected is unknown, not absent. A manifest that exists but cannot be read
leaves the managed state unknown, not false. A version probe that times out
says so, instead of surfacing an opaque exec error. Each of these matters
because a later apply step would act on the answer.

**Locations are classified, not just listed.** Every location carries a kind
and a write policy. Locations holding credentials or session state, such as
`~/.claude.json`, `~/.codex/auth.json` and `~/.gemini/antigravity-ide`, are
detected and reported but never marked writable. A test enforces that
invariant across the whole registry.

**Ownership lives in a pandorx-owned manifest.** When configuration is
applied, pandorx records it in `~/.pandorx/agents/manifest.json`, outside
every agent's own files. No foreign key is ever written into a third-party
format, and the manifest is the single source of truth for "is this agent
managed by pandorx".

## Consequences

- The next slice can implement "apply" without changing the detection
  contract, because the registry already exposes which locations exist, which
  are writable, and what each one is for.
- The safety properties of the apply step are decided up front rather than
  discovered while writing files: narrow merges, backups, rollback, and a
  refusal to touch an unknown format.
- The registry is a closed list. Adding an agent means adding a descriptor
  with its real configuration contract, not a heuristic.
- Detection reports the project-level location of each agent as well as the
  user-level one, so the choice of scope for the apply step can be made
  against real evidence instead of assumption.

## Open decision carried forward

What pandorx writes into an agent, and whether the target is the user-level
or the project-level location, is deliberately not fixed here. Detection
reports both so that decision is made with the full picture.
