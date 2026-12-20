# Message relay

A message sent to `/ws` reaches every other connected client, normalized to exactly `{"content":...}`. The sender does not get its own message back.

## Sub-features

- `relay-fanout` delivers the message to both other clients.
- `relay-normalize` drops unknown fields and escapes `<`, `>` and `&` as `encoding/json` does.
- `relay-no-echo` means the sender receives nothing.

## How to get to it (user POV)

- Open `/test` in two tabs, or connect two WebSocket clients to `/ws` with an allowed `Origin`.

## Driving it with verify.sh

Preconditions:

- `verify.sh launch` printed `PASS server ready`.

- **Relay.** Run `verify.sh relay`. Each receiver must get exactly one normalized JSON object in a text frame. The sender and both receivers must each time out on a one-second read. A duplicate in the same frame or a following frame fails the check. A disconnect fails the check.
- **Proof.** `relay.stdout` and the `client registered` lines in `server.log`.

## Gotchas

- Queued messages are packed into one frame separated by `\n`. The client sends one message, so it reads one frame.
- The verifier configures a burst of two for the separate [limits](./limits.md) check.
