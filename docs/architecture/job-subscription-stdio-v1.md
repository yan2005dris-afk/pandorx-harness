# Job subscription STDIO binding v1

Status: WU1 transport and durable subscription implemented; not an MCP server

`pandorx job stdio --workspace <path>` binds the application messages in
[`job-subscription-protocol-v1.md`](job-subscription-protocol-v1.md) to local
JSON-RPC 2.0 over newline-delimited JSON on stdin/stdout. Each input line is a
JSON-RPC request with a non-empty string `id`; its `params.request_id` must
match that ID. Every output line is one complete JSON-RPC response or
notification. stdout has protocol frames only; diagnostics go to stderr.
Frames are limited to 1 MiB and writes are serialized.

| JSON-RPC method | Application request | Result / effect |
|---|---|---|
| `jobs/subscribe` | v1 `subscribe`, `job_id`, exclusive non-negative `after_cursor` | A24 `accepted`; then ordered `jobs/event` notifications from the durable feed. |
| `jobs/close` | v1 `close` for the subscribed Job | Acknowledges and ends the subscription; the process may accept another subscription. |

Notifications use method `jobs/event` and the A24 v1 `job_event` envelope,
including `subscription_id`; cursor ordering and exclusive resume are those of
the existing global durable feed. An RPC response is correlated by its JSON-RPC
`id`, not by the subsequent event. RPC errors carry the versioned A24 error
envelope in JSON-RPC `error.data` with a stable code.

Only one subscription is active per process. EOF or process-context cancellation
ends the transport and releases the subscription; neither closes, cancels, nor
otherwise mutates the Job. The WU1 binding has no checkpoint-answer or Job
cancellation method. Events do not include task, output, error, logs, or spans.
Checkpoint query and answer are reserved for the separately stacked WU2 PR.
This local binding does not implement MCP, a network listener, daemon, or replay
for transient activity.