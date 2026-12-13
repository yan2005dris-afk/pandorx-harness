# Job events, live activity, and execution details

Pandorx exposes three related views of a Job. They have different persistence
and recovery guarantees; a consumer must not treat one as a substitute for
another.

## Durable lifecycle feed

`delegation_group_events` is the durable feed for Job lifecycle transitions
(`job_state`) and published pull requests (`pr_published`). Lifecycle writers
append the event in the same SQLite transaction as the Job compare-and-set.
The event records identifiers and lifecycle metadata such as the state change,
actor, cause code, lineage, lease generation, and timestamp. It does not store
the Job task text, output, error, log lines, or a `status --watch` activity
snapshot.

The table's cursor is global across its rows, including Job and group events.
Job reads filter on `job_id`; group reads filter on `group_id`. Both return
rows in ascending cursor order and interpret `after`/`cursor` exclusively:
only rows whose cursor is greater than the supplied value are returned. A
filtered stream can therefore contain cursor gaps. Consumers should persist
the last cursor they actually received and request the next page from it.
Page limits are bounded by the repository. The current implementation does
not prune the feed, so retained events can be read after a disconnect by
resuming from a cursor. This is not a promise of replay for data outside this
table, nor a guarantee that a cursor can reconstruct every transient view of a
Job.

Use `pandorx job events <job_id> --after <cursor>` for a Job's lifecycle
history. Group wait reads group events and separately reloads the current Jobs
in that group. Its filesystem watcher is only a wake-up signal; the SQLite
feed and current Job rows are the data. Group wait does not collect logs or
spans into its event stream.

## Live status and activity

`pandorx status --watch` repeatedly loads the current status and emits changed
snapshots. Its JSON records include observation time and may include state,
phase, recent activity text and timestamp, heartbeat health, and review state.
The activity is derived from the current Job summary and a tail of its log; it
is not a durable event with a resumable cursor. A filesystem notification or
database change wakes the watcher, while periodic polling allows it to detect
conditions such as a lost heartbeat that produce no new write. A disconnected
watch can inspect the latest status when it reconnects, but it cannot replay
every intermediate activity snapshot.

`pandorx status --watch --follow-checkpoints` is a distinct mode: it follows
durable lifecycle events by cursor and can attach the current question when a
`needs_input` event is observed while the Job remains at that checkpoint. The
question is current Job state, not historical event payload. It must not be
used to infer old question text after the Job has moved on.

## Logs, output, and spans

Worker log lines are appended best-effort to a per-Job file under the Pandorx
storage root. Status exposes only a bounded recent tail; the current log API
does not provide cursor-based replay. Missing or unreadable logs degrade to an
empty tail. Job `output` and `error` are fields on the current Job record, not
rows in the lifecycle feed.

Agent spans are persisted separately in `agent_spans` and queried by trace ID
in insertion order. Spans may contain input and output text, subject to span
normalization and truncation. The Job event cursor does not page or resume
span history.

## Consumer contract

- Use lifecycle events for durable state-change history and cursor resumption.
- Use status/watch for the latest operational snapshot and best-effort live
  activity.
- Use Job output/error, log tails, and trace spans for execution detail through
  their own interfaces and retention behavior.
- Do not promise that event cursors replay activity, log lines, Job output, or
  spans. Do not copy sensitive execution content into lifecycle events.

These boundaries describe the current implementation. They do not add a new
event store, log replay mechanism, retention policy, or cross-process watch
transport.
