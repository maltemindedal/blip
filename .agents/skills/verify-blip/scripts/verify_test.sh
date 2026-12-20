#!/usr/bin/env bash
# Exercise verify.sh as a command, keeping the real Go tool for the shutdown check.
set -euo pipefail
verify="$(cd "$(dirname "$0")" && pwd)/verify.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
REAL_GO="$(command -v go)"
export REAL_GO
export PATH="$tmp:$PATH"

cat > "$tmp/go" <<'STUB'
#!/usr/bin/env bash
if [ "$1" = test ]; then
  case "$*" in *wsclient*) result=$CLIENT_RESULT ;; *) result=$PROJECT_RESULT ;; esac
  echo '{"Action":"start","Package":"example"}'
  if [ "$result" != empty ]; then
    echo '{"Action":"run","Package":"example","Test":"TestExample"}'
    case "$result" in
      truncated|unfinished) action=pass ;;
      *) action=$result ;;
    esac
    printf '{"Action":"%s","Package":"example","Test":"TestExample"}\n' "$action"
  fi
  case "$result" in
    truncated) exit 0 ;;
    unfinished) echo '{"Action":"start","Package":"other"}' ;;
  esac
  echo '{"Action":"pass","Package":"example"}'
  exit 0
fi
if [ "$1" = run ]; then
  # The verifier still owns its child even if its on-disk state disappears.
  if [ "$STATE" = missing ]; then
    rm -f "$BLIP_VERIFY_ARTIFACTS/server.pid"
  else
    echo invalid > "$BLIP_VERIFY_ARTIFACTS/server.pid"
  fi
fi
exec "$REAL_GO" "$@"
STUB
chmod +x "$tmp/go"

check_suite() {
  local rc=0 output
  output="$(CLIENT_RESULT=$1 PROJECT_RESULT=$2 BLIP_VERIFY_ARTIFACTS="$tmp/results" "$verify" test)" || rc=$?
  if [ "$rc" != "$3" ] || ! grep -Fq "$4" <<<"$output" || ! grep -Fq "$5" <<<"$output"; then
    echo "Unexpected result for client=$1 project=$2: $output" >&2
    exit 1
  fi
}

check_suite pass pass 0 'RESULT: PASS (test)' 'client-test: 1 passed'
check_suite truncated pass 1 'RESULT: FAIL' 'client-test: incomplete package results example'
check_suite pass unfinished 1 'RESULT: FAIL' 'test: incomplete package results other'
check_suite empty pass 1 'RESULT: FAIL' 'client-test: no tests ran'
check_suite pass empty 1 'RESULT: FAIL' 'test: no tests ran'
check_suite skip pass 0 'RESULT: PASS with SKIP' 'SKIP client-test: example.TestExample'
check_suite pass skip 0 'RESULT: PASS with SKIP' 'SKIP test: example.TestExample'

# Coverage reports a package pass even for a directory with no test files.
summary="$(dirname "$verify")/test_results.py"
echo example/cmd > "$tmp/testless"
cat > "$tmp/events" <<'JSON'
{"Action":"pass","Package":"example/cmd"}
{"Action":"pass","Package":"example/server","Test":"TestRelay"}
{"Action":"pass","Package":"example/server"}
JSON
python3 "$summary" test "$tmp/testless" < "$tmp/events"
echo '{"Action":"pass","Package":"example/empty"}' >> "$tmp/events"
if python3 "$summary" test "$tmp/testless" < "$tmp/events" > "$tmp/report" ||
   ! grep -Fq 'no tests ran example/empty' "$tmp/report"; then
  echo 'Expected an empty package with test files to fail' >&2
  exit 1
fi

# A stale PID can now belong to another process. Use only our own fixture.
dir="$tmp/stale"
mkdir -p "$dir/work"
touch "$dir/work/keep"
sleep 60 &
other=$!
echo "$other" > "$dir/server.pid"
rc=0
BLIP_VERIFY_ARTIFACTS="$dir" "$verify" cleanup > "$tmp/cleanup.log" || rc=$?
alive=0
if kill -0 "$other" 2>/dev/null; then
  alive=1
  kill "$other"
fi
wait "$other" 2>/dev/null || true
if [ "$rc" != 1 ] || [ "$alive" != 1 ] || [ ! -f "$dir/work/keep" ] ||
   ! grep -q 'FAIL cannot verify server PID' "$tmp/cleanup.log"; then
  cat "$tmp/cleanup.log" >&2
  echo 'Expected cleanup to preserve an unrelated process and the work directory' >&2
  exit 1
fi

for state in missing mismatched; do
  dir="$tmp/$state"
  if STATE="$state" BLIP_VERIFY_ARTIFACTS="$dir" "$verify" shutdown > "$tmp/shutdown.log" ||
      ! grep -q 'FAIL missing or mismatched server PID' "$tmp/shutdown.log" ||
      ! grep -qx 0 "$dir/server.exit" || ! grep -qx 0 "$dir/shutdown.exit"; then
    cat "$tmp/shutdown.log" >&2
    exit 1
  fi
done
echo 'PASS verifier regression checks'
