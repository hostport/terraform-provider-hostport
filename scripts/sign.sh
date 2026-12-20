#!/usr/bin/env bash
# Signs <dir>'s SHA256SUMS for release <version>: a binary detached signature, the form the Terraform Registry requires.
# It signs only a SHA256SUMS that every file it lists matches, since the signature vouches for those files.
#
#   GPG_PRIVATE_KEY=<armoured secret key> GPG_PASSPHRASE=<its passphrase> scripts/sign.sh <dir> <version> <public key>
#
# The secret key is imported into a keyring made for this run and deleted with it. It signs only when it is the key
# <public key> holds (signing-key.asc, the half both registries hold) and that key is RSA of 4096 bits or more: the
# Terraform Registry takes RSA or DSA and refuses ECC.
set -euo pipefail

dir="${1:?usage: scripts/sign.sh <dir> <version> <public key>}"
version="${2:?usage: scripts/sign.sh <dir> <version> <public key>}"
public="${3:?usage: scripts/sign.sh <dir> <version> <public key>}"
: "${GPG_PRIVATE_KEY:?the armoured secret key, from the release environment}"
: "${GPG_PASSPHRASE:?its passphrase, from the release environment}"

sums="$dir/terraform-provider-hostport_${version}_SHA256SUMS"
if [[ ! -f "$sums" || -e "$sums.sig" ]]; then
  echo "sign: $sums must exist, unsigned" >&2
  exit 1
fi
if [[ ! -f "$public" ]]; then
  echo "sign: $public is missing: the release key's public half is committed before the first release" >&2
  exit 1
fi
# The sums were made on the build's runner and reach this one as an artifact.
if ! (cd "$dir" && sha256sum --check --strict --quiet "$(basename "$sums")") >&2; then
  echo "sign: $sums does not match the files it lists, so it is not signed" >&2
  exit 1
fi

GNUPGHOME="$(mktemp -d)"
export GNUPGHOME
trap 'gpgconf --kill all >/dev/null 2>&1 || true; rm -rf "$GNUPGHOME"' EXIT

# pub:<validity>:<bits>:<algorithm>:... and fpr:::::::::<fingerprint>: of the key's primary, from --with-colons.
read -r bits algorithm fingerprint < <(gpg --batch --quiet --with-colons --show-keys "$public" \
  | awk -F: '$1 == "pub" && !p { bits = $3; algo = $4; p = 1 } $1 == "fpr" && !f { fpr = $10; f = 1 }
             END { print bits, algo, fpr }')
if [[ "$(gpg --batch --quiet --with-colons --show-keys "$public" | grep -c '^pub:')" != 1 ]]; then
  echo "sign: $public must hold exactly one public key" >&2
  exit 1
fi
if [[ "$algorithm" != 1 || "$bits" -lt 4096 ]]; then
  echo "sign: $public is not an RSA key of 4096 bits or more (algorithm $algorithm, $bits bits)" >&2
  exit 1
fi

printf '%s\n' "$GPG_PRIVATE_KEY" | gpg --batch --quiet --import 2>/dev/null
if ! gpg --batch --with-colons --list-secret-keys "$fingerprint" >/dev/null 2>&1; then
  echo "sign: the secret key given is not the release key $fingerprint that $public holds" >&2
  exit 1
fi

# The trailing ! signs with the primary key itself, never a subkey the registries' copy might not carry.
printf '%s' "$GPG_PASSPHRASE" | gpg --batch --quiet --pinentry-mode loopback --passphrase-fd 0 \
  --local-user "$fingerprint!" --digest-algo SHA512 --detach-sign --output "$sums.sig" "$sums"
echo "sign: signed $(basename "$sums") with $fingerprint"
