# pandorx

> Multi-provider agent orchestrator with its own receipt-driven governance contract.

pandorx is a Go harness that coordinates multiple coding-agent CLIs (Claude
Code, Antigravity, OpenCode, Aider, ...) through **typed roles** with a
**bounded correction cycle**, emits immutable **step records** per
provider invocation, and seals a **`pandorx.review-receipt/v1`** terminal
artifact at the end of every flow.

It is the only piece in the multi-agent landscape that takes the
**process discipline** of `gentle-ai` (lineage authority, bounded correction,
provenance-aware compaction) and rebuilds it on top of **multi-provider
role assignment** — orchestrator on Claude Opus, implementer on GPT-4,
reviewer with four lenses on Gemini, etc.

## Why

A multi-agent workflow without receipts is a pile of streams. pandorx makes
every step auditable:

- every provider invocation is hashed and chained into a lineage
- the reviewer runs **four lenses** (Risk / Resilience / Readability /
  Reliability) per pass, each as its own step record
- one bounded correction round is allowed per review pass, capped by
  `MaxCorrectionChangedLines = 200`
- the lineage is append-only; failures fail closed
- the terminal receipt validates against
  `gentle-ai/contracts/review-integration/v2/schemas`

## Status

`v0.1` — vertical MVP. One end-to-end flow (`orchestrator → implementer →
4-lens reviewer`) emitting gentle-ai-compatible receipts. Providers available
today: Claude Code (`claude`), Antigravity (`agy`), OpenCode (CLI and Zen
API), Devin CLI (`devin`), Gemini, MiniMax and Codex. Aider is registered as a
supported agent.

## Requirements

- **Go 1.27** or newer (`go version`).
- **git**.
- At least one coding-agent CLI on your `PATH`, for example `claude`, `agy`,
  `opencode`, `devin`, `codex` or `aider`. `pandorx agent detect` reports which
  ones it finds.
- An API key only for the HTTP providers you plan to use (see
  [Configuration](#configuration)).

## Installation

```bash
# build from source
git clone https://github.com/yan2005dris-afk/pandorx-harness.git
cd pandorx-harness

# build into ./bin and install the binary into ~/.local/bin
go build -o bin/pandorx ./cmd/pandorx
install -m 755 bin/pandorx ~/.local/bin/pandorx

pandorx version
```

`./bin/pandorx` is only the destination of the build step; everything after
install runs as `pandorx ...`. Run the test suite with `go test ./...`.

### Clean-install test

To verify that pandorx builds and installs cleanly on a fresh machine with no prior configuration, hidden dependencies, or host state, run the reproducible Docker-based test suite:

```bash
./scripts/clean-install-test.sh
```

This script builds a multi-stage Docker image from a clean checkout, runs two isolated variants (`no-agents` and `with-agents` with pinned versions of `claude` and `opencode`), and exercises the documented commands (`pandorx version`, `pandorx agent detect`, `pandorx setup`, `pandorx apply --dry-run`, and `pandorx sync --dry-run`) with an empty `HOME` and no host mounts. Note that `pandorx setup` is an interactive TUI designed for a terminal with user interaction; running it in non-interactive verification documents the manual interactive check while confirming `--help` runs cleanly.

#### Lightweight alternative without Docker

If Docker is unavailable, you can isolate machine-wide and project state using temporary directories:

```bash
TMP_HOME=$(mktemp -d)
TMP_PANDORX=$(mktemp -d)

HOME="$TMP_HOME" PANDORX_HOME="$TMP_PANDORX" ./bin/pandorx version
HOME="$TMP_HOME" PANDORX_HOME="$TMP_PANDORX" ./bin/pandorx agent detect
HOME="$TMP_HOME" PANDORX_HOME="$TMP_PANDORX" ./bin/pandorx apply --dry-run
HOME="$TMP_HOME" PANDORX_HOME="$TMP_PANDORX" ./bin/pandorx sync --dry-run

# Clean up temporary state
rm -rf "$TMP_HOME" "$TMP_PANDORX"
```

## Configuration

pandorx keeps machine-wide state under `~/.pandorx/` (override with
`PANDORX_HOME`) and project state under `.pandorx/` in each workspace.

### 1. Guided setup

```bash
pandorx setup
```

An interactive TUI that detects the agents on the machine, then walks through
provider credentials, the roles of the catalog, skills, MCP servers, models
and the authorization to delegate. Run `pandorx sync` later to refresh the
configuration of agents that are already installed, without repeating the
setup.

### 2. API keys

```bash
pandorx config set-key claude     # also: gemini, openai
pandorx config unset-key claude   # also: minimax
pandorx config list-models        # supported models, pricing, suggested roles
```

Providers also read these environment variables:

| Variable | Used by |
|---|---|
| `ANTHROPIC_API_KEY` | Claude |
| `OPENAI_API_KEY` | OpenAI / Codex |
| `GEMINI_API_KEY`, `GOOGLE_API_KEY` | Gemini |
| `OPENCODE_API_KEY`, `OPENCODE_ZEN_API_KEY` | OpenCode Zen API |
| `MINIMAX_API_KEY` | MiniMax |
| `PANDORX_HOME` | root of the machine-wide state |
| `PANDORX_DB` | path of the capability database |

CLI-based providers (`claude`, `agy`, `opencode`, `devin`, `codex`) use their
own login; authenticate them with their own tools first (`devin auth login` for
Devin).

Devin CLI runs non-interactively as `devin -p -- "<prompt>"`. The adapter passes
`--model` (the catalog id without its `devin/` prefix), `-r <session>` only for a
session id it already holds, `--permission-mode bypass` by default (an alias of
`dangerous`; only acceptable inside an isolated Job worktree) and
`--respect-workspace-trust false`. The catalog lists the free SWE family
(`devin/swe-2`, `devin/swe-2-1`, `devin/swe-2-flash`, 262K context) marked
`(Gratis)` with $0 only while Cognition includes it in the plan; other Devin
models are selected with `--model` and have no catalog entry. Devin's print mode
exposes no HTTP status, so a rate limit stays an ambiguous failure and is never
retried on a guess. The full flag reference and the capability matrix are in
[the CLI inventory](docs/pandorx/cli-configuracion-estado.md#addendum-devin-cli-provider-devin).

### 3. Publish skills to your agents

```bash
pandorx apply --dry-run   # see what would be published
pandorx apply             # publish the skills of the chosen roles
pandorx apply --verify    # check that what the manifest says is really there
pandorx apply --revert    # remove only what pandorx published
```

### 4. Delegation

```bash
pandorx delegation status
pandorx delegation allow   # add --global for the machine-wide policy
pandorx delegation deny
pandorx delegate --role implementer --task "add a /ping endpoint"
pandorx delegate --role implementer --task "add a /ping endpoint" --events  # stream progress per step
```

Inspect a delegated Job's durable history:

```bash
pandorx job stats <job_id>       # per-Job and per-attempt metrics
pandorx job attempts <job_id>    # durable attempt history
pandorx job events <job_id>      # lifecycle journal, with event detail in text
```

`job stats` and `job attempts` print `unknown` (JSON `null`) for a metric that
was not measured, never `0`; a measured zero still prints `0`. Per-attempt
usage is marked `usage_ambiguous` when attempt windows overlap or are
incomplete, and is then unknown instead of split.

History is kept until you prune it. `job prune` and `trace prune` require
`--before <RFC3339>`, are dry runs by default and only delete terminal history
older than the cutoff with `--apply`; see
[the CLI inventory](docs/pandorx/cli-configuracion-estado.md) for what each one
protects.

## Quick start

```bash
# initialize the current directory (runs the 8-stage architecture interview;
# add --bare to skip it)
pandorx init

# run the example flow (uses Claude Code)
pandorx run --flow=examples/claude-flow/plan.yaml --task="add a /ping endpoint"

# inspect the lineage
pandorx lineage show <lineage_id>

# re-run only the review lenses over a stored lineage (the work is already there)
pandorx lineage review <lineage_id>
```

## Database CLI (SQLite)

`pandorx db` supports existing SQLite only (`execute`, `search-objects`); use DBHub as an external MCP server for other engines. Writes require `--allow-write`.

## External MCP servers

Pandorx does not expose an MCP server. Configure external servers directly in
your agent's MCP settings. For databases, use the official DBHub package:

```json
{
  "mcpServers": {
    "dbhub": {
      "command": "npx",
      "args": [
        "-y", "@bytebase/dbhub@latest", "--transport", "stdio",
        "--dsn", "${DATABASE_URL}"
      ]
    }
  }
}
```

For a smoke test without credentials, use the bundled demo database:

```bash
npx -y @bytebase/dbhub@latest --transport stdio --demo
```

Client-specific setup and transport options are in
the [DBHub installation guide](https://github.com/bytebase/dbhub/blob/main/docs/installation.mdx)
and [command-line reference](https://github.com/bytebase/dbhub/blob/main/docs/config/command-line.mdx).

## Knowledge and memory

```bash
pandorx sync-docs                       # cache docs of the detected dependencies
pandorx search-knowledge "<question>"   # local cache -> Context7 -> community
pandorx memory search "<query>"         # project memory and lineages
```

## Capability catalog

Capabilities are stored in the workspace database under `~/.pandorx/projects/`
(override with `--db` or `PANDORX_DB`; add `--global` for the machine-wide
catalog). Register definitions using the domain YAML/JSON
fields, then inspect deterministic JSON output:

```bash
pandorx capability skill register --file skill.yaml
pandorx capability mcp-server register --file server.json
pandorx capability profile register --file profile.yaml
pandorx capability skill list
pandorx capability profile show coding-agent
pandorx capability skill update --file skill-v2.yaml
pandorx capability mcp-server delete obsolete-tools
pandorx capability profile delete old-profile
```

MCP credentials must remain references such as `env://GITHUB_TOKEN`,
`keychain://github-token`, or `secret://github-token`; raw secrets are
rejected during registration.

## Architecture

Bounded contexts organized **by business capability**, not by technical layer.
See [ADR 0020](docs/decisions/0020-modular-packages-by-capability.md), which
supersedes
[ADR 0013](docs/decisions/0013-folder-structure-bounded-contexts.md).

```
cmd/pandorx/                CLI entrypoint
internal/
  orchestration/            flows, review lenses, lineage, receipts
    <types>.go              the pure types of the context
    run_flow/               a use case: its port + its service
    report/ seal_receipt/ show_lineage/ verifier/ apply_skills/
    adapters/               every adapter of this context, by technology:
                            providers/{claude,gemini,minimax,antigravity}/
  governance/               configuration, capabilities, profiles
    <types>.go
    manage_capabilities/    a use case: its port + its service
    manage_config/          a use case: its port + its service
    adapters/fs/            the filesystem adapters
  project/                  the memory of the project: decisions, work log
    <types>.go
    inspect/ profile/ wizard/ worklog/     the use cases
    adapters/               bbolt/ fs/ terminal/ orchestrator/
  agents/                   registry of the external coding agents
    <types>.go              one package: the registry and its detection
    adapters/               fs/ host/
  chat/                     chat sessions
    <types>.go              one package: the session
    adapters/bbolt/
  workspace/                workspace initialization
    <types>.go              one package: the initializer
    adapters/fs/
  shared/                   minimal shared types and the bbolt platform
```

Two rules carry the layout: **a port is declared where it is consumed**, next
to the use case that needs it, and **every adapter of a context lives in that
context's `adapters/` drawer**, in a folder named after the technology, with
its type named `<Thing><Technology>`.

`internal/harness` (the in-process coding agent) is the next context, added
by the agent phase.

## Interoperability

pandorx owns its receipt schema. It continues to use compatible identifiers for
the separate correction-plan and lens-context integration contracts:

| Pandorx type | Schema id | gentle-ai equivalent |
|---|---|---|
| `Receipt` (terminal) | `pandorx.review-receipt/v1` | Native Pandorx contract |
| `Finding` | `f_<16 hex>` ids, same shape | `gentle-ai/reviewtransaction/finding.go` |
| `Lens` set | `review-risk` / `review-resilience` / `review-readability` / `review-reliability` | `gentle-ai/reviewtransaction/supportedLenses` |
| `MaxCorrectionChangedLines` | `200` | `gentle-ai/reviewtransaction.MaxCorrectionChangedLines` |

`pandorx` deliberately uses a **subset** of gentle-ai's contract surface;
fields that only matter for human-driven code review (Release evidence,
RiskLevel for production deployment) are optional in pandorx and unset by
default.

## License

Licensed under the [Apache License, Version 2.0](LICENSE).
