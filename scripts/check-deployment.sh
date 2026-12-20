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
  for ca in server-ca client-ca; do
    openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=$ca" -keyout "$ca.key" -out "$ca.crt"
  done
  issue_certificate() {
    local name=$1 role=$2 issuer=$3
    openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$name" -keyout "$name.key" -out "$name.csr"
    echo "extendedKeyUsage=${role}Auth" > extensions
    if [[ "$role" == server ]]; then echo "subjectAltName=IP:127.0.0.1" >> extensions; fi
    openssl x509 -req -in "$name.csr" -CA "$issuer.crt" -CAkey "$issuer.key" -CAcreateserial -days 1 -extfile extensions -out "$name.crt"
  }
  issue_certificate server server server-ca
  issue_certificate client client client-ca
  issue_certificate peer client client-ca
  issue_certificate untrusted client server-ca
  mv server.crt server.key client-ca.crt tls/
) 2>"$dir/openssl.log"
"${stack[@]}" up -d --wait --wait-timeout 90
addr=$("${stack[@]}" port proxy 8443)
curl --noproxy '*' -fsS --retry 8 --retry-connrefused --retry-delay 1 --max-time 5 --cacert "$dir/server-ca.crt" --cert "$dir/client.crt" --key "$dir/client.key" "https://$addr/"
go test -count=1 -tags deployment ./test/deployment -proxy-addr "$addr" -fixtures "$dir"
