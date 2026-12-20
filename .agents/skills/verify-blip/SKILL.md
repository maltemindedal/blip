---
name: verify-blip
description: Drive Blip (single-binary Go WebSocket relay) the way three browser tabs do and capture proof. It runs the race tests and lint, launches its own server on a free loopback port, checks / and /test, and relays a message from one real WebSocket client to two others, covering Origin refusal, normalization, sender exclusion, size and rate limits, and SIGTERM shutdown. Use before claiming a Blip change works.
---

# Verify Blip

Users touch Blip through `/ws` (WebSocket JSON `{"content":...}`), `/` (health) and `/test` (browser page). Everything goes through one helper:

```sh
.agents/skills/verify-blip/scripts/verify.sh <doctor|build|test|lint|vuln|launch|health|relay|limits|shutdown|stop|cleanup|smoke|all>
```

Each step prints `PASS`/`FAIL`/`SKIP` lines and ends with `RESULT: PASS`, `RESULT: PASS with SKIP` or `RESULT: FAIL`. The exit code is 0 unless something failed. A SKIP still means that step is unverified.

## Launch

`verify.sh launch` builds `./cmd/server` into the run's work dir. It picks a free loopback port and starts the server with `SERVER_PORT=127.0.0.1:<port>`, `ALLOWED_ORIGINS=http://localhost:<port>` and `LOG_LEVEL=debug`. To exercise boundaries reproducibly, the verifier sets `MAX_MESSAGE_SIZE=100`, `RATE_LIMIT_BURST=2` and `RATE_LIMIT_REFILL_INTERVAL=2` for its server. The server is ready when the log shows `msg="server listening"` and `GET /` returns 200. The PID goes in `server.pid` and the port in `server.port`. Use only this skill's launch. The lifecycle tests default to ports 18082 to 18086 and choose another loopback port on a UDP reservation conflict. For individual steps, export a unique `BLIP_VERIFY_RUN` before launch and reuse it for `health`, `relay`, `limits` and `cleanup`. Run `shutdown` separately with a fresh run ID so it can start and wait for its own process.

## Doctor

`verify.sh doctor` checks that `go env GOVERSION` satisfies `go.mod` (`GOTOOLCHAIN=auto` downloads the right version), that `curl` and `python3` are present, and whether `golangci-lint` is in `$(go env GOPATH)/bin`, where `make install-tools` puts it. It also reports whether this run's server is up.

## Drive

- `test` runs `go test -json -race -count=1` on the client package and then on `-shuffle=on ./...`. Both suites must run tests. Each package that starts or emits named tests must have a final package result. Named skips produce `PASS with SKIP` and include the package and test name. Packages without test files are ignored. Raw JSON events are in `client-test.stdout` and `test.stdout`.
- `lint` runs `$(go env GOPATH)/bin/golangci-lint run --timeout=10m --build-tags=deployment ./... ./.agents/skills/verify-blip/wsclient`. It SKIPs without that binary. A preinstalled lint built with an older Go refuses this module (AGENTS.md).
- `vuln` runs `govulncheck ./...` (CI's govulncheck job) with the govulncheck on PATH or in `$(go env GOPATH)/bin`. It SKIPs without one and needs network for the vulnerability database.
- `health` requires `GET /` to return 200 and `GET /test` to return `text/html`.
- `relay` runs `go run ./.agents/skills/verify-blip/wsclient`, a real gorilla/websocket client.
  - Missing Origin and `Origin: http://blocked.test` each get HTTP 403.
  - Three clients connect with the allowed Origin. The client waits for each address to appear in the registration log.
  - The sender sends `{"content":"<hi> & bye","extra":1}`, and both receivers get exactly `{"content":"\u003chi\u003e \u0026 bye"}`.
  - After delivery, all three sockets must time out on their next read. A second frame fails the check. A disconnect, echo, wrong frame type or unexpected bytes fail the command.
- `limits` uses fresh pairs to check delivery at 100 bytes, close 1009 at 101 bytes, and delivery of messages 1, 2 and a post-refill marker while message 3 is dropped.
- `shutdown` launches a server, exchanges a message, sends SIGTERM with both clients connected and requires two disconnects, TCP refusal, graceful shutdown logs and process exit 0.
- `smoke` runs the shell regressions, client tests and live probes in CI. A named skip fails this step.
- `all` runs doctor, shell regressions, module verification, a read-only tidy diff, the package build, benchmark smoke, test, lint, vuln, launch, health, relay, limits, shutdown and cleanup. The shell regressions use synthetic test events and separate loopback servers to check lost or changed PID files. It stops after doctor if doctor fails.

Go tooling skips directories that start with `.` in `./...`, so the skill names `./.agents/skills/verify-blip/wsclient` explicitly when testing the verifier itself.

Feature recipes are in [`features/README.md`](features/README.md).

## Evidence

Each invocation prints its private directory under `/tmp/blip-verify/`. Set `BLIP_VERIFY_RUN=<id>` to keep steps together in `/tmp/blip-verify/<id>`, or set `BLIP_VERIFY_ARTIFACTS` to override the path. Use different paths for concurrent runs. Commands captured through the script’s `run` helper write `<name>.cmd`, `.stdout`, `.stderr` and `.exit`. The server log is `server.log`, and the response bodies are `health.body` and `testpage.html`. See `relay.stdout`, `limits.stdout`, `shutdown.stdout` and the corresponding stderr and exit files. Shutdown uses the PID held by the launching shell and records the child’s exit status in `server.exit`. A missing or mismatched PID file fails verification even if that child exits cleanly.

## Cleanup

`verify.sh cleanup` stops only the PID in this run's `server.pid`, never anything by name. It removes the work dir (the binary) and keeps the evidence. Forced termination fails verification. A separate `stop` or `cleanup` checks the saved PID against this run's full binary path with `ps` before signalling. If that check fails, it leaves the work directory in place. Process inspection and signalling are separate operations, so use a fresh, private run directory. Only the launching shell can collect its child's exit status.
