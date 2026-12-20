#!/bin/sh
# Hash the two named binaries and their notices before creating the manifest.
set -eu
cd "$1"
if command -v sha256sum >/dev/null 2>&1; then
    hashes=$(sha256sum "$2" "$3" licenses.txt)
else
    hashes=$(shasum -a 256 "$2" "$3" licenses.txt)
fi
printf '%s\n' "$hashes" > checksums.txt
