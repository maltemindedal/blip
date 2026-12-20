#!/usr/bin/env bash
# Run from the repository root with a local, already-built image.
set -euo pipefail
umask 077
dir=$(mktemp -d)
export BLIP_IMAGE="${1:?pass the image to test}" BLIP_ORIGIN=https://app.example.test
export BLIP_TLS_DIR="$dir/tls" BLIP_HTTPS_PORT=0
# A healthy relay must pass its image probe even with an unreachable HTTP proxy.
cat > "$dir/proxy-env.yaml" <<'YAML'
services:
  blip:
    environment:
      http_proxy: http://127.0.0.1:1
      no_proxy: ""
      NO_PROXY: ""
YAML
stack=(docker compose --project-name "blip-check-$$-$RANDOM" -f deploy/compose.yaml -f "$dir/proxy-env.yaml")
cleanup() {
  local status=$?
  "${stack[@]}" down --timeout 45 || status=1
  rm -rf "$dir"
  exit "$status"
}
trap cleanup EXIT
mkdir "$BLIP_TLS_DIR"
(
 cd "$dir"
 openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=fixture-ca -keyout ca.key -out ca.crt
 cp ca.crt tls/client-ca.crt
 for role in server client; do
   openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$role" -keyout "$role.key" -out "$role.csr"
   echo "extendedKeyUsage=${role}Auth" > extensions
   if [[ "$role" == server ]]; then echo "subjectAltName=IP:127.0.0.1" >> extensions; fi
   openssl x509 -req -in "$role.csr" -CA ca.crt -CAkey ca.key -CAcreateserial -days 1 -extfile extensions -out "$role.crt"
 done
 mv server.crt server.key tls/
) 2>"$dir/openssl.log"
"${stack[@]}" up -d --wait --wait-timeout 90
addr=$("${stack[@]}" port proxy 8443)
curl --noproxy '*' -fsS --retry 8 --retry-connrefused --retry-delay 1 --max-time 5 --cacert "$dir/ca.crt" --cert "$dir/client.crt" --key "$dir/client.key" "https://$addr/"
go test -count=1 -tags deployment ./test/deployment -proxy-addr "$addr" -fixtures "$dir"
