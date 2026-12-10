# ADR 0019: The commands name roles, not phases

- **Status:** Accepted
- **Date:** 2026-10-25
- **Tracks:** `pdd/tasks/planner-role.md`, `pdd/tasks/orchestrator-session.md`
- **Amends:** ADR 0013 (§2, the exception for the decision verbs)

## Context

The chat had `/plan`, with three shapes: `/plan approve`, `/plan changes
<comentarios>` and `/plan reject`. The third one — the human's decision about
a persisted plan — was deliberate: it answers "¿aprobó la persona?", and for a
governed harness that answer has to be unambiguous and attributable. The
natural language is a bad witness for it.

The first two shapes — `/plan <tarea>`, and later `/ejecutar <tarea>` — were
the shortcut to the plan phase, and ADR 0013 retired them: the phases are the
method's, not the person's to type, and the orchestrator decides which phase a
request triggers.

What was left was a command named after a phase that carried a decision. The
name and the job did not match, and the mismatch had already cost one round:
the command was asked to ask for a plan, it refused, and the human had to
spell out what the parser should have understood.

Meanwhile the roles are the product's own vocabulary. The catalog has four
(`orchestrator`, `planner`, `implementer`, `reviewer`), the runtime executes
them as subagents, and a role is the one thing that *is* an actor.

## Decision

**A command names a role, never a phase.** The phases —`plan`, `apply`,
`review`— are what the method does, and the orchestrator decides them. The
roles are who does it, and the person can name them.

**`/plan` is retired.** Typing it does not run anything: the chat says where
it went. A command that silently stops working is worse than one that never
existed.

**`/planner` is the command of the planner role**, with two shapes:

- `/planner <tarea>` asks the planner for a plan. The formal flow starts and
  runs to its first gate: the plan the planner writes waits for the human.
  This is not a phase shortcut — the flow decides what happens next, and the
  implementer only runs if the person approves.
- `/planner approve`, `/planner changes <comentarios>` and `/planner reject`
  register the human's decision about the plan that is waiting. They live
  under the role command because the plan is the planner's.

**A plan that waits is decided before another one is asked for.** Two plans in
the air are two plans nobody decided, so `/planner <tarea>` refuses while a
plan is pending and says what to do about it.

**The command is a word and not a prefix.** `/planner` is the planner;
`/planning` is nothing, and it goes to the conversation like any other text.

## Consequences

- The human's surface has exactly one role in it, and it is the role that
  writes the artifact the human has to approve. Asking for a plan and
  deciding about it are the same conversation with the same actor.
- ADR 0013's exception survives with a new spelling. The decision verbs stay
  explicit and attributable; they are no longer filed under a phase.
- The flow is unchanged. `/planner <tarea>` reuses the same path that
  `REQ-XX: <pedido>` uses, and the gate still belongs to the flow: the plan
  is persisted, the run pauses at `awaiting_plan_approval`, and the decision
  is bound to the persisted revision.
- The command names the actor, so the surface can grow by roles and not by
  phases: the catalog is the list of what can be named.
- What the human types is still mostly language. The command saves the
  preamble of formalizing a request, and nothing else.

## Open decision carried forward

The rest of the surface is not decided by this ADR. `/new` and `/session`
(the thread of a directory, and the review of the threads before it) depend
on a model that today has exactly one session per directory —the session id
is derived from the workspace— and that change is bigger than a rename. The
inventory of skills by role, and the same for MCP servers, is a read of the
catalog and not a shortcut to the configuration screen. Those are a separate
decision, with its own evidence.
