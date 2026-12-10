# ADR 0014: Adaptive architecture wizard — resolved stages with a recorded provenance

- **Status:** Accepted
- **Date:** 2026-10-19
- **Supersedes:** ADR 0009
- **Tracked by:** `pdd/tasks/project-profile-and-memory.md`

## Context

ADR 0009 decided that pandorx must not guess an architecture. When the
orchestrator has no context, the worst thing it can do is assume a stack,
invent a database, or pick an architecture blindly, and that is the root
cause of the "AI-generated spaghetti" that developer communities keep
complaining about. The answer was a structured interview of eight closed
questions, whose answers land in `AGENTS.md` and in bbolt as immutable
architectural decisions.

Two things changed after ADR 0009 was accepted.

The first is the scope. ADR 0009 described the wizard for "a new empty
workspace", the case where the repository holds nothing and every answer has
to come from the human. The requirement that emerged is stronger: **every
project resolves all eight stages**, including the mature one where the work
is already under way. A project that has been running for a year still needs
pandorx to know where it is going, and it still needs the decisions that are
not written down anywhere to be written down somewhere.

The second is what the interview costs. Asking all eight questions of a
mature repository is not neutral: the human clicks through eight forms they
already know the answers to, and the wizard then records eight answers of
which five are the ones the human would have given anyway and three are the
ones they clicked without reading. **The result is worse than having no
profile**, because the agent treats a profile as a set of architectural
invariants and now believes three things the human never said.

The inspector of ADR 0006 already reads the repository deterministically and
reports what it finds. ADR 0009 already lists the `RepositoryInspectionReport`
as one of the wizard's outputs. The two decisions were always meant to work
together; what was missing is the rule that says when the repository answers
a stage and when the human has to.

## Decision

### 1. Every project resolves all eight stages

A project has no partial profile. Every stage of ADR 0009 is resolved, for a
greenfield directory and for a repository with years of history alike.

A stage is resolved in exactly one of two ways: the human answers it, or the
inspector derives the answer from the repository. There is no third state,
and there is no path that leaves a stage open.

### 2. A stage is asked or derived, never guessed

The inspector reads the workspace and reports facts. Each fact carries the
file it came from. A rule table turns those facts into stage proposals, and
the rules of a stage are tried in order, so the order encodes specificity:
the shape that excludes the others comes first.

**A stage is proposed only when the repository holds positive evidence for
it.** The absence of evidence proposes nothing, and the stage stays open for
the interview. An inspection that finds no database driver does not conclude
that the project is stateless; it concludes that the repository does not say.

One stage has no rule on purpose. The scope of the project is a business
fact, not a repository fact: a repository shows that it deploys to
Kubernetes, but it cannot show whether the project is a proof of concept, an
internal tool, or a product for external users. That stage is always asked.

### 3. The provenance of an answer is recorded

Every resolved stage records **how** it was resolved:

| Provenance | Meaning | Who may change it |
|---|---|---|
| `user` | the human was asked and answered | only the human |
| `derived` | the inspector read it from the repository and nobody confirmed it | the inspector, when the repository changes |
| `confirmed` | the inspector proposed it and the human confirmed it | only the human |

A `derived` answer **must cite its evidence**, and a decision the human made
on their own **cannot**: there is no repository fact behind a preference. A
`confirmed` answer carries the evidence it was confirmed against. This is an
invariant of the domain type, not a convention of the writer. Without it,
"derived" is an empty word and "the inspector decided" is indistinguishable
from "the tool made it up".

The provenance is what makes the distinction between the two sources of truth
survive the session. An agent that wants to contradict a `user` answer is
proposing an architectural change and asks for confirmation. An agent that
wants to contradict a `derived` answer is contradicting the code, and says so
in those terms.

### 4. The interview asks what the repository cannot answer

The wizard runs over the proposals of the inspector:

- a stage with a proposal is shown with its evidence, and the human
  confirms or corrects it with one keystroke;
- a stage without a proposal is asked as a closed question with the "Other"
  option of ADR 0009.

The questions keep the format of ADR 0009: closed options plus one open
"Other", so the interaction stays fast and deterministic, and each phase
produces one concrete decision record.

### 5. The answers live in the project memory

The eight stage answers are stored under the keys `stage:01` through
`stage:08` inside `project_memory/decisions/`, the bucket ADR 0007 defines,
with a JSON schema identifier so consumers can validate them.

The records are append-only. Re-answering a stage appends a new record that
supersedes the previous one; the earlier record is never rewritten and never
deleted. This keeps the promise of ADR 0009 that the decisions are immutable,
and it keeps the history of why a decision changed.

The stage answers are not the only thing in the project memory. ADR 0007
already gives it decisions, patterns, gotchas and a git profile; the work log
and the project state extend that hierarchy.

### 6. What the wizard produces

The outputs of ADR 0009 stand, with one correction to the third:

1. `AGENTS.md` in the project root, with the decisions codified as
   architectural invariants and agent rules.
2. Every answer stored in bbolt, as a record with its provenance and its
   evidence.
3. The resolved profile injected into the orchestrator's first context turn,
   together with the repository inspection report, so the model never asks
   these questions again.
4. The human-readable mirror of the project memory, `.pandorx/MEMORIES.md`,
   which ADR 0007 already requires.
5. Optionally, a discovery search when the orchestrator identifies a gap or
   an ambiguity in the answers.

## Consequences

- No project ends without a profile, and no profile contains a guess.
- The cost of onboarding a mature repository falls to a handful of
  confirmations instead of a full interview.
- The record says where every decision came from, so the agent can reason
  about it correctly and the audit can check it.
- A decision the human took is never overwritten by the tool, and a fact the
  repository states is never presented as if the human had said it.
- The provenance is part of the contract the agent reads. A consumer that
  ignores it is reading a profile it cannot trust.

## Known gaps

### The first stage has no option for a desktop application

The five options of the first stage of ADR 0009 do not cover an application
with a graphical interface. A desktop application is currently reported as
"Full-stack application", which is true only in the sense that it has a user
facing interface.

The option set is left as it is for now. The gap is recorded here so the
decision is visible, and the inspector proposes the closest option with the
evidence that proves it, so the human corrects it when they answer.

### The scope of the project is never derived

The second stage is always asked. This is deliberate, but it means the
interview never shrinks below one question.

### The dependency vocabulary is a contract

A dependency that the inspector stops recognising silently stops being
evidence for a stage, and the stage silently reverts to being asked. The
vocabulary is therefore part of what the wizard promises, and a change to it
is a change to the product.
