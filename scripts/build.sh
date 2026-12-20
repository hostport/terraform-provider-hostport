#!/usr/bin/env bash
# Builds release <version> into <out> in the golang image the Dockerfile pins by digest: the module's checks first (go.sum
# against the module cache, registry docs current, vet, tests), then every platform's zip, the manifest and the
# SHA256SUMS (internal/cmd/release). Unsigned: scripts/sign.sh signs, on another runner.
#
#   scripts/build.sh <version without v> <out>      SOURCE_DATE_EPOCH defaults to the checked-out commit's time
set -euo pipefail

version="${1:?usage: scripts/build.sh <version without v> <out>}"
out="${2:?usage: scripts/build.sh <version without v> <out>}"
module="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

image="$(sed -nE 's/^FROM (golang:[^ ]+@sha256:[0-9a-f]{64})( .*)?$/\1/p' "$module/Dockerfile" | head -n1)"
if [[ -z "$image" ]]; then
  echo "build: $module/Dockerfile pins no golang image by digest, and a release builds only with a pinned toolchain" >&2
  exit 1
fi
# The commit's time, not the build's, is what every archive entry carries, so any rebuild of the tag makes the same bytes.
epoch="${SOURCE_DATE_EPOCH:-$(git -C "$module" log -1 --format=%ct)}"
if [[ -e "$out" ]]; then
  echo "build: $out exists; a release is written to a new directory, so nothing earlier is uploaded with it" >&2
  exit 1
fi
mkdir -p "$(dirname "$out")"
parent="$(cd "$(dirname "$out")" && pwd)"

docker run --rm --network bridge \
  --mount "type=bind,src=$module,dst=/src,readonly" --mount "type=bind,src=$parent,dst=/out" -w /src \
  -e HOME=/tmp -e GOCACHE=/tmp/gocache -e GOMODCACHE=/tmp/gomod -e GOTOOLCHAIN=local \
  -e GOFLAGS="-mod=readonly -buildvcs=false" -e SOURCE_DATE_EPOCH="$epoch" \
  -e VERSION="$version" -e OUT="/out/$(basename "$out")" "$image" sh -euc '
    go mod verify
    go run ./internal/cmd/docs -check -out docs
    go vet ./...
    go test -count=1 ./...
    go run ./internal/cmd/release build -version "$VERSION" -out "$OUT"
  '
