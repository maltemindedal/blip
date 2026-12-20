# Architecture decisions

These decisions describe the shipped code and the optional restricted deployment.
Keep the identifiers stable. Supersede a decision by linking to its replacement.
See the [implementation overview](overview.md) and [requirement index](../requirements.json).

## ADR-001 · One audience per process

Each process owns an ephemeral broadcast domain. All admitted peers can receive
the same content. There is no message history to restore after a restart. Separate
audiences need separate admission policies and isolated backends. Multiple replicas
behind a load balancer would split delivery. Revisit before promising replay,
cross-process delivery, individual permissions or continuity during replacement.

## ADR-002 · Serialize membership and fan-out

One hub loop orders registry operations. Each recipient gets a bounded queue.
A full queue costs that peer its membership. Further publications from the removed
peer are ignored, even while its writer drains. An enqueue gives no acknowledgement
of receipt. Shutdown stops HTTP admission and waits for hub and client termination
within a deadline. Clients must tolerate lost messages and reconnect with backoff.
Revisit if measured fan-out or loss exceeds the operator's budget.

## ADR-003 · Preserve the v1 wire contract

Prefer text. Reject invalid UTF-8 text with close code 1007. Preserve binary input
compatibility and the existing JSON decoder's semantics. Output is normalized JSON
with LF between records in a batch. Check fast paths against the standard library.
Require a client migration plan before tightening JSON semantics, dropping binary
support or changing framing. See the [API](../reference/api.md).

## ADR-004 · Keep admission outside the binary

Origin checks constrain browsers. The [restricted stack](../guides/deploying-to-production.md#restricted-deployment)
uses a dedicated client CA at the proxy and a private backend network.
Trust includes the proxy, Docker host and network administrators. The operator owns
credential issuance, termination of active sessions, log access and retention.
Revisit before admitting mutually untrusted peers or requiring immediate revocation.

## ADR-005 · Keep the Go module small

Use the Go version in go.mod and Gorilla WebSocket for framing. Keep the hub,
normalizer and validation in Go with the standard library. Check a toolchain or
library update against race, allocation, mutation, fuzz and deployment tests.
Revisit on security advisories, loss of upstream support or a demonstrated protocol gap.

## ADR-006 · Separate verification from distribution

Pin workflow action revisions and base image digests. Review updates and run the
manual candidate checks before distribution. The release owner must verify the
intended platform, notices, inventory, artifact identity and rollback path.
CI does not publish an image or sign releases. Choose a signing identity and
verification policy before public distribution. See [release checks](../guides/building-and-releasing.md#release-checks).
