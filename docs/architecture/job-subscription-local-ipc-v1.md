# Job subscription local IPC v1

Status: A25 STDIO binding and Unix broker implemented; Windows named-pipe broker/client in progress, native integration CI pending

This document describes the local transports for the versioned subscription
contract in [`job-subscription-protocol-v1.md`](job-subscription-protocol-v1.md)
and the existing STDIO binding in
[`job-subscription-stdio-v1.md`](job-subscription-stdio-v1.md). Both transports
reuse the A25 dispatcher, framing, event feed, cursor semantics, and job
operations; local brokers do not define a second protocol.

## Explicit broker lifecycle

Start the broker only when a host explicitly requests it:

```text
pandorx job broker --socket <private-directory>/jobs.sock [--workspace <path>]
```

The command has no default socket and does not start a daemon automatically.
It resolves the workspace and effective `PANDORX_DB` path once before opening
the listener; later environment changes cannot redirect that process. The
socket parent must already exist, be a real directory owned by the current OS
user, and have mode `0700`. The endpoint creates a private socket, removes only
a verified stale socket owned by that user, and authenticates accepted peers
against the same OS user ID. This is an account boundary, not isolation from
another process running as the same user.

Windows uses an explicit named-pipe endpoint instead:

```text
pandorx job broker --pipe \\.\pipe\pandorx-jobs [--workspace <path>]
```

The Windows command has no default pipe and does not start a daemon. Its eight
exclusive instances use the current account as owner, a protected DACL with
only the approved stream rights, and `PIPE_REJECT_REMOTE_CLIENTS`. The client
checks the pipe owner and DACL before using the connection. These controls
enforce an account boundary, not executable identity or isolation from another
process running as the same user. The CLI process owns the listener and exits
when its context is cancelled. It does not create, manage, or persist client
cursors. Clients supply their own exclusive `after_cursor` on each subscription.

## Client cursor and delivery

The Unix and Windows clients use the existing A25 `jobs/subscribe` request and
`jobs/event` notifications. They validate the protocol version, subscription,
Job ID, and strictly increasing global cursor. A filtered Job feed may have
valid gaps; the client resumes exclusively after the cursor of the last event
accepted by its consumer.

The client stores only that numeric cursor in a private `job-cursors` directory
adjacent to the effective database. Its identity includes the canonical
workspace and database paths, Job ID, protocol/version, and filter. The
directory and cursor file are owned by the current OS user with modes `0700`
and `0600`; updates use a synced temporary file and atomic rename. Missing
state starts at cursor zero. Corrupt, inaccessible, or insecure state is an
error and is never silently reset. No event payload is persisted and no
database migration is required.

Cursor persistence occurs only after the consumer returns success. A failure
or process exit between delivery and persistence can redeliver that event
(at-least-once delivery); it cannot silently skip an unconfirmed event. On a
socket interruption the client reconnects from its latest durable cursor.
Cancellation or close ends only the local client session and does not answer,
pause, cancel, or otherwise mutate the Job.

## Connection behavior and resource bounds

Each accepted connection has an independent A25 session and dispatcher. At
most eight sessions are active; additional accepted connections are closed.
The session preserves A25 framing and processing limits: newline-delimited
JSON-RPC frames are at most 1 MiB, at most one input frame is queued, durable
events are polled every 100 ms in batches of at most 1,000, and writes are
serialized. Each frame has a 30-second read deadline beginning when its read
starts, and a blocked write is bounded by a five-second deadline; a client
exceeding either deadline loses only its connection. These limits prevent slow
clients from blocking the accept loop or other sessions and bound per-connection
buffering.

EOF, an explicit A25 `jobs/close`, a timeout, or a connection error releases
only that session. None cancels, pauses, answers, or otherwise mutates the Job.
The broker does not alter STDIO behavior, method names, IDs, event envelopes,
cursor ordering, or `jobs/answer` effects. A connection is not a durable cursor:
reconnection and cursor persistence remain client responsibilities.