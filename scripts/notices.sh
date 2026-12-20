#!/bin/sh
# Run from the module root. Emit notices only for packages in the server build.
set -eu
dest=${1:-licenses.txt}
tmp=$(mktemp "$dest.XXXXXX")
trap 'rm -f "$tmp" "$tmp.modules"' EXIT

notice() {
    test -s "$2" || { echo "Missing or empty license for $1 at $2" >&2; exit 1; }
    printf '%s\n\n' "$1"
    cat "$2"
    printf '\n'
}

go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/server > "$tmp.modules"
LC_ALL=C sort -u -o "$tmp.modules" "$tmp.modules"
test -s "$tmp.modules" || { echo "No server dependencies found" >&2; exit 1; }
{
    notice Blip LICENSE
    notice "Go $(go env GOVERSION)" "$(go env GOROOT)/LICENSE"
    while read -r module version directory; do
        test -n "$directory" || exit 1
        notice "$module $version" "$directory/LICENSE"
    done < "$tmp.modules"
} > "$tmp"
chmod 644 "$tmp"
mv "$tmp" "$dest"
