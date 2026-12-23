# 0020 — Sign each release with ML-DSA-65, from a maintainer's matching rebuild

Accepted 2026-12-23. Carries out decision 11 of Stack ADR 0022. Amends [0008](0008-release-from-snaphop-build-deploy.md):
snaphop-build-deploy's CLI Release builds the release and leaves it a draft, and a maintainer signs and publishes it.

## Context

- A `SHA256SUMS` beside the binaries proves only that they match each other, not who made them. Releases after
  v0.2.2 carry no build provenance attestation.
- The signing key must never reach a GitHub workflow (Stack ADR 0006). Go builds reproducibly with `-trimpath` and
  a fixed version, so two machines can agree on the bytes.

## Decision

- CLI Release builds `snaphop-<os>-<arch>`, `snaphop-maps-<os>-<arch>` until the alias goes, `snaphop-skill.zip`
  and `SHA256SUMS` with `make -j dist`, and leaves the release a draft.
- A maintainer, on their own machine, checks that the tag's commit is the reviewed commit on `main` the workflow
  checked, rebuilds it with `make -j dist VERSION=vX.Y.Z`, and checks that the rebuild's `SHA256SUMS` matches the
  draft's byte for byte. A mismatch leaves the release a draft until its cause is found.
- `scripts/release-manifest.sh vX.Y.Z PUBLIC-KEY.pem` writes `dist/release-manifest.txt`, refusing a dirty tree, a
  HEAD that is not the tag's commit or a key that is not ML-DSA-65:

  ```text
  snaphop-cli release 1
  tag: vX.Y.Z
  commit: <40 hex>
  sha256sums: <SHA-256 of SHA256SUMS>
  algorithm: ML-DSA-65
  key-sha256: <SHA-256 of the public key's DER>
  ```

- The maintainer signs its bytes with OpenSSL 3.5 or newer, under the FIPS 204 context string
  `snaphop-cli-release`, so a signature made for another purpose, such as the cluster's releases, never verifies as
  one: `openssl pkeyutl -sign -rawin -inkey KEY.pem -in release-manifest.txt -out release-manifest.sig -pkeyopt
  context-string:snaphop-cli-release`. They upload both files, then publish the draft. The key is new, used for
  nothing else, and never leaves that machine.
- `snaphop verify-release DIR [--tag vX.Y.Z] [--allow-older]` checks, in this order and through no link out of
  `DIR`: the signature, with Go's `crypto/mldsa`, against a key built into the binary whose DER's SHA-256 the
  manifest names; that the manifest is exactly the format above; that its `tag` is the one asked for, and not older
  than the running program unless `--allow-older`; that `SHA256SUMS` is the one it signs; and only then each file
  `SHA256SUMS` lists that is in `DIR`, reporting those missing. It fails, exit 1, if no listed file was there, or if
  `DIR` holds anything but the manifest, its signature, `SHA256SUMS` and files it lists (`UNLISTED_FILE`). A build
  that is no tagged release, such as `dev` or a pseudo-version, cannot tell an older release: it answers
  `olderChecked: false`, and a release that verified without `--tag` warns `OLDER_NOT_CHECKED`.
- Keys are listed in `internal/cli/release.go` as PEM. A second is added before the first is retired, and a manifest
  names the one that signed it. No key exists yet: the owner makes the first before 0.10.0 is published, and a
  build without one answers `NO_RELEASE_KEY`.
- Without a trusted copy of snaphop, a user verifies with OpenSSL 3.5 or newer and the public key the README gives,
  `openssl pkeyutl -verify -pubin -inkey snaphop-cli-release.pem -rawin -in release-manifest.txt -sigfile
  release-manifest.sig -pkeyopt context-string:snaphop-cli-release`, then the manifest's `tag` and `sha256sums` by
  eye, then `sha256sum -c SHA256SUMS --ignore-missing`. `go install` checks Go's checksum database instead.

## Consequences

- Tests sign throwaway ML-DSA-65 keys made in memory and refuse every changed byte, wrong context, untrusted or
  smaller key, older or other tag, changed `SHA256SUMS`, changed file and link out of the directory. A manifest
  signed by OpenSSL 3.5 with a throwaway key was verified by `verify-release` before 0.10.0, and a test does the
  same, and refuses another context, wherever OpenSSL 3.5 or later is on `PATH`. `SNAPHOP_REQUIRE_OPENSSL_TEST=1`
  makes it fail instead of skipping; the Linux job of Verify sets it, as Ubuntu 26.04's OpenSSL is 3.5.
- The macOS and Windows binaries stay unsigned by their platforms.
- #1123's inventory records the signature and its key.
