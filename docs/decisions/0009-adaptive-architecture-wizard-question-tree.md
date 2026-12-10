# ADR 0009: Adaptive Architecture Wizard — Onboarding Question Tree

- **Status:** Superseded by [ADR 0014](./0014-adaptive-architecture-wizard-provenance.md)
- **Date:** 2026-10-18

> Superseded on 2026-10-19. ADR 0014 keeps the question tree of this ADR and
> changes its scope: every project resolves all eight stages, not only the
> greenfield one, and a stage may be derived from the repository instead of
> asked. The recorded provenance of an answer is new. The original text is
> kept below as the record of what was decided then.

## Context

When a developer opens a new empty workspace (`pandorx init` on a blank directory), the
system has zero context. The worst thing the Orchestrator can do is assume a stack,
invent a database, or pick an architecture blindly — this is the root cause of
"AI-generated spaghetti" that Reddit r/ExperiencedDevs and Hacker News repeatedly
complain about.

Instead of burning tokens on exploratory LLM turns, `pandorx` must drive a
**structured interview** with closed questions (+ open "Other" option) that
progressively narrow the design space. The answers feed directly into `AGENTS.md`
and the `project_memory` bucket in bbolt as immutable architectural decisions.

Based on extensive research of developer communities (Reddit r/ExperiencedDevs,
r/softwarearchitecture, r/webdev, Hacker News, Stack Overflow, 2020–2026), these
are the questions developers wish someone had forced them to answer before writing
the first line of code.

## Decision

Implement a sequential question tree organized in **8 phases**. Each phase produces
a concrete decision record. Questions use **closed options + one open "Other"** to
keep the interaction fast and deterministic.

---

### Phase 1: Nature & Domain of the System
> What type of system are you building?

- [A] Data pipeline / analytics / ML model (batch processing, notebooks, scripts).
- [B] Backend API / Microservice (serves data to other systems or frontends).
- [C] Full-stack application (backend + user-facing interface).
- [D] CLI tool / developer utility.
- [E] Library / SDK / package.
- [F] Other (specify).

**Why:** Determines the primary language, framework family, and architectural shape
before any code is written. Prevents the agent from assuming "web app" when the user
wants a data pipeline.

---

### Phase 2: Scope & MVP Boundaries
> What is the scope of this first version?

- [A] Learning exercise / proof of concept (no production deployment).
- [B] Internal tool for a small team (< 10 users).
- [C] Product MVP targeting external users.
- [D] Enterprise / institutional system with compliance requirements.
- [E] Other (specify).

**Follow-up:** List 3–5 core features that MUST be in V1 and 3 features explicitly
OUT of scope.

**Why:** r/ExperiencedDevs and HN consistently report that infinite feature creep
kills more projects than bad code. Forcing explicit exclusions prevents the agent
from over-engineering.

---

### Phase 3: Concurrency, Load & Performance
> What is the expected usage volume and performance profile?

- [A] Low concurrency / single user / local execution.
- [B] Moderate concurrency (< 1,000 req/min), standard web traffic.
- [C] High concurrency with traffic spikes (needs queues, workers, caching).
- [D] Real-time / streaming (WebSockets, SSE, event-driven).
- [E] Other (specify).

**Why:** This determines whether to suggest SQLite vs. Postgres, monolith vs.
message queues, and whether caching layers (Redis) are necessary from day one.

---

### Phase 4: Data Architecture & Persistence
> How will the system store and manage data?

- [A] Relational database (PostgreSQL, MySQL, SQLite).
- [B] Document store (MongoDB, DynamoDB).
- [C] In-memory / cache-first (Redis, Memcached).
- [D] File-based / object storage (S3, local filesystem, Parquet).
- [E] No persistent storage needed (stateless).
- [F] Other (specify).

**Follow-up if relational:** Do you need an ORM? Suggestions based on stack:
- TypeScript/NestJS → Prisma or TypeORM.
- Python → SQLAlchemy or Django ORM.
- Go → sqlc or GORM.

**Why:** Developers massively regret choosing a database without understanding their
data access patterns first. The agent must never assume a database.

---

### Phase 5: Authentication & Security
> Does the system require user authentication?

- [A] No authentication needed (public tool or internal script).
- [B] Simple API key / token-based auth.
- [C] Full user authentication (login, registration, sessions/JWT).
- [D] OAuth2 / SSO integration (Google, GitHub, enterprise IdP).
- [E] Multi-tenant with role-based access control (RBAC/ABAC).
- [F] Other (specify).

**Follow-up if C/D/E:** Are there compliance requirements?
- [A] None.
- [B] GDPR (EU data protection).
- [C] HIPAA (healthcare data).
- [D] PCI-DSS (payment card data).
- [E] Other (specify).

**Why:** Rolling custom auth or picking overly complex identity providers too soon
is one of the top developer regrets. Hardcoding secrets or leaking PII into logs
is a recurring pain point.

---

### Phase 6: Testing & Quality Strategy
> What testing approach do you want from the start?

- [A] Unit tests only for critical business logic.
- [B] Unit + integration tests with CI automation.
- [C] Full test pyramid (unit + integration + E2E).
- [D] No automated tests for now (manual QA only).
- [E] Other (specify).

**Why:** "Code without automated tests becomes legacy code on day one" (r/ExperiencedDevs).
But writing brittle E2E tests before features stabilize is equally wasteful. The agent
must know the expected rigor level.

---

### Phase 7: Infrastructure & Deployment
> How will this system be deployed and run?

- [A] Local only / no deployment (scripts, notebooks, CLI tools).
- [B] Single container (Docker / Podman) on a VPS or local server.
- [C] Container orchestration (Docker Compose / Podman Quadlet).
- [D] Kubernetes / cloud-native (AWS ECS, GKE, etc.).
- [E] Serverless (AWS Lambda, Cloud Functions, Vercel).
- [F] Other (specify).

**Conditional follow-up if B/C/D:**
> Do you want CI/CD pipelines configured from day one?

- [A] Yes, GitHub Actions.
- [B] Yes, GitLab CI.
- [C] Yes, other (specify).
- [D] Not yet, will add later.

**Why:** Developers regret putting off CI/CD until "after the MVP." Having at least
a basic pipeline from day one prevents integration nightmares.

---

### Phase 8: Observability & Monitoring
> How will you monitor the system in production?

- [A] Not needed (local tool / learning project).
- [B] Basic structured logging (stdout / file).
- [C] Centralized logging + error tracking (Sentry, Datadog, etc.).
- [D] Full observability: logs + metrics + traces (OpenTelemetry).
- [E] Other (specify).

**Why:** Developers massively regret relying only on infrastructure health metrics
(CPU, RAM) instead of business-level telemetry that tells you what the application
is actually doing.

---

## Output: What the Wizard Produces

After completing the 8 phases, the system:

1. **Generates `AGENTS.md`** in the project root with all decisions codified as
   architectural invariants and agent rules.
2. **Stores each answer** in `bbolt` → `project_memory/decisions/` as immutable
   records with timestamps.
3. **Injects a `RepositoryInspectionReport`** into the Orchestrator's first context
   turn containing the full decision tree results, so the model never has to ask
   these questions again.
4. **Optionally triggers a "Discovery Search"** if the Orchestrator identifies gaps
   or ambiguity in the answers — searching Reddit, Stack Overflow, or official docs
   for trade-offs specific to the chosen stack before committing to the plan.

## Consequences

- Eliminates blind assumptions by the Orchestrator.
- Saves thousands of tokens by front-loading architectural decisions deterministically.
- Creates a versioned, auditable record of why each technical choice was made.
- Scales to any project type (data science, backend API, fullstack, CLI tool).
