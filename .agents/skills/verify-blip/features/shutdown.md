# Graceful shutdown

The verifier sends SIGTERM to its own Blip child while two clients are connected.

## Sub-features

- Both clients exchange a readiness message and remain registered when shutdown starts.
- Both sockets disconnect, the listener refuses TCP connections and the process exits zero.

## How to get to it (user POV)

Connect two clients, relay a message, then terminate the server with SIGTERM while leaving both clients open.

## Driving it with verify.sh

Run `verify.sh shutdown` with a fresh run ID or use `verify.sh all`. Check `shutdown.stdout`, `shutdown.exit`, `server.exit` and `server.log`. The hub must log closing two clients, and the server must log `server stopped gracefully`.

## Gotchas

A read timeout does not establish a disconnect. Shutdown can yield unexpected EOF (1006). A forced kill or missing or mismatched PID file fails the check. The launching shell must wait for the child, so a separate `stop` cannot prove its exit status.
