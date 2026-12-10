# ADR 0017: MiniMax Code joins the external agent registry

- **Status:** Accepted
- **Date:** 2026-10-25
- **Tracks:** `pdd/tasks/mcode-agent-registry.md`

## Context

The setup installer has no list of its own. The agents screen reads the same
registry that `pandorx agent list` and `pandorx agent detect` read, so an
external agent that is not registered cannot be detected and cannot be chosen
as a destination for pandorx's configuration. The registry held three agents:
Claude Code, Codex and Antigravity.

MiniMax Code is the agent this project is worked on, and it was missing. Its
contract was verified against the installed runtime (`mcode 0.6.13`, release
`0.6.13`, package `@minimax-ai/code`) and its own documentation:

- The configuration lives in a data dir, `~/.minimax` by default, relocated
  as a whole by `MINIMAX_DATA_DIR`.
- The user scope MCP file is `<dataDir>/mcp.json`; the project scope MCP file
  is `.mcp.json` in the workspace.
- The skill scopes are `<dataDir>/skills`, `<dataDir>/.builtin-skills`,
  `<workspace>/.minimax/skills` and `<workspace>/.agents/skills`.
- The project instructions are `AGENTS.md`.

One property made this different from the three agents already in the
registry. Claude Code keeps its credentials in `~/.claude.json` and Codex in
`~/.codex/auth.json`: the configuration file and the credential file are
different files. **MiniMax Code keeps the provider API key in the same file
as its default model**, `~/.minimax/config.yaml`, under `provider.*.apiKey`.

## Decision

**MiniMax Code joins the registry as a fourth agent**, with id `mcode`,
display name `MiniMax Code`, binary `mcode`, root `~/.minimax` relocatable by
`MINIMAX_DATA_DIR`, and seventeen locations that the detection reports with
their kind and their write policy.

**A file that carries credentials is never a write target, even when it also
carries the settings.** `~/.minimax/config.yaml` is declared `state` and is
never writable, because the rule that protects a user's credential is worth
more than the convenience of writing a preference into the same file. The
consequence is explicit and accepted: MiniMax Code has no writable target for
its global preferences (`promptSuggestion.enabled`,
`contextManagement.compactionTriggerAt`). Relaxing this is a decision with its
own evidence and its own ADR, not a flag flipped inside a merge.

**The permission policy of an agent is not pandorx's to change.**
`~/.minimax/permission.json` is reported and never written, in the same spirit
in which pandorx does not decide what an agent is allowed to do.

**The registry list names the root and the variable that moves it.** A
location list without them names the default place, and a machine that keeps
its configuration somewhere else would read the list and look in the wrong
place. `pandorx agent list` now prints both.

**Registering an agent is not writing to it.** Choosing an agent in the
installer records the intent. Materializing skills, MCP servers or
instructions into an agent's home is the apply slice, which does not exist
yet for any agent. This decision does not change that, and the documentation
does not pretend otherwise.

## Consequences

- The installer offers MiniMax Code with the same semantics as the other
  three: listed with its version, selectable when it is installed, not
  selectable when it is not.
- The registry keeps being a closed list. An agent enters with its real
  configuration contract, verified against a real installation, and not
  because an executable with a similar name exists on the `PATH`.
- The credential invariant keeps being a build failure and not a promise:
  the exact location set, the write policy and the relocation variable are
  pinned by tests, and the relocation test now fails when an agent is missing
  from the registry instead of passing vacuously.
- A future apply slice has to decide the mechanism for mcode — a plain file
  (`<dataDir>/mcp.json`, `<dataDir>/skills`) or a plugin
  (`<dataDir>/plugins`, with `mcp.json` and `SKILL.md` per plugin). The
  registry declares both possible destinations; the choice belongs to that
  slice.

## Open decision carried forward

Whether pandorx writes a preference into `~/.minimax/config.yaml` is not
fixed by this decision, and the answer is not "yes, carefully". The file
carries a credential, and the registry's rule says a credential-bearing file
is never a write target. If the apply slice needs that file, it has to
change the rule with evidence, not with a merge that promises to be careful.
