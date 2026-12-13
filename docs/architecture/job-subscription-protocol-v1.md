# Job subscription protocol v1

Version: 1.0
Observed base: `develop` at `ddd09e387e9897e205b7e512ec8c53aa709babd7`
Status: proposed contract; no runtime implementation

## Purpose and observed boundaries

This document defines a transport-independent, versioned message contract for
future consumers of durable Job lifecycle events. It does not define or imply
an IPC server, socket, HTTP endpoint, daemon, or other transport.

The following are observed in this repository:

- `delegation_group_events` stores Job lifecycle events and group events in one
  durable feed. A Job state event is appended in the same SQLite transaction
  as its state compare-and-set.
- The cursor is global across the feed. A Job subscription filters by Job ID,
  returns matching events in ascending cursor order, and interprets the cursor
  exclusively (`cursor > after`). Filtered streams may therefore have gaps.
- The feed currently has no pruning. The existing contract does not guarantee
  replay of data outside this feed.
- `pandorx status --watch` emits changed current-status snapshots, which can
  include best-effort activity text from logs. `--follow-checkpoints` follows
  durable events by cursor and can attach the current question while a Job is
  still at `needs_input`; that question is current state, not durable event
  content.
- The inspected CLI exposes these local commands, not a first-party
  subscription transport.

These observations are documented in
[`job-event-activity-log-contract.md`](job-event-activity-log-contract.md) and
implemented by `cmd/pandorx/status_watch.go` and
`cmd/pandorx/status_cmd.go`. The message shapes and compatibility rules below
are proposals for future consumers; they are not current runtime behavior.

## Proposed v1 envelope

Every message has a protocol name, integer version, and type:

```json
{
  "protocol": "pandorx.job-subscription",
  "version": 1,
  "type": "subscribe"
}
```

Receivers reject an unsupported protocol or version with a stable error code.
Within v1, new optional fields may be added without changing existing field
meaning; changing required fields or semantics requires a new version. A v1
receiver ignores unknown optional fields and rejects an unknown message type.
These rules are proposed and have no existing implementation to constrain
them.

### Subscribe request

The request contains `request_id`, `job_id`, and a non-negative integer
`after_cursor` represented as a JSON integer in the signed 64-bit range. The
cursor is exclusive; implementations must preserve its exact value rather
than round it through a lossy number representation. Use `0` to request all
retained matching events; to resume, use the cursor of the last matching event
actually received. Do not advance to an unseen global cursor, because other
Jobs can occupy the gaps in a filtered stream.

### Accepted response

An `accepted` response correlates to `request_id` and identifies the
subscription and Job. Its `after_cursor` is the accepted exclusive starting
position. Acceptance means only that the proposed subscription request was
accepted; it does not confirm that the Job changed state, that an event was
already delivered, or that a Job operation was performed.

After the response, the proposed subscriber reads retained matching rows from
the durable feed where `cursor > after_cursor`, then continues following that
feed. It emits them in ascending cursor order, including rows committed while
the subscription was being established. The acknowledgement itself does not
stand in for any of those events.

### Durable event

A `job_event` contains a durable `job_state` record, including the global
cursor, Job ID, from/to state, actor, cause code, lease generation, and event
timestamp. The event, not the accepted response, confirms the recorded
transition. Deliver matching events in ascending cursor order; cursor gaps are
valid. Consumers persist the cursor only after receiving the corresponding
event and reconnect with that exclusive cursor.

Do not include task text, output, error, logs, spans, heartbeat snapshots,
activity text, or checkpoint question text. In particular, do not copy the
current question that `status --follow-checkpoints` may attach to a live
checkpoint into this durable event envelope.

### Errors and cursor checkpoint

Errors use stable machine-readable codes and do not require free-form detail.
V1 defines `unsupported_version` and `invalid_cursor` (including a negative
cursor); other codes must be added explicitly to this contract. Do not invent a
`cursor_expired` error while the existing feed has no pruning policy.

A cursor checkpoint is the last matching event cursor the client actually
received. It is client-side resume state, not a second journal or a promise to
replay logs or other transient data.

### Close and disconnect

An explicit transport close or a client disconnect ends only that client's
subscription. It does not cancel, pause, or otherwise mutate the Job. Job
cancellation is a separate operation and is outside this contract.

## Fixtures

The JSON fixtures under
[`fixtures/job-subscription/v1/`](fixtures/job-subscription/v1/) illustrate a
request, acceptance, durable event, protocol error, and exclusive resume
cursor. Their identifiers and timestamps are synthetic. They are examples of
the proposed contract, not captured runtime messages.

## Compatibility, retention, and security limits

The cursor belongs exclusively to the existing durable feed and retains its
global ordering and exclusive interpretation. The protocol does not create a
parallel event store, retention policy, or replay facility. Under the current
implementation, retained feed rows are not pruned; this observation does not
extend to logs, spans, output/error, or status/activity snapshots.

Only lifecycle metadata needed to represent a durable state transition may
cross this contract. Do not serialize sensitive execution content. No runtime
interoperability or transport behavior is claimed until an implementation and
its tests exist.