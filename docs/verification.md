# Verification

This page describes checks and their limits. A command listed here is not evidence that it passed in a particular
checkout; report the actual run and failures at handoff.

| Check | What it proves |
| --- | --- |
| `make check` | Formatting, vet, static build of both commands, randomized race tests and the 100.0% statement floor on the current platform |
| `./scripts/ci-local.sh` | The above, every concurrent cross-build with the alias, skill zip and checksums, pinned govulncheck, security policy tests, full Trivy gate and diff whitespace |
| Verify check job | `make check`, pinned govulncheck and every platform's build on a Linux amd64 hosted runner |
| Verify security job | The security policy regression suite and `security/check.py`, with reports and SBOMs kept for 30 days |
| Verify macOS and Windows jobs | Native tests and the same coverage floor, with each platform's own file system, links, file lock and, on Windows, the real Credential Manager |
| `make security` | Security policy regression checks followed by the full Trivy gate |

The Go harness tests parsing, exact tool arguments and structured results, errors, credential choice and binding,
the keychains' command lines (faked, with every argument checked for a secret), the token command (through the real
runner and a helper program), hybrid-only TLS against local TLS servers, and release verification with throwaway
ML-DSA-65 keys made in memory. The copied tool files prove parity with what each product committed, not with an
arbitrary running installation.

Not proved by CI: the macOS keychain and the Secret Service themselves, which are run natively on such a machine by
anyone changing their paths; that a product's live server matches its file, which the product tests; and that a
signature by the real release key verifies, which a maintainer checks with `openssl pkeyutl -verify` before
publishing. Never use production as a test target.

For documentation and skills also check relative links, cited test symbols, discovery links and skill frontmatter.
No local check authorizes issuing a release or changing an operator-owned gate.
