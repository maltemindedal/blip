"""Summarize one go test -json stream for verify.sh."""

import json
import sys
from pathlib import Path

suite = sys.argv[1]
# With coverage, Go emits a package pass even when there are no test files.
# Only exempt packages identified by go list, never a named test or skip.
testless = set(Path(sys.argv[2]).read_text().splitlines()) if len(sys.argv) > 2 else set()
passed = skipped = failed = 0
tested = set()
empty = set()

for line in sys.stdin:
    event = json.loads(line)
    action = event["Action"]
    package = event.get("Package")
    test = event.get("Test")
    if action == "fail":
        failed += 1
        print(f"  FAIL {suite}: {package}.{test}" if test else f"  FAIL {suite}: {package}")
    elif test and action in ("pass", "skip"):
        tested.add(package)
        if action == "skip":
            skipped += 1
            print(f"  SKIP {suite}: {package}.{test}")
        else:
            passed += 1
    elif not test and action == "pass" and package not in tested and package not in testless:
        empty.add(package)

if not tested or empty:
    print(f"  FAIL {suite}: no tests ran", *sorted(empty))
    sys.exit(1)
print(f"  {suite}: {passed} passed, {skipped} skipped")
if failed:
    sys.exit(1)
if skipped:
    sys.exit(3)
