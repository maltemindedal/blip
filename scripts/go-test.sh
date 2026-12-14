#!/bin/sh
# A local hint limits package jobs only. Keep explicit -p flags last so
# settings from go env, the environment or the command line take priority.
set -eu

workers=${AGENT_TEST_WORKERS-}
case "$workers" in
    ''|0*|*[!0-9]*) ;;
    *)
        # Both go test -p and the compiler's -c default to GOMAXPROCS,
        # including Linux CPU quotas. Ignore the hint if the probe changes.
        limit=$(go tool compile -h 2>&1 | sed -n '/^  -c int$/{
            n
            s/.*(default \([0-9][0-9]*\))$/\1/p
        }')
        if [ "$workers" -lt "$limit" ] 2>/dev/null; then
            # Persisted GOFLAGS can change go env's output or even enable writes.
            flags=${GOFLAGS:-$(go env -json=false -u=false -w=false -changed=false GOFLAGS)}
            export GOFLAGS="-p=$workers $flags"
        fi
        ;;
esac
exec go test "$@"
