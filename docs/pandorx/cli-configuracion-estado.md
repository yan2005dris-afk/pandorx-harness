# Historical CLI and configuration inventory

Inventory of the CLI and configuration layer as recorded for issue #14. This
snapshot has not been reconciled with the current tree and **must not be read as
the current implementation status**. In particular, later work added the TUI
setup menu and Orchestrator chat. For current TUI and chat status, see
[`project-summary.md`](./project-summary.md); for a present-day CLI reference,
see [`../app/README.md`](../app/README.md).

This is a historical description of the code at the time it was written, not a
design document or live inventory. File paths and claims below may have changed.

## 1. Entry points

| Binary | Path | State |
|---|---|---|
| CLI | `cmd/pandorx` | Active. Cobra root with seven command groups. |
| TUI | `internal/orchestration/adapters/tui` | Present. `pandorx setup` includes configuration screens and chat with the Orchestrator. |
| Desktop | — | No desktop entrypoint is present in the current tree. Desktop is not a current priority. |

The source tree lives under `internal/`, split into six bounded contexts:
`agents`, `chat`, `governance`, `orchestration`, `shared`, `workspace`. Each one
keeps `domain/`, `application/` and `adapters/` apart.

## 2. CLI command tree

```text
pandorx
├── init [path]
├── run --flow <file> --task <text> [--provider <names>] [--db <path>] [--budget <lines>]
├── lineage show <id> [--db <path>] [--output <step_id>]
├── lineage list [--db <path>]
├── lineage review <id> [--db <path>] [--provider <name>] [--events]
├── agent list
├── agent detect [agent...] [--json]
├── capability [--db <path>]
│   ├── check [--probe]
│   ├── skill     register --file <f> | update --file <f> | delete <id> | list | show <id>
│   ├── mcp-server register --file <f> | update --file <f> | delete <id> | list | show <id>
│   └── profile   register --file <f> | update --file <f> | delete <id> | list | show <id>
├── config [--dir <workspace>]
│   ├── set-key <provider> <api_key>
│   └── list-models
└── version
```

Source: `cmd/pandorx/main.go`, `cmd/pandorx/config_cmd.go`,
`cmd/pandorx/capability_cmd.go`, `internal/orchestration/adapters/cli/run.go`,
`internal/orchestration/adapters/cli/lineage.go`,
`internal/agents/adapters/cli/agent_cmd.go`.

### MCP health

`pandorx capability check --probe` opens a session with each configured MCP
server and verifies `tools/list`, with a three-second deadline per server.
The report shows installation state, session health and available diagnostics.
Skills are still checked by installation state. In `pandorx setup`, press
`t` on a server to probe it and `d` to inspect a failure.

### MCP assignments by agent

In `pandorx setup`, open **Gestionar skills y MCP** and select **Servidores MCP
por agente**. Choose an installed agent, toggle servers with Space, and save
with Enter. Press `i` to install the selected server if it is missing. Esc warns
before discarding edits. Saving updates only that agent's machine configuration.
Agents without an override inherit the global list. Clearing all selections
saves an explicit empty override.

### Capability presets

Use keys `1`–`5` in the MCP or skills checklist in `pandorx setup` to select
`recommended`, `minimal`, `frontend-ui`, `backend-db` or `full`. Use Space to
adjust either list before applying.

`pandorx apply --preset backend-db` saves and publishes a global selection for
the agents already chosen. Per-agent MCP overrides stay in force. Add
`--dry-run` to preview the publication without writing configuration.

### Capability imports

- `pandorx capability skill add github:owner/repo/skills/example --global` imports a skill's `SKILL.md`. You can also pass a local directory or file. Add `--sync` to select and publish it to installed agents.
- `pandorx capability mcp-server add example --global --transport stdio --command 'npx -y example'` registers a server. For HTTP or SSE, use `--url`. The optional `--install` value is stored for later use.
- In `pandorx setup`, press `a` in either checklist to open its import form.

## 3. Where configuration lives

Two independent stores, both workspace-scoped:

| Store | Path | Written by | Holds |
|---|---|---|---|
| Configuration file | `.pandorx/config.json` | `pandorx config set-key` | API keys, custom models, role assignments |
| Capability catalog | `.pandorx/pandorx.db` (bbolt) | `pandorx capability *` | Skills, MCP servers, agent profiles |

`internal/governance/adapters/file/file_config_store.go` writes `config.json`
with `0600` permissions inside a `0755` `.pandorx/` directory, JSON indented with
two spaces. The bbolt catalog keeps one active version per capability id.

`pandorx init` is a **stub**: `internal/workspace/application/initialize_workspace/service.go`
returns the path and performs no filesystem work, so the printed
"initialized workspace" message creates nothing on disk.

## 4. The configuration file

`internal/governance/domain/config.go`, schema version 1:

```json
{
  "schema_version": 1,
  "api_keys": {
    "claude": "<key>",
    "gemini": "<key>",
    "openai": "<key>"
  },
  "custom_models": [
    {
      "id": "<model-id>",
      "provider": "claude|gemini|openai",
      "display_name": "<name>",
      "input_cost_per_m_token": 0.0,
      "output_cost_per_m_token": 0.0,
      "recommended_roles": ["orchestrator"]
    }
  ],
  "role_assignments": {
    "orchestrator_model": "<model-id>",
    "implementer_model": "<model-id>",
    "reviewer_model": "<model-id>",
    "direct_fulfillment": false
  }
}
```

- **Providers recognized by the domain**: `claude`, `gemini`, `openai`,
  `minimax`, `antigravity`, `codex`.
- **Migration**: a payload without `schema_version` is upgraded to version 1 and
  written back on the next load (`MigrateLegacy`).
- **Defaults are applied on read, not on write.** `EffectiveRoleAssignments`
  fills empty fields with `claude-opus-4-8` (orchestrator),
  `claude-sonnet-4-6` (planner), `gemini-3.8-flash-medium` (implementer) and
  `gemini-4-argon-medium` (reviewer). `SetRoleAssignments` persists exactly what it
  receives, so a partial configuration stays partial on disk.
- **Retired models are migrated on read.** `MigratedModel` rewrites the ids
  the providers retired (`MiniMax-Text-01`, `abab6.5s-chat`,
  `claude-3-7-sonnet-20250219`, …) to the model that replaces them, so a
  machine configured before the catalog was curated keeps running.
  `ConfiguredRoleAssignments` returns the same assignments **without** the
  defaults: the screen that configures the roles shows what the person chose,
  and a role she never touched is a role she never configured.

### Official model catalog

`domain.DefaultModelCatalog()` is curated by agent: every entry declares the
CLI that offers the model (`agent`) and the runtime that executes it
(`provider`). The ids were read from the binaries installed on the machine
(`claude --model`, `codex exec --model`, `agy --model`, `mcode --model`).

| Agent | Model id | Runtime | In $/M | Out $/M |
|---|---|---|---|---|
| claude | `claude-opus-4-8` | claude | 5.00 | 25.00 |
| claude | `claude-opus-4-6` | claude | 5.00 | 25.00 |
| claude | `claude-sonnet-5` | claude | 3.00 | 15.00 |
| claude | `claude-sonnet-4-6` | claude | 3.00 | 15.00 |
| claude | `claude-sonnet-4-5` | claude | 3.00 | 15.00 |
| claude | `claude-haiku-4-5` | claude | 1.00 | 5.00 |
| codex | `gpt-6.1-sol` | codex | 1.25 | 10.00 |
| codex | `gpt-6-sol` | codex | 1.25 | 10.00 |
| codex | `gpt-6-luna` | codex | 1.25 | 10.00 |
| codex | `gpt-6-astra` | codex | 1.25 | 10.00 |
| codex | `gpt-5.6-sol` | codex | 1.25 | 10.00 |
| codex | `gpt-5.6-luna` | codex | 1.25 | 10.00 |
| codex | `gpt-5.6-terra` | codex | 1.25 | 10.00 |
| codex | `gpt-5.5` | codex | 1.25 | 10.00 |
| antigravity | `gemini-4-argon-medium` | antigravity | 2.00 | 12.00 |
| antigravity | `gemini-4-argon-high` | antigravity | 2.00 | 12.00 |
| antigravity | `gemini-4-argon-low` | antigravity | 2.00 | 12.00 |
| antigravity | `gemini-3.8-flash-high` | antigravity | 0.30 | 2.50 |
| antigravity | `gemini-3.8-flash-medium` | antigravity | 0.30 | 2.50 |
| antigravity | `gemini-3.8-flash-low` | antigravity | 0.30 | 2.50 |
| antigravity | `claude-opus-5-5-low` | antigravity | 5.00 | 25.00 |
| antigravity | `claude-opus-5-5-medium` | antigravity | 5.00 | 25.00 |
| antigravity | `claude-opus-5-5-high` | antigravity | 5.00 | 25.00 |
| antigravity | `claude-sonnet-5-5-low` | antigravity | 3.00 | 15.00 |
| antigravity | `claude-sonnet-5-5-medium` | antigravity | 3.00 | 15.00 |
| antigravity | `claude-sonnet-5-5-high` | antigravity | 3.00 | 15.00 |
| antigravity | `gpt-oss-120b-medium` | antigravity | 0.00 | 0.00 |
| mcode | `MiniMax-M3` | minimax | 0.20 | 1.10 |
| mcode | `MiniMax-M3.1-Flash` | minimax | 0.20 | 1.10 |
| mcode | `MiniMax-M2.7` | minimax | 0.20 | 1.10 |
| mcode | `MiniMax-M2.5` | minimax | 0.20 | 1.10 |
| mcode | `MiniMax-M2.1` | minimax | 0.20 | 1.10 |
| mcode | `MiniMax-M2` | minimax | 0.20 | 1.10 |

The prices are the ones of the family each model belongs to: the provider
publishes a price per model and pandorx does not query the network to know
it.

**One id means one runtime.** The assignment of a role stores one id and the
runtime is deduced from the entry of the catalog, so two entries with the same
id would run the choice of the person in the runtime that comes first. The
Gemini models therefore belong to the Antigravity CLI, and the API of Google
stays a runtime of `pandorx run --provider gemini` without appearing in the
screen of the roles.

Custom models are validated (non-empty id, provider in the supported ones,
non-negative costs, no duplicate id) and are listed before the official
entries by `GetCombinedCatalog`. A custom model registered before the catalog
knew about agents inherits the agent of its provider.

### Where the list of models comes from

The catalog above is the **fallback**, not the answer. The list the screen of
the roles and models shows is the answer of the source of the agent, because
the provider decides which models an account can run.

| Agent | Source | How |
|---|---|---|
| claude | the API of Anthropic | `GET https://api.anthropic.com/v1/models` with the `claude` credential (`x-api-key`) |
| mcode | the API of MiniMax | `GET https://api.minimaxi.chat/v1/models` with the `minimax` credential (`Authorization: Bearer`) |
| antigravity | the session of the agent | `agy models` |
| codex | the API the CLI queries | `~/.codex/models_cache.json`, read only, with the visibility of the CLI respected |

The source of an agent is the one that knows: its CLI when it can list
(Antigravity, Codex) and the API of the provider when it cannot (Claude Code,
MiniMax). No list of models is written by hand in pandorx anymore.

`modelcatalog.Lister` is the adapter that asks the four sources. It answers
with the models it got and the source that answered (`ModelSource`, with the
`Live` mark), or with the reason the query failed. The credential travels in
the header of the request and never reaches a log: a failure says the status
of the answer, not the key.

Every query has a deadline (15 s the API, 20 s the CLI): a source that does
not answer cannot leave the screen waiting forever. A provider that answers in
pages is asked for all of them, because a truncated list is a list that lies
by omission. A model the CLI of Codex does not list is not offered, whatever
the word it uses to say so.

The API of Anthropic is asked for the models that are alive
(`lifecycle=active`), and the answer is filtered by the lifecycle each model
declares: a model that is on its way out is not offered.

A source that answers **without models** did not answer: the screen offers the
catalog of pandorx and says why. An empty list that looks like the truth is
worse than a fallback with the reason said.

The consultation is **lazy**: it happens when the person opens the level of
the models of an agent, not when she opens the screen, so the screen never
waits for the network to draw the roles.

`domain.MergeOffers` fuses the two lists: the live one wins, the curated
entry of a model pandorx knows is kept because it carries the price and the
runtime, and a model the catalog does not know enters **without a price**,
because pandorx does not know it until the provider publishes one.

The origin of the list is always said on the screen: `modelos: API de
Anthropic` when the source answered, and `modelos: catálogo de pandorx (la
consulta no respondió: …)` when it did not. A list without an origin said is a
list the person cannot trust. The origin describes the list that is on the
screen: when the catalog is reloaded (a credential was saved), the list is the
curated one and the origin says so.

**The id that is on the screen is the id that runs.** A provider can be
serving a model that pandorx had retired, and a provider can be serving a
model pandorx never heard of. When the person chooses a model the machine
does not know, the machine records it as one of its own models
(`AddCustomModel`), which is the same mechanism that keeps the id of a model
the person registered by hand. The migration of the retired ids then leaves it
alone: the person chose that model and that model runs.

`codex` is offered and marked `sin adapter de ejecución`: the models can be
chosen and the machine can be ready for the day the adapter lands, but the
flow refuses to run them with a message instead of running a mock.

### Availability

`GetAvailableModels` offers the models whose runtime can be paid for.
`CredentialFor` says which credential each runtime needs: `claude`, `gemini`,
`openai` and `minimax` need one; **antigravity** and **codex** carry their
own session, and asking pandorx for a key there would ask for a credential
nobody uses.

### Runtimes without an adapter

`codex` and `openai` are selectable in the catalog but have no `run_flow`
adapter. The provider registry refuses them with a message instead of turning
them into a mock, and the chat and the formal flow refuse a model of those
runtimes the same way.

### Credential resolution

`manage_config.Service.GetAPIKey` reads `config.json` first, then falls back to
environment variables: `ANTHROPIC_API_KEY` (claude), `GEMINI_API_KEY` then
`GOOGLE_API_KEY` (gemini), `OPENAI_API_KEY` (openai).

**Keys are stored as plaintext in `config.json`.** The file mode is `0600`, but
the value itself is not encrypted, and `internal/governance/domain/crypto.go`
only hashes; it does not protect secrets. Contrast this with the capability
layer, which refuses raw secrets and accepts only `env://`, `keychain://` and
`secret://` references.

## 4b. The work log of the project

`pandorx work log` shows the work log of the project, newest first, and
`pandorx work log add <title>` records a unit of work in it. The log is
append-only and the board is that log read as a board.

An entry carries two things that let the work be split:

- **`--contract-input` and `--contract-output`** declare what the work takes
  and what it produces, **before anything runs**, and `--contract-artifact`
  names the contract artifact of the project that defines the interface. The
  references are never copies: the artifact belongs to the project and a copy
  would drift from it. This is what lets the task that waits for this one be
  planned against the contract instead of against a pasted prompt.
- **`--depends-on`** names the entries this work waits for. The dependency says
  what can run in parallel; it does not block the system. Blocking is a
  decision of whoever needs the result now, not a property of the log.

The command prints the identifier of the entry it recorded, because that is
what a later entry names when it declares that it waits for this one.

The state of a run does not live in the entry. `Status` says whether the work
is still open; the state of the run belongs to the lineage.

## 5. Capability catalog

`internal/governance/domain/capability.go` defines three provider-neutral
concepts:

- **Skill** — `id`, `version`, `description`, `source`, `provider_metadata`.
- **MCP server** — `id`, `version`, `description`, `source`, `transport`
  (`stdio` | `http` | `sse`), `command`, `url`, `env_refs`, `capabilities`.
- **Agent profile** — `id`, `version`, `description`, `source`, `provider`,
  `model`, `provider_defaults`, `skill_ids`, `mcp_server_ids`, `tool_allowlist`.

Validation rules already enforced:

- Capability ids match `^[a-z0-9](?:[a-z0-9._-]*[a-z0-9])?$`; versions match
  `[A-Za-z0-9][A-Za-z0-9._+-]*`; tool names match `[a-zA-Z0-9][a-zA-Z0-9._:/-]*`.
- `stdio` requires a command; `http` and `sse` require a URL.
- `env_refs` values that look like raw secrets are rejected with an explicit
  message pointing at `env://`, `keychain://` or `secret://`.
- Duplicate skill, MCP server or tool references inside one profile are rejected.
- Deleting a capability that a profile references is refused, and a profile
  cannot reference a capability that does not exist.

`AgentProfile.Resolve` produces `ResolvedCapabilities` (profile id and version
plus the resolved skills and MCP servers), and the resolved ids and versions are
recorded in the lineage as provenance. Claude Code capabilities are materialized
under `.pandorx/materialized/claude/`; Antigravity materialization is pending
its CLI contract.

## 6. Flow specification — the algorithm

`internal/orchestration/domain/flow.go` parses and validates the YAML flow:

```yaml
name: example-flow
description: optional
providers:
  - name: primary          # name used by steps
    provider: claude       # provider id
    model: claude-sonnet-4-6
    profile: coding-agent  # optional agent profile binding
steps:
  - name: plan
    role: orchestrator
    provider_ref: primary
    prompt_template: "..."
  - name: build
    role: implementer
    provider_ref: primary
    prompt_template: "..."
  - name: review
    role: reviewer
    provider_ref: primary
    prompt_template: "..."
    lenses: [risk, resilience, readability, reliability]
```

Invariants enforced by `FlowSpec.Validate`:

- Exactly one `orchestrator` step, with no dependencies.
- At least one `implementer` step.
- At least one `reviewer` step, declared after an implementer.
- Every `provider_ref` resolves to a declared provider.
- Every `depends_on` resolves to a declared step.
- A reviewer step must declare at least one lens, lenses are unique within a
  step and across reviewer steps, and the union becomes the lineage's
  `SelectedLenses`.

Lenses: `review-risk`, `review-resilience`, `review-readability`,
`review-reliability`.

Example flows: `examples/claude-flow/plan.yaml`, `examples/hybrid-flow/plan.yaml`.

## 7. Provider registry

`buildProviders` in `internal/orchestration/adapters/cli/run.go` maps the
`--provider` flag to runtime adapters:

| `--provider` value | Adapter |
|---|---|
| `mock` (default) | In-process deterministic mock |
| `claude` | Claude Code through the `claude` CLI |
| `claude:alias1,alias2` | One Claude adapter per flow alias |
| `antigravity` | Antigravity through the `agy` CLI |
| `antigravity:alias1,alias2` | One `agy` adapter per flow alias |
| `mock:alias` | In-process mock under that alias |
| anything else | **Falls back to a mock under that name** |

The flag help text still says `real adapters in v0.2`, which is stale: the
Claude and Antigravity adapters are wired.

**Silent fallback footgun.** The last row is a development convenience, not an
error. `pandorx run --provider opencode` or `--provider gemini` does not fail;
it runs the **mock** under that name. The Gemini adapter exists in
`internal/orchestration/adapters/providers/gemini` and is used by the desktop
chat bridge, but it is not registered in the CLI provider registry. OpenCode,
Pi, Codex and Aider have no adapter at all.

## 8. Governance at runtime

`internal/orchestration/application/run_flow` executes a validated flow and
produces:

- A **lineage** of step records, persisted in bbolt (`--db`).
- **Bounded correction**: a correction budget of 200 changed lines by default,
  overridable with `--budget`.
- **Four-lens review** per reviewer step, with findings and severities.
- A terminal **receipt** using `pandorx.review-receipt/v1`, printed
  as JSON by `pandorx run`.

`pandorx lineage show <id>` renders a stored lineage; `pandorx lineage list`
lists stored ids.

`pandorx lineage show <id> --output <step_id>` prints the output of one step
instead of the summary. It is how an agent reads what a prompt points at: the
prompt of a step carries a **reference** to the output of the previous step, not
the output itself, so the directions in the prompt name this command.

`pandorx lineage review <id>` runs the review lenses over the work a stored
lineage already carries, without running the orchestrator and without running
the implementer again. It is the way to review a work whose reviewer failed: the
work is already in the lineage, so the lenses run again alone and the lineage
appends one step per lens and one consolidated result. The command prints the
verdict, the count of findings per lens, and the receipt when the verdict is
`approved`. `--provider` names the provider that runs the review (the reviewer
the machine configured is the default), and `--events` streams the progress of
the review as it happens.

## 9. What the CLI does not read

This is the core gap for #14.

- **`pandorx run` never reads `.pandorx/config.json`.** The provider, the model
  and the prompt come from the flow YAML; API keys are not resolved from the
  configuration and role assignments are not applied. The only two commands
  that touch the file are `config set-key` and `config list-models`.
- **Role assignments are unreachable from the CLI.** `manage_config.Service`
  exposes `GetRoleAssignments` and `SetRoleAssignments`, and
  `internal/orchestration/adapters/desktop/bridge.go` consumes them, but no
  command writes them. The desktop can configure a role; the terminal cannot.
- **Custom models are unreachable from the CLI.** `AddCustomModel` and
  `GetCombinedCatalog` exist in the service and are used by the desktop
  bridge; no command exposes them.
- **`config list-models` prints only the official catalog**, never the combined
  one, so a custom model is invisible from the terminal.
- **The CLI and the desktop do not share an effective configuration.** The
  desktop reads `config.json` and applies role assignments, the Gemini key and
  the combined catalog; the CLI reads none of it. Two surfaces, one file, no
  shared contract.
- **No user-level (global) configuration.** `FileConfigStore` is always bound
  to a workspace directory, and `config` commands expose only `--dir`. There is
  no precedence rule between a global and a workspace configuration.

## 10. Gaps to close in #14

Ordered by dependency.

1. ~~**External agent registry.**~~ **Done in the detection slice.** The
   registry of the three supported agents — Claude Code, Codex and
   Antigravity — the detection of their installation, version and
   configuration locations, and the managed-state manifest seam now exist in
   `internal/agents`, exposed as `pandorx agent list` and `pandorx agent
   detect`. What is still missing is the *apply* half: nothing writes pandorx
   configuration into an agent yet.
2. **Role assignment from the CLI.** The domain and the service already exist.
   A command family plus a documented precedence rule is enough.
3. **Custom model management from the CLI.** `AddCustomModel` and the combined
   catalog are already implemented and unexposed.
4. **Secret handling.** Introduce a credential-store port, keep
   `env://` / `keychain://` / `secret://` references, and migrate existing
   `config.json` files without losing values.
5. **Configuration inspection.** A `show` / `export` path that omits secret
   material by construction.
6. **One effective configuration across surfaces.** The CLI and the desktop
   must resolve the same effective configuration, including a documented
   global-versus-workspace precedence.
7. **Provider registry coverage.** Register Gemini, then add OpenCode and Pi
   adapters, and make an unknown provider name fail loudly instead of silently
   running the mock.
8. **Provider and model validation before a run.** The desktop validates the
   requested model against the combined catalog; the CLI does not validate
   anything.
9. **Workspace initialization.** `pandorx init` must actually create the
   `.pandorx/` layout, or the CLI must stop claiming it did.
10. **Store unification.** The configuration file and the capability database
    are addressed independently (`--dir` versus `--db`); one workspace
    concept should own both.

## 11. Related issues (historical snapshot)

The issue ordering below reflects the state when this inventory was written;
verify each issue before treating it as current work. In particular, #15 is no
longer an unbuilt terminal-chat proposal: the Orchestrator chat now exists in
the TUI. The current product priority is described in
[`roadmap.md`](./roadmap.md).

- [#14 — external agent registry and configuration-first CLI](https://github.com/yan2005dris-afk/pandorx/issues/14) — source of this historical inventory.
- [#15 — terminal chat client](https://github.com/yan2005dris-afk/pandorx/issues/15) — historical issue; TUI chat exists in the current code.
- [#16 — finish the Wails desktop client](https://github.com/yan2005dris-afk/pandorx/issues/16) — historical issue; desktop is not the current priority.

## Addendum: job observability and retention (JOB-12)

This addendum postdates the historical snapshot above and describes the
current `pandorx job` observability and retention commands. It is not part of
the #14 inventory.

All commands below resolve the workspace the same way: `--workspace <dir>`,
then `PANDORX_WORKSPACE`, then the current directory. Reads open the project
database read-only; only a prune with `--apply` writes.

### `pandorx job stats <job_id> [--json]`

Projects metrics per Job and per attempt from durable history
(`delegation_jobs`, `delegation_attempts`, `delegation_group_events`, the child
batch ledger and `step_records`). It adds no metrics table and no counter
column; the workspace schema stays at v16.

**Unknown is not zero.** A metric that was not measured prints `unknown` in
text and `null` in JSON; it is never rendered as `0`. A measured zero still
prints `0`. Token and cost sums add only the steps the adapter marked as
measured, and `measured(in/out/cost)` says how many steps contributed to each
sum; `steps` is the number of sealed steps considered. A sum with fewer
measured steps than `steps` is a lower bound.

The text output has:

- a header with role, state, creation, finish (`open` while running) and
  `as_of`, the instant the projection was computed;
- attempts, retries, queue wait, execution, total duration, human wait, child
  Jobs and corrections;
- provider errors, lease recoveries and heartbeat failures. The last two have
  no durable source today and are reported as unknown;
- the Job `usage`: tokens in/out, total tokens, cost and measured counts;
- the event count per cause;
- one line per attempt with its attempt id, lease generation, worker,
  provider/model (or `unknown`), state, error code, queue wait, execution, the
  `retry_scheduled` breakdown when recorded (delay, retry-after, jitter,
  capped, source) and its usage.

`--json` emits the same projection; every unknown metric is `null`.

Grouping (`--by`) is not implemented yet: the command takes one Job and
returns its per-attempt breakdown.

### Usage ambiguity

An attempt's usage is attributed from the sealed steps of the Job's lineage
set. A step goes to the attempt that names it in `step_id`; otherwise it goes
to the single **complete** attempt window `[started_at, finished_at]` that
contains its seal time. When two windows overlap, or the only candidate window
is incomplete (the attempt never started or is still running), no attempt
receives the step: each candidate prints `usage_ambiguous=true` and its usage
stays unknown. Usage is never split or counted twice. The Job total is
computed from the whole lineage and is not affected by the ambiguity.

### `pandorx job attempts <job_id> [--json]`

Lists the durable attempt history (`delegation_attempts`), one row per
accepted claim: attempt id, number, lease generation, worker,
provider/model, state, result/error code, claimed/started/finished times, wait
to start, execution, total, lineage and step. A missing provider, model,
worker or code prints `unknown`; a duration without both timestamps is
unknown, never zero. Usage comes from the same projection as `job stats`,
including `usage_ambiguous`.

### `pandorx job events <job_id> [--after <cursor>] [--limit N] [--json]`

Reads the durable lifecycle journal. The text output now appends
`detail=<json>` when the event carries one (for example `retry_scheduled` and
`provider_cooldown_set`); the JSON output already included it and does not
change. `detail` is bounded to 512 bytes, so a consumer must tolerate a
truncated JSON document instead of assuming it parses.

### `pandorx job prune --before <RFC3339> [--apply] [--json]`

Reports what would be removed and writes nothing by default. `--before` is
required; `--apply` deletes the selected rows in one transaction, and running
it again is a no-op.

A Job is pruned only when all of this holds:

- its state is terminal: `done`, `failed`, `cancelled`, `skipped` or
  `expired`;
- its creation, its finish (when recorded) and every event are older than the
  cutoff;
- it is not a row of `delegation_job_groups`;
- it is not a parent in `delegation_child_decisions` (the batch ledger is the
  source of truth of the delegation tree, sealed or open);
- if it belongs to a group, every member of the group is terminal and the
  batch has sealed results.

Open Jobs (`queued`, `running`, `needs_input`, `awaiting_review_approval`,
`cancelling`) are never touched. The prune deletes the Job's journal events,
its attempts and the Job row, and prints the counts. It does not touch
`results_json`, sealed child decisions, `step_records`, or the content columns
(`output`, `question`, `user_answer`).

### `pandorx trace prune --before <RFC3339> [--apply]`

The same dry-run-first contract for `agent_spans`: `--before` is required,
nothing is deleted without `--apply`, and only spans whose `started_at` is
before the cutoff are deleted, in one transaction. It prints
`before=<time> applied=<bool> spans=<n>` and has no `--json`.

### Budgets

JOB-12 measures and reports tokens and cost. It does **not** enforce a
token/cost budget: a hard stop on unknown usage is a policy decision left to a
follow-up unit, and a budget must never block because the usage is unknown.
`budget_lines` is the correction budget and is a different budget; it is not
affected.

## Addendum: Devin CLI provider (DEVIN)

This addendum postdates the historical snapshot above and describes the
`devin` provider as it is wired today. It is not part of the #14 inventory.

Devin CLI (Cognition) is a local terminal agent: the binary is `devin`, the
non-interactive mode is `devin -p -- "<prompt>"`, and it carries its own
session (`devin auth login`). pandorx does not manage Devin credentials.

### Running a flow

```bash
pandorx run --provider=devin --flow=examples/claude-flow/plan.yaml --task="..."
pandorx run --provider=devin:reviewer,planner --flow=... --task="..."
```

`--provider=devin` registers the adapter and `devin:<alias>` registers one
adapter per flow alias, like the other providers.

The adapter (`internal/orchestration/adapters/providers/devin`) invokes:

```text
devin [--model <model>] [-r <session>] --permission-mode <mode> --respect-workspace-trust false -p -- <prompt>
```

- `--model` receives the catalog id without its `devin/` prefix
  (`devin/swe-2` runs `--model swe-2`). An empty model lets Devin use its
  default.
- `--permission-mode` defaults to `bypass` for unattended runs. Devin accepts
  `normal` (alias `auto`), `accept-edits`, `smart`, `dangerous` (aliases `yolo`
  and `bypass`) and `autonomous`, which requires `--sandbox`. `bypass` is only
  acceptable because a Job runs inside an isolated worktree; `autonomous`
  with `--sandbox` is the hardened alternative.
- `--respect-workspace-trust false` skips the workspace-trust prompt, which
  print mode cannot show.
- The prompt travels after `--`, so a prompt that starts with `-` is never read
  as a flag.
- `-r <id>` resumes a session. Devin names its sessions itself (for example
  `brisk-otter`) and print mode does not document returning the id, so the
  adapter only resumes an id the caller already holds: a first turn reports no
  session instead of inventing one.

### Models

`DefaultModelCatalog()` lists three SWE models, prefixed `devin/` so role
resolution routes through the Devin adapter, aligned with `opencode/` and
`junie/`:

| Model id | Recommended roles | Context |
|---|---|---|
| `devin/swe-2` | orchestrator, implementer | 262K |
| `devin/swe-2-1` | orchestrator, reviewer | 262K |
| `devin/swe-2-flash` | implementer, reviewer | 262K |

The `(Gratis)` mark and the $0/$0 prices hold **only while Cognition includes
the SWE family in the plan at no extra cost**: SWE-2 Flash on the Free plan,
and SWE-2, SWE-2.1 and SWE-2 Flash on Pro, Max and Teams. When the family stops
being free, the entries must carry the real price and lose the mark. Frontier
models outside the family are selected with `--model` and have no catalog entry
until they are needed.

The Devin CLI exposes no model-list source in `modelcatalog.Lister`: the
curated catalog is the fallback for Devin, and the screen says the query did
not answer instead of showing an empty list as the truth.

### Failures and rate limits

Devin's print mode reports failures as free text plus an exit status, with no
HTTP code and no structured error. A 429 therefore cannot be proven from the
output: the failure stays an **ambiguous provider error** (`devin: ...`), no
typed `ProviderRateLimit` is raised, and the harness never retries it on a
guess. Timeouts and cancellations keep their own classification.

### Capabilities

The adapter materializes the skills and MCP servers of the role under
`.pandorx/materialized/devin` (0700 directories, 0600 files, command
allowlist, env references never resolved) and projects them ephemerally to
`.devin/skills/<id>/SKILL.md` and `.devin/mcp_config.local.json`, which are
removed after the run. Projection is best effort: a `.devin` that cannot be
written does not break the run. `AGENTS.md` is read natively by Devin and is
never rewritten.

| Provider | Binary | LiveOutput | SessionContinuity | CapabilityRecords | WorkspaceReader | Typed rate limit |
|---|---|---|---|---|---|---|
| `devin` | `devin` | yes | yes | yes | yes | no |
| `claude` | `claude` | yes | yes | yes | yes | no |
| `antigravity` | `agy` | yes | no | yes | yes | no |
| `mcode` | `mcode` | yes | yes | yes | yes | no |
| `codex` | `codex` | yes | yes | yes | yes | no |
| `opencode` | `opencode` | yes | yes | yes | yes | no |
| `junie` | `junie` | yes | yes | yes | yes | no |
| `ollama` | `ollama` | yes | no | yes | yes (via aider) | no |
| `minimax` | API | no | no | yes | no | yes (HTTP 429) |

`gemini` is an HTTP transport of the Gemini API and is not part of this
matrix; it declares `CapabilityRecords` only.

### Known limits

- Tokens and cost are **unknown**, not zero: `-p` documents no structured
  usage and the ATIF export (`--export`) is not parsed yet.
- Live output is the demuxer over the CLI stream; output is also the full
  stdout when the run ends.
- Windows is supported through the `cliexec` process tree, but the CI has no
  Windows leg yet (#172).
- Devin Cloud (`--cloud`, `/handoff`, SSH), Devin Desktop and Fusion are out of
  scope: the worker is local and runs in an isolated worktree.
