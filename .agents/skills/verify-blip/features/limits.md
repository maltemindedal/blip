# Rate and size limits

The verifier sets a 100-byte payload limit and a two-token bucket that refills over two seconds.

## Sub-features

- `limit-size` delivers exactly 100 bytes and closes the sender with code 1009 at 101 bytes. The receiver must stay silent until its deadline.
- `limit-rate` delivers the first two messages, drops the third and delivers a marker after refill on the same pair.

## How to get to it (user POV)

Send JSON with 86 then 87 ASCII characters in `content`. On a fresh connection, send three small messages immediately, wait two seconds and send another.

## Driving it with verify.sh

Run `verify.sh launch`, `verify.sh limits` and `verify.sh cleanup` with the same run ID. Inspect `limits.stdout` for sizes, the close code and the received messages.

## Gotchas

- JSON punctuation adds 14 bytes. The verifier overrides the server defaults.
- Tokens refill continuously. The third send must precede the first refill. The receiver splits coalesced frames at newlines and checks the exact sequence through the marker.
