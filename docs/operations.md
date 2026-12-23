# Operations

## Local development

Install the Go version named by `go.mod` and `make`. Build with `make build`; run `bin/snaphop` or `bin/snaphop-maps`.
Tests use the fake service in `internal/cli/harness_test.go`. For an actual MCP exchange, start a local control
plane, or SnapHop Maps' own plane with its `scripts/dev.sh`, then run:

```sh
export SNAPHOP_MCP_URL=http://localhost:8080 SNAPHOP_API_URL=http://localhost:8080 SNAPHOP_TOKEN="$LOCAL_TOKEN"
bin/snaphop maps ping
bin/snaphop sign tools --pretty
```

## Copying a product's tool file

After a product deploys a change to its tools, and once the owner has confirmed that product, copy its
`docs/mcp-tools.json` to `internal/catalog/<product>.json`, record the product commit and the file's SHA-256 in
`<product>.source.json`, run `go generate ./internal/catalog`, and update the overlay and the skill until the tests
pass ([ADR 0015](decisions/0015-generate-commands-from-each-products-tool-file.md)). The product's weekly
cross-check opens an issue here when its deployed file's SHA-256 differs from the recorded one.

## Tokens and failed exchanges

Keep tokens out of source control, logs and transcripts. `auth status` says where a command's token would come from
without printing it. A `CREDENTIALS_IN_FILE` warning means no keychain could be reached; a `CREDENTIALS_FILE_EXPOSED`
warning that the file was readable by others and was made private: revoke what it held on dash. Exit 6 means a token
could not be kept, and says whether it was revoked; exit 7 that output failed; exit 8 that a person must confirm on
dash. After a timeout or unreadable response, inspect `outcomeKnown` and follow the hint before repeating a change.
[README.md](../README.md) defines every exit status; [SECURITY.md](../SECURITY.md) the storage guarantees.

## Verification and releases

Run `make check`, then `./scripts/ci-local.sh` for handoff. The latter also builds every platform and the alias,
packs the usage skill, writes checksums and runs `govulncheck` and `make security`; see
[verification](verification.md) and [security/README.md](../security/README.md).

A maintainer presses **CLI Release** in snaphop-build-deploy, which leaves a draft; the maintainer then rebuilds,
compares, signs and publishes as [CONTRIBUTING.md](../CONTRIBUTING.md) shows
([ADRs 0008](decisions/0008-release-from-snaphop-build-deploy.md) and
[0020](decisions/0020-sign-each-release-with-ml-dsa-65.md)). No workflow in this public repository publishes or
holds a write token, and the release key never reaches one. A routine change does not authorize a release.

The CLI owns no deployment, database or host. Product operations belong to each product; release automation to
snaphop-build-deploy.
