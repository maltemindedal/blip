# Choosing checks for a change

From the repository root, before and after edits, supply the integration ref you have fetched.

```sh
python3 -I .agents/skills/verify-blip/scripts/plan.py origin/main
```

This read-only advisory prints paths, reasons and commands. It compares HEAD to its merge
base with the ref, then includes staged, unstaged and non-ignored untracked paths. Deletions
and both ends of renames count. A missing ref or ambiguous history stops the plan with an
error. Use a full ref or commit ID to resolve a name collision. The planner disables clean
filters for the working tree diff, so filtered files can appear as extra changes.
Review the diff yourself, including ignored local settings and changes to callers.
Run suggested commands only in a trusted checkout. If planning fails, use the full gate.

## Focused iteration

- Documentation and Go test names reach `test/repocheck`. Integration helpers affect
  the whole socket suite. Server tests and `internal/mutation` travel together because
  the harness edits server sources and runs selected guards without the race detector.
- Changes to `cmd/server`, the embedded test page or server code need the whole Go
  suite and a live relay. Follow [startup and shutdown](../architecture/overview.md)
  from config and routes through the hub, pumps, cancellation and drain failures.
  Compare JSON bytes and newline batching with the [API](../reference/api.md).
  Check environment examples, Compose and alerts against config and log changes.
- Shared inputs such as `go.mod`, tooling and unknown paths also select the full suite.
  This is a map of today's flat packages. Revisit it when dependencies change.
  Exercise the planner with `python3 -I .agents/skills/verify-blip/scripts/test_plan.py -v`.
  Go's `./...` skips the hidden skill directory.

For a narrower reproduction, try
`go test -race -shuffle=on -count=1 -v -run '^TestHubShutdownIsIdempotent$' ./internal/server`.
Check that the intended test ran. The integration suite uses ephemeral listeners and
`startService` reserves lifecycle ports over UDP, retrying ten higher on contention.
Use the returned address. Investigate TCP bind errors and run separately from older
checkouts without reservations. Keep native Go parallelism.

## Setup and proof

Inspect `git status`, `git diff --cached` and `git worktree list`. Use a separate trusted
worktree per task. For a baseline, `git worktree add --detach "$tree" "$base"` takes an
unused path and a pinned revision. In each worktree check `go version` against `go.mod`,
`go env GOWORK GOFLAGS GOMODCACHE GOCACHE`, Git, Make, Bash, curl and Python 3.
Reuse compatible tools. For a missing install, set up private binaries once per checkout
in its own shell, keeping the module download cache.

```sh
export GOMODCACHE="$(go env GOMODCACHE)"
export GOPATH="$(mktemp -d)"
export GOBIN="$GOPATH/bin"
export PATH="$GOBIN:$PATH"
go mod download
make install-tools
```

For a bug, run the same regression test and client scenario first on the base, then on
the fix. Use separate fresh run IDs and preserve each across related steps.

```sh
unset BLIP_VERIFY_ARTIFACTS
mkdir -p /tmp/blip-verify
run=$(mktemp -d /tmp/blip-verify/run.XXXXXXXX)
export BLIP_VERIFY_RUN=${run##*/}
verify=.agents/skills/verify-blip/scripts/verify.sh
"$verify" doctor && "$verify" launch && "$verify" health && "$verify" relay
```

Use that run's `server.port` and allowed Origin `http://localhost:<port>` for additional
probes with identical settings, payloads and timing. Always run `"$verify" cleanup`
afterward, including on failure. Compare frames, close codes and `server.log` in
`/tmp/blip-verify/$BLIP_VERIFY_RUN/`. A setup failure cannot reproduce a bug.

## Before a PR

Run the [complete gate](../../AGENTS.md#commands), including the image build when
applicable, and `"$verify" all` with a new run ID. Follow the [PR checklist](../../.github/pull_request_template.md).
Keep commands, both output streams, exits, shuffle seeds, test counts and skips.
A verifier SKIP remains unverified even on exit zero. Distinguish downloaded modules,
compiled packages and `(cached)` results. Use `go test -x` for build commands or
`GODEBUG=gocachetest=1 go test ./test/repocheck` for test cache decisions.
Compare source, environment, flags and toolchain. Rerun affected tests with
`-count=1 -v` for fresh evidence without purging caches.

Give a fresh reviewer the issue, exact revisions, full base diff and raw secret-free
evidence. Ask them to repeat decisive checks and look for missed cases, skips and
stale results. Compare `relay.stdout` with registrations and shutdown in `server.log`.
The probe accepts any sender read error as silence. Distinguish a timeout from a
disconnect and separately exercise disallowed origins, limits and browser interactions
when relevant. Record gaps, reproduce findings and get another review after substantial fixes.

For performance changes alternate base and head runs of
`go test -run '^$' -bench . -benchmem ./internal/server` with the same machine,
toolchain, fixtures and warm caches. Keep samples and compare medians and spread
for ns/op, B/op and allocs/op alongside equivalent output. CI's ten iterations are a
smoke test. The [allocation tests](testing.md#benchmarks) enforce zero for broadcast,
rate and origin checks and one for canonical normalization.
