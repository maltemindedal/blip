# Blip

## Verify

- During edits run `go test -race ./...`. Before handoff run
  `.agents/skills/verify-blip/scripts/verify.sh all`. Read the exit status
  and report every failure and skip. Use `make install-tools` for lint
  built with this Go version. CI also checks examples, notices and images.
- For image or proxy changes build `docker build -t blip:dev .` and run
  `bash scripts/check-deployment.sh blip:dev`. Run `make clean`, `make all`,
  `make ci-local` or `make release` only when requested. They remove the
  build directory.
- Before adding or renaming tests see [testing](docs/guides/testing.md).
  Guard tests need mutants. Use `startTestHub` and `newTestService`.
  Give each integration lifecycle test a distinct default port and use
  the address returned by `startService`.

## Easy to miss

- Read [the lifecycle](docs/architecture/overview.md) before changing
  hub ownership or shutdown. Only the run loop owns the client map.
  Every register, unregister, publish and write-pump wait needs a quit
  path. Bound every other blocking wait.
- A missing Origin gets 403 even with `ALLOWED_ORIGINS=*`. Split coalesced
  frames on `\n` before parsing JSON. Delivery to peers is best effort.
  Keep JSON byte-identical to `encoding/json`. See the [API](docs/reference/api.md)
  and [hardening guide](docs/guides/security-hardening.md) for wire and limit changes.
- Keep broadcast, rate limiting and origin checks allocation-free. Canonical
  normalization allocates once. Benchmarks alone do not assert these budgets.
  Guard per-message logging with `debugEnabled()` before building arguments.
  Warn once per episode for repeatable client errors. Update the alert table
  with any log message change.
- Add settings or logs only when requested. Keep the dependency set to
  Gorilla WebSocket and its indirect `x/net` dependency. For dependencies,
  tools, CI or Docker review the pending decisions in PR #17 section 7.
  Pair repo-only skills with relative Claude links.

## Review

Keep [requirement IDs](docs/requirements.json) stable and update assertions
and docs together, including the constants and performance tables. Consult
[decisions](docs/architecture/decisions.md) for scope. Keep independent work
in separate checkouts and coordinate shared contracts and lifecycle changes.

Use a conventional type and capitalized imperative subject. Explain why.
A bug fix starts its body with `BUG FIX`, names the introducing commit when
known and includes a regression that failed before the fix. Add review fixes
as new commits. Use the PR template with exact commands and results. Check
the job log before attributing a failure to the platform.
