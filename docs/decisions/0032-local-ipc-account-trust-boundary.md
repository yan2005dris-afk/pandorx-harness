# ADR 0032: Local IPC Trusts the Operating-System Account Boundary

- **Status:** Accepted
- **Date:** 2026-12-14
- **Deciders:** Pandorx project owner
- **Work item:** `design-authenticated-local-ipc-transport-a27`
- **Related:** A27 (#53), A24 versioned protocol, A25 STDIO transport

---

## Context

A27 audited the existing `pandorx job stdio` binding. STDIO is appropriate when a trusted host launches Pandorx as a child and owns its inherited streams. A separate local broker may be useful if Studio later needs to connect to an already running runtime, but it would introduce endpoint discovery, lifecycle, authorization, and platform-specific security behavior.

Linux and macOS local sockets and Windows named pipes can expose operating-system peer credentials or enforce access controls. These mechanisms identify an OS account or session. They do not, by themselves, prove that a particular application is the client, nor distinguish applications running under the same account.

## Decision

For a future local broker, Pandorx trusts the selected operating-system account boundary, and a session boundary only where the platform exposes a reliable session identity. Processes authorized as the same account are within the same trust boundary. A27 does not require the broker to distinguish Studio from another process running as that same user.

A broker must authenticate the connecting OS principal using platform-native controls and fail closed when identity or access-control checks fail. A UID, SID, or PID supplied in a protocol message is not authentication. A PID alone is not sufficient evidence of application identity.

Keep the versioned A24 protocol transport-independent and retain the A25 STDIO binding for the parent-host/child-process use case. Do not replace STDIO or make a broker/daemon mandatory unless a separate product requirement demonstrates the need for a client to connect to an already running runtime.

The candidate transport remains Unix domain sockets on Linux/macOS and a local Windows named pipe, subject to a separate implementation plan and native platform validation. The exact endpoint lifecycle, ACLs, limits, and authorization rules are not approved by this ADR.

## Consequences

- The broker can protect against accidental clients and clients outside the authorized OS account/session.
- It does not protect against a hostile application running under the same account. Pandorx must not claim application-level isolation from UID/SID checks alone.
- If a future requirement treats same-account applications as hostile, this decision must be superseded with a platform-specific application-identity design before implementation.
- A25 remains available without a discoverable endpoint for hosts that spawn the CLI directly.
- No broker implementation is authorized by this ADR; a separate PDD must specify lifecycle, endpoint permissions, request authorization, bounds, backpressure, and Linux/macOS/Windows tests.

## Alternatives Considered

1. **Require application-specific identity across all operating systems now.** Deferred: no current requirement identifies how Pandorx should distinguish an approved app, and the OS mechanisms differ. Implementing a weak UID/PID substitute would overstate the guarantee.
2. **Replace STDIO with a broker for every local client.** Rejected: it would add an always-discoverable endpoint and lifecycle/security surface to the simpler spawned-child use case without a demonstrated need.
3. **Treat a protocol field, environment variable, or predictable endpoint name as client authentication.** Rejected: those values do not establish the connecting process's OS identity.

## Sources

- Linux man-pages, `unix(7)`, `SO_PEERCRED`: https://man7.org/linux/man-pages/man7/unix.7.html
- Apple, `getpeereid(3)`: https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man3/getpeereid.3.html
- Microsoft, Named Pipe Security and Access Rights: https://learn.microsoft.com/en-us/windows/win32/ipc/named-pipe-security-and-access-rights
- Microsoft, `GetNamedPipeClientProcessId`: https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-getnamedpipeclientprocessid
- Microsoft, Impersonating a Named Pipe Client: https://learn.microsoft.com/en-us/windows/win32/ipc/impersonating-a-named-pipe-client
