#!/usr/bin/env bash
# Drive Blip the way three WebSocket clients do and keep the evidence.
# Usage: verify.sh <doctor|build|test|lint|vuln|launch|health|relay|limits|shutdown|stop|cleanup|smoke|all>
set -uo pipefail
umask 077

HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(git -C "$HERE" rev-parse --show-toplevel)"
if [ -n "${BLIP_VERIFY_ARTIFACTS:-}" ]; then
  ART="$BLIP_VERIFY_ARTIFACTS"
elif [ -n "${BLIP_VERIFY_RUN:-}" ]; then
  ART="/tmp/blip-verify/$BLIP_VERIFY_RUN"
else
  mkdir -p /tmp/blip-verify || exit 1
  ART="$(mktemp -d /tmp/blip-verify/run.XXXXXXXX)" || exit 1
fi
mkdir -p "$ART" || exit 1
ART="$(cd "$ART" && pwd)" || exit 1
echo "artifacts: $ART"
WORK="$ART/work"
BIN="$WORK/blip"
mkdir -p "$WORK" || exit 1
cd "$ROOT" || exit 1

FAILED=0
SKIPPED=0
SERVER_PID=
CLIENT=./.agents/skills/verify-blip/wsclient

run() {
  local name="$1"; shift
  printf '%q ' "$@" > "$ART/$name.cmd"; echo >> "$ART/$name.cmd"
  "$@" > "$ART/$name.stdout" 2> "$ART/$name.stderr"
  local rc=$?
  echo "$rc" > "$ART/$name.exit"
  echo "[$name] exit=$rc  ($ART/$name.*)"
  return "$rc"
}

expect() {
  local desc="$1" file="$2" pattern="$3"
  if grep -qE -- "$pattern" "$file"; then echo "  PASS $desc"; else echo "  FAIL $desc (no /$pattern/ in $file)"; FAILED=1; fi
}

port() { cat "$ART/server.port" 2>/dev/null; }

doctor() {
  echo "repo: $ROOT @ $(git rev-parse --short HEAD) ($(git rev-parse --abbrev-ref HEAD))"
  command -v go >/dev/null || { echo "  FAIL go not on PATH"; return 1; }
  local want; want="$(sed -n 's/^go //p' go.mod)"
  local have; have="$(go env GOVERSION)"
  echo "go: $have (go.mod needs $want; GOTOOLCHAIN=$(go env GOTOOLCHAIN))"
  [ "$have" = "go$want" ] || [ "$(printf '%s\n%s\n' "go$want" "$have" | sort -V | head -1)" = "go$want" ] && echo "  PASS go toolchain satisfies go.mod" || { echo "  FAIL go $have is older than go.mod's $want"; return 1; }
  command -v curl >/dev/null && echo "  PASS curl present" || { echo "  FAIL curl missing"; return 1; }
  command -v python3 >/dev/null || { echo "  FAIL python3 missing"; return 1; }
  local gl; gl="$(go env GOPATH)/bin/golangci-lint"
  [ -x "$gl" ] && echo "  PASS $gl present for lint" || echo "  WARN no golangci-lint in GOPATH/bin (make install-tools): lint will SKIP"
  if [ -s "$ART/server.pid" ] && kill -0 "$(cat "$ART/server.pid")" 2>/dev/null; then echo "  PASS server from this run is up: pid $(cat "$ART/server.pid") on port $(port)"; else echo "  INFO no server from this run is running"; fi
}

build() { run build go build -o "$BIN" ./cmd/server; }

test_suite() {
  local name="$1" rc
  shift
  run "$name" go test -json -race -count=1 "$@" || FAILED=1
  # The JSON stream distinguishes named skips from packages with no test files.
  python3 "$HERE/test_results.py" "$name" < "$ART/$name.stdout"
  rc=$?
  case "$rc" in
    0) ;;
    3) SKIPPED=1 ;;
    *) FAILED=1 ;;
  esac
}

test_go() {
  test_suite client-test "$CLIENT"
  test_suite test -shuffle=on ./...
}

lint() {
  local gl; gl="$(go env GOPATH)/bin/golangci-lint"
  [ -x "$gl" ] || { echo "  SKIP lint: run make install-tools to build CI's pinned golangci-lint"; SKIPPED=1; return; }
  run lint "$gl" run --timeout=10m --build-tags=deployment ./... "$CLIENT" || FAILED=1
  expect "golangci-lint exits 0" "$ART/lint.exit" "^0$"
}

# CI's govulncheck job. Uses whichever govulncheck is on PATH or in GOPATH/bin (the cloud install
# and make install-tools put CI's pinned version there); network needed for the vuln database.
vuln() {
  local gv; gv="$(command -v govulncheck || echo "$(go env GOPATH)/bin/govulncheck")"
  [ -x "$gv" ] || { echo "  SKIP vuln: no govulncheck (CI pins its version in .github/workflows/ci.yml)"; SKIPPED=1; return; }
  run vuln "$gv" ./... || FAILED=1
  expect "govulncheck exits 0" "$ART/vuln.exit" "^0$"
}

launch() {
  if [ -s "$ART/server.pid" ] && kill -0 "$(cat "$ART/server.pid")" 2>/dev/null; then echo "  FAIL a server from this run is already up; run stop first"; FAILED=1; return 1; fi
  build || { FAILED=1; return 1; }
  local p
  p="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')" || { FAILED=1; return 1; }
  echo "$p" > "$ART/server.port"
  (cd "$WORK" && SERVER_PORT="127.0.0.1:$p" ALLOWED_ORIGINS="http://localhost:$p" LOG_LEVEL=debug \
    MAX_MESSAGE_SIZE=100 RATE_LIMIT_BURST=2 RATE_LIMIT_REFILL_INTERVAL=2 exec "$BIN" > "$ART/server.log" 2>&1) &
  SERVER_PID=$!
  echo "$SERVER_PID" > "$ART/server.pid"
  local i
  for i in $(seq 1 50); do
    curl --noproxy '*' --max-time 2 -fsS "http://127.0.0.1:$p/" > /dev/null 2>&1 && break
    sleep 0.1
  done
  if grep -q 'msg="server listening"' "$ART/server.log" && curl --noproxy '*' --max-time 2 -fsS "http://127.0.0.1:$p/" > /dev/null 2>&1; then
    echo "  PASS server ready on 127.0.0.1:$p (pid $(cat "$ART/server.pid"), log says server listening, / answers 200)"
  else
    echo "  FAIL server not ready (see $ART/server.log)"; FAILED=1; return 1
  fi
}

health() {
  [ -s "$ART/server.port" ] || { echo "  FAIL no server; run launch first"; FAILED=1; return; }
  run health curl --noproxy '*' --max-time 3 -sS -o "$ART/health.body" -w '%{http_code}\n' "http://127.0.0.1:$(port)/" || FAILED=1
  expect "GET / returns 200" "$ART/health.stdout" "^200$"
  run testpage curl --noproxy '*' --max-time 3 -sS -o "$ART/testpage.html" -w '%{http_code} %{content_type}\n' "http://127.0.0.1:$(port)/test" || FAILED=1
  expect "GET /test serves HTML" "$ART/testpage.stdout" "^200 text/html"
}

probe() {
  local mode="$1" p
  p="$(port)" || { echo "  FAIL no server; run launch first"; return 1; }
  run "$mode" go run "$CLIENT" -mode "$mode" -addr "127.0.0.1:$p" -origin "http://localhost:$p" -artifacts "$ART"
}

check_clients() {
  if probe "$1"; then
    echo "  PASS $1 (see $ART/$1.stdout)"
  else
    echo "  FAIL $1 (see $ART/$1.stderr)"
    FAILED=1
  fi
}

# A separate invocation has no child handle. Check the full command for this
# run before each signal, including any escalation after the grace period.
matches_server() {
  local args
  if args="$(ps -ww -p "$1" -o args= 2>/dev/null)" && [ "$args" = "$BIN" ]; then
    return 0
  fi
  echo "  FAIL cannot verify server PID $1 for $BIN"
  FAILED=1
  return 1
}

stop() {
  local pid i rc recorded
  recorded="$(cat "$ART/server.pid" 2>/dev/null)"
  if [ -n "$SERVER_PID" ]; then
    # Never redirect a signal to a substituted PID or abandon our own child.
    pid="$SERVER_PID"
    if [ "$recorded" != "$pid" ]; then
      echo "  FAIL missing or mismatched server PID"
      FAILED=1
    fi
  else
    [ -n "$recorded" ] || return 0
    pid="$recorded"
    if ! [[ "$pid" =~ ^[1-9][0-9]+$ ]]; then
      echo "  FAIL invalid server PID"
      FAILED=1
      return 1
    fi
    matches_server "$pid" || return 1
  fi
  if ! kill -TERM "$pid" 2>/dev/null; then
    echo "  FAIL server already exited or could not be signalled"
    FAILED=1
    [ -n "$SERVER_PID" ] || return 1
  fi
  for i in $(seq 1 100); do kill -0 "$pid" 2>/dev/null || break; sleep 0.1; done
  if kill -0 "$pid" 2>/dev/null; then
    matches_server "$pid" || return 1
    echo "  FAIL server did not stop after SIGTERM; forcing cleanup"
    FAILED=1
    kill -KILL "$pid" || return 1
  fi
  # Only the launching shell can collect this child's exit status.
  if [ "$pid" = "$SERVER_PID" ]; then
    wait "$pid"
    rc=$?
    echo "$rc" > "$ART/server.exit" || FAILED=1
    [ "$rc" = 0 ] || FAILED=1
    SERVER_PID=
    expect "server exited cleanly" "$ART/server.exit" "^0$"
  fi
  if [ "$recorded" = "$pid" ]; then rm -f "$ART/server.pid"; fi
  echo "  stopped pid $pid"
}

shutdown() {
  # Do not signal a previously launched server. We need to wait for our own child.
  [ -n "$SERVER_PID" ] || { echo "  FAIL no child to verify"; FAILED=1; return 1; }
  : > "$ART/shutdown.stdout"
  probe shutdown &
  local client=$! i
  for i in $(seq 1 300); do
    grep -qx 'ready for SIGTERM' "$ART/shutdown.stdout" && break
    kill -0 "$client" 2>/dev/null || break
    sleep 0.05
  done
  expect "two live clients ready for SIGTERM" "$ART/shutdown.stdout" '^ready for SIGTERM$'
  stop
  if ! wait "$client"; then
    echo "  FAIL shutdown probe (see $ART/shutdown.stderr)"
    FAILED=1
  fi
  expect "clients disconnected and listener refused TCP" "$ART/shutdown.stdout" '^listener refused new connection$'
  expect "hub closed both clients" "$ART/server.log" 'msg="closed client connections" count=2$'
  expect "graceful exit logged" "$ART/server.log" 'msg="server stopped gracefully"$'
}

cleanup() {
  stop || return 1
  rm -rf "$WORK"
  echo "cleanup done; evidence kept in $ART"
}

STEP="${1:-}"
case "$STEP" in
  doctor) doctor || FAILED=1 ;;
  build) build || FAILED=1 ;;
  test) test_go ;;
  lint) lint ;;
  vuln) vuln ;;
  launch) launch ;;
  health) health ;;
  relay|limits) check_clients "$STEP" ;;
  stop) stop ;;
  cleanup) cleanup ;;
  all|smoke|shutdown)
    if doctor; then
      if [ "$STEP" != shutdown ]; then
        run shell-test bash "$HERE/verify_test.sh" || FAILED=1
      fi
      if [ "$STEP" = smoke ]; then
        test_suite client-test "$CLIENT"
      elif [ "$STEP" = all ]; then
        run modules go mod verify || FAILED=1
        run tidy go mod tidy -diff || FAILED=1
        run packages go build ./... || FAILED=1
        run bench go test -run '^$' -bench . -benchtime=10x ./internal/... || FAILED=1
        test_go
        lint
        vuln
      fi
      if launch; then
        if [ "$STEP" != shutdown ]; then health; check_clients relay; check_clients limits; fi
        shutdown
        rm -rf "$WORK"
      elif [ -n "$SERVER_PID" ]; then
        cleanup
      fi
    else
      FAILED=1
      echo "  doctor failed: not driving this checkout"
    fi ;;
  *) sed -n '2,3p' "$0"; exit 2 ;;
esac
if [ "$STEP" = smoke ] && [ "$SKIPPED" != 0 ]; then FAILED=1; fi
if [ "$FAILED" != 0 ]; then echo "RESULT: FAIL ($STEP)"; elif [ "$SKIPPED" != 0 ]; then echo "RESULT: PASS with SKIP ($STEP): skipped steps are unverified"; else echo "RESULT: PASS ($STEP)"; fi
exit "$FAILED"
