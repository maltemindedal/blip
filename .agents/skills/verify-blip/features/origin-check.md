# Origin check

The handshake is refused with 403 unless `Origin` is on `ALLOWED_ORIGINS`. A missing Origin is refused even with `*`.

## Sub-features

- `origin-missing` returns 403 for a handshake with no Origin.
- `origin-blocked` returns 403 for `http://blocked.test`.
- `origin-allowed` lets an allowed Origin connect.

## How to get to it (user POV)

- Connect to `/ws` from a browser page on another origin, or from a client that sets no Origin.

## Driving it with verify.sh

Preconditions:

- `verify.sh launch` printed `PASS server ready`.

- **Check.** Run `verify.sh relay`. Check `relay.stdout` for both HTTP 403 responses followed by two successful connections.

## Gotchas

- The blocked value is an Origin header only. The client dials the local loopback address in every case. A network failure cannot satisfy a refusal check.
