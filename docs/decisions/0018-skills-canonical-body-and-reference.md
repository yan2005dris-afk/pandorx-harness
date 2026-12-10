# ADR 0018: The skills reach the agents through a canonical body and a reference

- **Status:** Accepted
- **Date:** 2026-10-25
- **Tracks:** `pdd/tasks/apply-skills-by-role.md`

## Context

The setup asked two questions and threw both answers away. Which agents does
the configuration go into, and which skills do those agents get. The choice
lived in the memory of the model and died with the terminal, and nothing was
ever written into the home of the agents. The registry knew where each agent
keeps its configuration; it did not know how each agent finds a skill.

The registry also carries a rule that this slice has to respect more strictly
than any other: a location of kind `state` holds the credentials of the
person, and pandorx never writes there. The rule existed as a test over a list
of paths; applying meant writing into the homes of other tools, and a list of
paths is not enough to keep a promise like that.

The skills themselves were not in the catalog as bodies. `Skill` said what a
skill was —id, version, description, source— but not where its body lived, so
there was nothing to publish. The bodies of the skills the person had
installed were already on the disk, in the shared layer the agents read:
`~/.agents/skills/<id>/SKILL.md`.

## Decision

**Publishing a skill is two writes, not one: a body and a reference.** The body
is written once, in the canonical layer, `~/.agents/skills/<id>/SKILL.md`. The
reference is what each agent gets, in the shape its runtime supports:

| Agent | Mechanism | Destination |
|---|---|---|
| Codex | native | the canonical file itself |
| MiniMax Code | native | the canonical file itself |
| Claude Code | symlink | `~/.claude/skills/<id>` → `../../.agents/skills/<id>` |
| Antigravity | index | an entry in `~/.gemini/config/skills.json` |

**The reference is the strongest the runtime supports, not the weakest.** An
agent that scans the shared layer needs nothing else; an agent that insists on
its own prefix gets a link; an agent that has an index gets an entry. The
symlink is the last resort, not the default.

**The symlink is relative.** A link that names an absolute path does not
survive a move of the home, and one that points at `.pandorx/` arrives broken
at the team.

**The index entry names the directory and the skill.** Antigravity scans one
level of depth, so the entry points at the canonical directory and carries
`include_only: ["<id>"]`. An entry that pointed at the skill directory would
find nothing, and an entry without `include_only` would hand Antigravity the
sixty-odd skills the person already had in that folder.

**The registry decides what may be written; the mechanism table only says how.**
The table of mechanisms is written by hand and could go stale, so every
destination is checked against the registry of the agent before a byte is
written: the destination has to be inside a writable location of that agent,
and a location of kind `state` stops the apply always. A table that goes stale
stops the apply instead of sending it where the agent never reads.

**The registry grows the file it needs.** `~/.gemini/config/skills.json` was
not in the registry of Antigravity, and the apply writes it. The registry is
the source of truth about what pandorx may write, so a file that pandorx
writes belongs in it. The detection of Antigravity now reports nineteen
locations instead of eighteen.

**The manifest is the only record of what pandorx wrote, and only what it
records is undone.** The manifest of the agents has three buckets: `targets`
(what the person chose), `published` (what pandorx wrote, per agent) and
`canonical` (the shared body). The canonical is not per agent, because it is
shared by the agents that read it natively, and it is undone apart: a body
that no agent points at anymore goes away, and one that another agent still
points at stays.

**The canonical layer belongs to the person too.** `~/.agents/skills` holds
the skills the user installed. A body that was already there is adopted, not
written, and the revert does not delete it. A body that is there with
different bytes is a conflict that is reported, never overwritten. A body
somebody edited after pandorx wrote it is left alone on the revert: the
digest is what tells the two apart.

**A conflict is not a failure.** A path that is already there and is not
pandorx's is reported and the apply goes on: it is a decision that belongs to
the person. A write that fails is the opposite — it stops the apply and
undoes what this run wrote, so the machine is not left half published. The
manifest is written at the end, because a manifest that says "published"
before the work finished would be lying.

**The root of an agent is not recalculated.** The detection and the apply use
the same resolution of the relocation variable, exported from the detection
package. A machine that moves `CLAUDE_CONFIG_DIR` gets the reference in the
moved place, and a path computed from the default would write into a
directory the agent never reads.

## Consequences

- `pandorx setup` publishes what it asked for, and the last screen says what
  it wrote, per agent, and what it left alone with the reason. `pandorx apply`
  does the same outside the setup, and `pandorx apply --revert` undoes it.
- The setup is not the only way in: the choice is recorded, so the apply can
  be repeated, inspected and reversed without repeating the questions.
- The apply is idempotent. A second run writes nothing and says "unchanged".
- The three mechanisms are pinned by tests over the real registry, and the
  five rules of this decision are pinned by breaking the code: overwriting
  what belongs to the person, rewriting the canonical every time, not
  removing on the revert, a destination outside the registry, and a revert
  that does not revert are all detected.
- The scope stays where it was: the skills, in the home. MCP servers, hooks,
  subagents and the project layer are the next slices, and the manifest
  already has the shape to hold them.

## Open decision carried forward

The layer of the project is not written yet. The canonical of the project
scope, `.agents/skills/<id>/SKILL.md`, is gitignored in the repositories that
ignore `.pandorx/`, and a symlink into a gitignored directory is a broken
link for the team. The rules of this decision do not solve that: the next
slice has to decide whether the project layer is a copy, a link or an index,
and with what evidence.
