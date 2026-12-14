# Codex host probe for A26

This experiment tests Codex CLI's MCP STDIO host behavior. It is not a production server and does not connect to Pandorx databases. A25's `pandorx job stdio` is a custom JSON-RPC/NDJSON protocol, not MCP, so it must not be registered directly as a Codex MCP server.

## Build in an isolated temporary directory

From a clean Pandorx worktree:

```sh
A26_TMP_DIR=$(mktemp -d)
go build -trimpath -o "$A26_TMP_DIR/probe" ./experiments/codex-host-probe
```

Keep the printed directory path in the current shell. It holds only the probe binary, synthetic trigger files, and JSONL diagnostics. Start Codex from the trusted Pandorx checkout using per-invocation configuration overrides; this does not edit `~/.codex/config.toml`:

```sh
codex -C "$PWD" \
  -c "mcp_servers.a26_host_probe.command=\"$A26_TMP_DIR/probe\"" \
  -c "mcp_servers.a26_host_probe.args=[\"--event-file\",\"$A26_TMP_DIR/event\",\"--notify-file\",\"$A26_TMP_DIR/notify\",\"--log-file\",\"$A26_TMP_DIR/probe.jsonl\"]" \
  -c 'mcp_servers.a26_host_probe.tool_timeout_sec=90' \
  -c 'mcp_servers.a26_host_probe.startup_timeout_sec=15' \
  -c 'mcp_servers.a26_host_probe.default_tools_approval_mode="approve"'
```

If this Codex version rejects a configuration override, stop and record that exact error. Do not fall back to editing global config. The host may also load other already-configured MCP servers; tell the agent to use only `a26_host_probe` for this experiment and record that condition.

## S1: process lifetime in one TUI session

In the TUI, ask: “Use only `a26_host_probe`. Call `probe_state` and report its PID and start time.” After the turn completes, send a second user message in the same TUI session asking for `probe_state` again. Compare `pid` and `started_at` in both tool results and `probe.jsonl`. Repeat once more after a `wait_for_probe_event` call. Record whether the TUI session stayed open and whether the MCP process PID changed.

## S2: response to an event while a call is pending

Ask Codex: “Use only `a26_host_probe`. Call `wait_for_probe_event` with `timeout_ms` 60000 and wait for the synthetic event.” While the tool call is visibly pending, use a second terminal in the same machine:

```sh
printf 'synthetic-event-1\n' > "$A26_TMP_DIR/event"
```

Record whether the MCP tool result reaches the same active turn, whether Codex continues without a new TUI/process launch, and whether the PID remains the same. The event is synthetic; it does not represent a real Job.

## S3: notification while no tool call is pending

Wait until Codex has finished its turn and the TUI is idle. Then, from the second terminal:

```sh
touch "$A26_TMP_DIR/notify"
```

Wait 15 seconds without sending a user message. Record separately: (1) whether `probe.jsonl` says `idle_notification_sent`; (2) whether the Codex host displays/logs anything; and (3) whether a new assistant turn or model activity starts. Only (3) counts as the host waking the agent. A still-running probe process or a received/logged notification alone does not count.

## Evidence to record

- `codex --version`, date, local CLI TUI surface, and whether the TUI stayed open across turns.
- PID/start time and relevant timestamps from the MCP tool results and `probe.jsonl`.
- Whether each event reached a pending call, whether an idle notification was sent/observed, and whether a new model turn began without user input.
- Repeat S1-S3 three times where possible. Mark a result `inconclusive` if Codex exposes no observable signal for host receipt or turn scheduling.
- Record the exact configuration error and stop if the server does not initialize. Do not imply that results apply to Codex Desktop, IDE, Cloud, Agents API, or other hosts.

## Observed result (Codex CLI TUI, 2026-12-14 UTC)

One run was completed in an interactive TUI session. The host banner reported Codex `v0.177.4`; the earlier `codex --version` output during setup reported `codex-cli 0.177.3`, so the installed version string and TUI banner differed. The command-line overrides initialized the probe without editing global configuration. The TUI was started with the user's existing MCP configuration also available; the experiment prompt restricted tool use to `a26_host_probe`.

- **S1, same-session process lifetime: observed.** Three `probe_state` calls across separate turns (before and after the pending call) returned PID `32052` and `started_at` `2026-12-14T02:08:49.191917623Z`. The TUI stayed open. The JSONL log recorded all calls under that PID.
- **S2, event for pending call: observed.** `wait_for_probe_event(timeout_ms=60000)` began at `02:11:06.069Z`; after writing `synthetic-event-1` to the event file at about `02:11:08Z`, the same call returned that payload at `02:11:08.188Z`, with PID `32052`. Codex completed the active turn without restarting the TUI.
- **S3, idle notification: sent, no wake-up observed.** After the turn was idle, the probe logged `idle_notification_sent` at `02:11:18.693Z`. No new model turn or visible TUI activity appeared during the following 12 seconds. A later user message did start another turn and `probe_state` again returned PID `32052`. This is a single observation; it does not establish behavior across other versions or hosts.
- **S4, measured fallback:** keep a bounded MCP tool call pending while awaiting the event. This successfully delivered the synthetic event into the active turn. The experiment did not test production job notifications, cancellation semantics, or a full polling policy.
- **S5, isolation:** only synthetic text and files under `/tmp/pandorx-a26.dHPmHT` were used. The probe was launched with per-invocation `-c` overrides. No global Codex config, Pandorx database, or production source was changed. The TUI required execution outside the sandbox because its startup failed with a read-only filesystem error inside it.

The result supports a design where the host keeps an explicit bounded wait/poll active to receive events. Do not rely on an unsolicited server notification alone to schedule agent work based on this one TUI run.

## Cleanup

Exit Codex and confirm the probe process ended. Inspect the value of `A26_TMP_DIR`; remove only that exact temporary directory when its contents are no longer needed. No repository or global Codex configuration cleanup is required.
