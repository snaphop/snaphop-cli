#!/usr/bin/env bash
# Writes dist/release-manifest.txt for a release rebuilt in dist (ADR 0020): the header, then the tag, the
# commit HEAD is, the SHA-256 of dist/SHA256SUMS, the algorithm and the SHA-256 of the public key's DER.
# Run it on the maintainer's own machine after `make -j dist` matched the draft release's SHA256SUMS byte
# for byte, then sign the manifest with the private key, which never leaves that machine:
#   openssl pkeyutl -sign -rawin -inkey KEY.pem -in dist/release-manifest.txt \
#     -out dist/release-manifest.sig -pkeyopt context-string:snaphop-cli-release
# Usage: scripts/release-manifest.sh vMAJOR.MINOR.PATCH PUBLIC-KEY.pem
set -euo pipefail
cd "$(dirname "$0")/.."
tag=${1:?usage: scripts/release-manifest.sh vMAJOR.MINOR.PATCH PUBLIC-KEY.pem}
key=${2:?usage: scripts/release-manifest.sh vMAJOR.MINOR.PATCH PUBLIC-KEY.pem}
fail() { echo "$*" >&2; exit 1; }

[[ $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || fail "$tag is not vMAJOR.MINOR.PATCH"
[[ -f dist/SHA256SUMS ]] || fail "dist/SHA256SUMS is missing: run make -j dist first"
commit=$(git rev-parse HEAD)
[[ $(git rev-parse "$tag^{commit}" 2>/dev/null) == "$commit" ]] || fail "HEAD is not $tag's commit"
[[ -z $(git status --porcelain) ]] || fail "the working tree is not clean, so dist was not built from $tag alone"
algorithm=$(openssl pkey -pubin -in "$key" -noout -text 2>/dev/null | head -1)
[[ $algorithm == ML-DSA-65* ]] || fail "$key is not an ML-DSA-65 public key (OpenSSL 3.5 or newer reads it)"

sums=$(sha256sum dist/SHA256SUMS | cut -d' ' -f1)
key_sha=$(openssl pkey -pubin -in "$key" -outform DER | sha256sum | cut -d' ' -f1)
printf 'snaphop-cli release 1\ntag: %s\ncommit: %s\nsha256sums: %s\nalgorithm: ML-DSA-65\nkey-sha256: %s\n' \
    "$tag" "$commit" "$sums" "$key_sha" >dist/release-manifest.txt
echo dist/release-manifest.txt
