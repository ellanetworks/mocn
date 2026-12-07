#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
image=ella-mocn-ipsec-integration

(cd "${root}" && go mod download)
docker build -t "${image}" -f "${root}/ipsec/integration/Dockerfile" "${root}/ipsec"
docker run --rm --privileged \
  -v "${root}:/src/mocn" \
  -v "$(go env GOMODCACHE):/go/pkg/mod:ro" \
  -v ella-mocn-ipsec-gocache:/root/.cache/go-build \
  -e GOFLAGS=-mod=readonly -e GOPROXY=off \
  -w /src/mocn \
  "${image}" \
  go test -tags integration -count=1 -v -run '^TestIntegration' ./internal/ipsec/ "$@"
