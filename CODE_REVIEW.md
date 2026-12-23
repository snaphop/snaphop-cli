# Code review

Report verified findings first, ordered by severity: what is wrong, where, and what it breaks. State uncertainty
when evidence is missing. Whole-queue reviews follow [`review-prs`](.agents/skills/review-prs/SKILL.md).

## Review concerns, in order

1. **Credentials and transport:** enforce [SECURITY.md](SECURITY.md). Each credential goes only to the address it
   is bound to, as its header, over hybrid-only TLS 1.3 or loopback http, without redirects, never to
   `maps.snaphop.ai`. No output holds a token or session; no flag takes one; no secret is a program's argument.
2. **Kept tokens:** keychain paths keep the secret off command lines and are read back; the file is `0600`, written
   atomically under a lock; a token not kept is revoked; logout forgets even when it cannot revoke. No link
   traversal during skill writes or release verification.
3. **MCP parity:** one operation, unchanged structured results and the same tool arguments. No product logic copied
   here. Commands come from the copied tool files through `go generate`; check `catalog_gen.go`, the overlay, help and
   `schema` together, and that a copy's commit and SHA-256 are recorded.
4. **Agent recovery:** stable exit statuses 0 to 8 and error codes, correct `outcomeKnown`, useful retry guidance.
   A proposal exits 8; `--yes` only for an explicit `destructiveHint: true`; nothing confirms for a person.
5. **Parsing and hostile input:** flags, positional arguments, JSON files and stdin send exactly the intended
   arguments or fail before transport. Enforce size limits and preserve plain-text map content.
6. **Structure and dependencies:** only standard-library runtime dependencies; an added dependency needs an ADR.
   Keep responsibilities in the CLI, catalog, MCP transport, credentials and atomic-file packages.
7. **Tests and documentation:** cover success and refusal paths through parallel tests against the fake service.
   Mutate package state only in `cmd/*/main_test.go`. The statement floor is 100.0% and never drops.
   Keep requirements, traceability, design, configuration, operations, decisions, changelog and usage skill current.
8. **Public CI and releases:** GitHub-hosted runners, read-only tokens, no secrets or `pull_request_target`, pinned
   actions. No releasing workflow here; preserve the scripts used by snaphop-build-deploy, and keep the signing key
   out of every workflow. Dependabot changes
   must respect these policies and the version in `go.mod`.
9. **Diff hygiene:** no credentials, production data, generated binaries or scan reports, unrelated changes,
   test bypasses or weakened security exceptions. Keep license text intact.

Run focused checks when useful, then [`scripts/ci-local.sh`](scripts/ci-local.sh) before PR handoff. Check the
Verify workflow's security job and native macOS and Windows jobs as [verification](docs/verification.md) describes. A Linux run cannot prove the native
macOS and Windows locking paths, the macOS keychain or the Secret Service; Windows CI runs the Credential Manager. Merging does not publish a binary or update an umbrella repository pointer.
