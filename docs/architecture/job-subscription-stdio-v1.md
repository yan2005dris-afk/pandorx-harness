# Job subscription STDIO binding v1

Status: WU1 transport/subscription and WU2 checkpoint interaction implemented; not an MCP server

`pandorx job stdio --workspace <path>` binds the application messages in
[`job-subscription-protocol-v1.md`](job-subscription-protocol-v1.md) to local
JSON-RPC 2.0 over newline-delimited JSON on stdin/stdout. Each input line is a
JSON-RPC request with a non-empty string `id`; its `params.request_id` must
match that ID. Every output line is one complete JSON-RPC response or
notification. stdout has protocol frames only; diagnostics go to stderr.
Frames are limited to 1 MiB and writes are serialized. Input is dispatched
sequentially with at most one frame queued. Durable events are polled every
100 ms in batches of at most 1,000; output writes are synchronous and do not
accumulate an unbounded queue.

| JSON-RPC method | Application request | Result / effect |
|---|---|---|
| `jobs/subscribe` | v1 `subscribe`, `job_id`, exclusive non-negative `after_cursor` | A24 `accepted`; then ordered `jobs/event` notifications from the durable feed. |
| `jobs/checkpoint` | v1 `checkpoint` for the subscribed Job | Current state; includes question/options only while it is a human `needs_input` checkpoint. |
| `jobs/answer` | v1 `answer` with text or selection(s) | Reuses `job answer` validation and CAS. `answer_accepted` acknowledges the applied mutation; a later durable event confirms the transition. A runner-start failure is diagnostic only and returns `job_state: queued` with `runner_status: unavailable`; a database close failure after the mutation is also diagnostic only. |
| `jobs/close` | v1 `close` for the subscribed Job | Acknowledges and ends the subscription; the process may accept another subscription. |

Notifications use method `jobs/event` and the A24 v1 `job_event` envelope,
including `subscription_id`; cursor ordering and exclusive resume are those of
the existing global durable feed. An RPC response is correlated by its JSON-RPC
`id`, not by the subsequent event. RPC errors carry the versioned A24 error
envelope in JSON-RPC `error.data` with a stable code.

Only one subscription is active per process. EOF or process-context cancellation
ends the transport and releases the subscription; neither closes, cancels, nor
otherwise mutates the Job. Answer is accepted only for a respondable human
`needs_input` checkpoint and never cancels a Job. Checkpoint question/options are
read from current SQLite state and never copied into durable events. Events do
not include task, output, error, logs, or spans.

At startup the child resolves its workspace and effective SQLite path once;
the initial non-empty `PANDORX_DB` override is honored, and later environment
changes do not redirect an active session. STDIO relies on inherited pipes owned
by the trusted host and the operating-system account boundary; it does not
isolate a hostile process running under the same account.
This local binding does not implement MCP, a network listener, daemon, or replay
for transient activity. Because STDIO has no listener, it introduces no global
process-count cap.