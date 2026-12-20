#!/usr/bin/env bash
# Verifies a signed release in <dir> as the registries and `terraform init` will: the SHA256SUMS signature by the key
# <public key> holds and by nothing else, made by an RSA key, every file the SHA256SUMS lists against its checksum, and
# (in the golang image the Dockerfile pins) the release's whole layout and each platform's binary.
#
#   scripts/verify.sh <dir> <version> <public key>
set -euo pipefail

dir="${1:?usage: scripts/verify.sh <dir> <version> <public key>}"
version="${2:?usage: scripts/verify.sh <dir> <version> <public key>}"
public="${3:?usage: scripts/verify.sh <dir> <version> <public key>}"
module="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
sums="terraform-provider-hostport_${version}_SHA256SUMS"

work="$(mktemp -d)"
export GNUPGHOME="$work"
trap 'gpgconf --kill all >/dev/null 2>&1 || true; rm -rf "$work"' EXIT

if [[ "$(gpg --batch --quiet --with-colons --show-keys "$public" | grep -c '^pub:')" != 1 ]]; then
  echo "verify: $public must hold exactly one public key" >&2
  exit 1
fi

# gpgv trusts exactly the keyring it is given, so a signature by any other key, however it got onto this machine,
# fails here.
gpg --batch --quiet --dearmor < "$public" > "$work/keyring.gpg"
if ! gpgv --status-fd 3 --keyring "$work/keyring.gpg" "$dir/$sums.sig" "$dir/$sums" 3> "$work/status" 2> "$work/gpgv"; then
  cat "$work/gpgv" >&2
  echo "verify: $sums.sig is not a good signature of $sums by the key in $public" >&2
  exit 1
fi
# [GNUPG:] VALIDSIG <fingerprint> <date> <time> <expiry> <version> <reserved> <public key algorithm> ...
algorithm="$(awk '$2 == "VALIDSIG" { print $9 }' "$work/status")"
if [[ "$algorithm" != 1 ]]; then
  echo "verify: $sums.sig was made by a key of algorithm $algorithm, not RSA, which the Terraform Registry refuses" >&2
  exit 1
fi

(cd "$dir" && sha256sum --check --strict --quiet "$sums")

image="$(sed -nE 's/^FROM (golang:[^ ]+@sha256:[0-9a-f]{64})( .*)?$/\1/p' "$module/Dockerfile" | head -n1)"
parent="$(cd "$(dirname "$dir")" && pwd)"
docker run --rm --network bridge \
  --mount "type=bind,src=$module,dst=/src,readonly" --mount "type=bind,src=$parent,dst=/release,readonly" -w /src \
  -e HOME=/tmp -e GOCACHE=/tmp/gocache -e GOMODCACHE=/tmp/gomod -e GOTOOLCHAIN=local \
  -e GOFLAGS="-mod=readonly -buildvcs=false" -e VERSION="$version" -e DIR="/release/$(basename "$dir")" "$image" \
  sh -euc 'go run ./internal/cmd/release verify -signed -version "$VERSION" -dir "$DIR"'
echo "verify: $dir is release $version, signed by the key in $public"
