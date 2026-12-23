# Contributing

Thank you for helping with the SnapHop CLI. Read [AGENTS.md](AGENTS.md) for the invariants every change keeps,
[SECURITY.md](SECURITY.md) before touching how tokens are found, kept or sent, TLS or release verification, and the decision records in
[docs/decisions](docs/decisions) before changing how the CLI reaches the service. AI coding agents follow the same
rules; `CLAUDE.md` and `GEMINI.md` point them to `AGENTS.md`. Read [REQUIREMENTS.md](REQUIREMENTS.md),
[DESIGN.md](DESIGN.md), [CODE_REVIEW.md](CODE_REVIEW.md) and the [documentation index](docs/README.md) for the
product contract, command-line design, review criteria and supporting runbooks. Whole-queue reviews use the
four repository skills under [`.agents/skills/`](.agents/skills/), also linked under `.claude/skills/`;
these are separate from the CLI's embedded usage skill.

**Never report a vulnerability in an issue or pull request.** This repository is public. Email
<security@snaphop.com> as [SECURITY.md](SECURITY.md) describes.

## Set up

You need Go at the version `go.mod` names and `make` for development and Go tests. The module depends on the
standard library alone. The full handoff check also needs Python 3.11+, Docker with Buildx and network access
for the pinned security tools and vulnerability databases; see [security/README.md](security/README.md).

```sh
git clone https://github.com/snaphop/snaphop-cli.git
cd snaphop-cli
make check
```

To try a change against a real service, run a local control plane, or SnapHop Maps' own plane with its
`scripts/dev.sh` (on <http://localhost:8084>), and point the CLI at it:

```sh
make build
SNAPHOP_MCP_URL=http://localhost:8080 SNAPHOP_API_URL=http://localhost:8080 SNAPHOP_TOKEN="$LOCAL_TOKEN" bin/snaphop maps ping
SNAPHOP_MAPS_URL=http://localhost:8084 SNAPHOP_TOKEN="$LOCAL_TOKEN" bin/snaphop maps ping
```

`$LOCAL_TOKEN` is a token the local control plane issued. Never publish on production to test a change.

## Make a change

1. **Keep the scope to one concern.** A bug fix, a new flag and a documentation rewrite are three pull requests.
2. **Change the tables, not the parser.** `internal/cli/commands.go` holds the local commands and global flags; each
   product's commands are generated (ADR 0015). A new local command or flag is an entry there.
3. **Stay at parity with each product.** The CLI never re-implements a product (ADR 0001). When a product's tools
   change and it has deployed, and once the owner has confirmed that product, copy its `docs/mcp-tools.json` to
   `internal/catalog/<product>.json`, record its commit and SHA-256 in `<product>.source.json`, run
   `go generate ./internal/catalog`, and change the overlay until `TestEveryToolIsACommand` and
   `TestEveryOverlayNamesWhatTheToolFileHas` pass. A new product is an entry in `internal/cli/products.go`.
4. **Keep the skill in step.** When a command, flag, error or behaviour an agent relies on changes, update
   [`skills/snaphop/SKILL.md`](skills/snaphop/SKILL.md) in the same pull request. Its tests check it
   against the [Agent Skills specification](https://agentskills.io/specification), check that it shows every command,
   and run every example in its code blocks. Keep its examples runnable: no placeholders a shell would reject.
5. **Test everything.** `make check` fails unless every statement is covered. Write table-driven tests with
   `t.Parallel()` against the fake service in `internal/cli/harness_test.go`, and do not mutate package state outside `cmd/*/main_test.go`. The harness has no keychain and runs no program
   unless a test gives one; a test that needs one fakes its command line and checks no secret is an argument. A
   failure path you cannot reach from a test is a sign the code should be simpler.
6. **Keep project guidance current.** Update affected requirements, design, configuration, operations, verification
   and test traceability, and keep the decision index current.
7. **Record it.** Add a line under `## Unreleased` in [CHANGELOG.md](CHANGELOG.md) for anything a user or agent can
   observe, and a decision record in `docs/decisions/` for a material choice.

## Before you open a pull request

```sh
./scripts/ci-local.sh
```

This runs `gofmt`, `go vet`, the build, and every test under the race detector in random order with the 100%
coverage floor. It also builds every platform concurrently, runs `govulncheck`, and runs `make security` for
the security policy regression suite and the full pinned Trivy gate, as the Verify workflow does on your pull
request. Trivy checks dependencies, secrets and configuration, plus owned containers when present, and saves
reports and SBOMs in `security-reports/`. Verify runs on Linux, macOS and Windows and must pass before review.

Write commit messages in the imperative, describing the result: "Refuse plain http to other hosts", not "Fixed
http". Explain why in the body when it is not obvious. A change to a keychain path is also run natively on that
system, since CI fakes the macOS keychain and the Secret Service.

## Releases

No workflow in this repository releases. A maintainer presses **CLI Release** in SnapHop's private
snaphop-build-deploy repository, which runs these steps from a clean checkout of `main` and leaves the release a
draft (ADRs 0008 and 0020). Its jobs that run this module's Go code hold no credentials. When it cannot run, a
maintainer runs the same steps with their own GitHub credentials:

```sh
version=$(scripts/release-cut.sh auto)     # records Unreleased in CHANGELOG.md as the next version's section
./scripts/ci-local.sh                      # every check; stop here if anything fails
git commit -m "Release $version" -- CHANGELOG.md
git push origin HEAD:main
git tag -a "v$version" -m "snaphop $version"   # append ": security release" when the notes open with one
git fetch origin main && scripts/release-check.sh "v$version"
git push origin "v$version"
make -j dist VERSION="v$version"           # every platform, the alias, the Agent Skill and SHA256SUMS
notes=$(mktemp) && scripts/release-notes.sh "v$version" > "$notes"
gh release create "v$version" --draft --verify-tag --title "SnapHop CLI $version" --notes-file "$notes" \
  dist/snaphop-* dist/SHA256SUMS
```

Then the maintainer signs it, on their own machine, where the release key is and nothing else runs with it:

```sh
git fetch origin && git checkout "v$version"
git merge-base --is-ancestor HEAD origin/main   # the tag is a reviewed commit on main
make -j dist VERSION="v$version"
gh release download "v$version" --pattern SHA256SUMS --output - | cmp - dist/SHA256SUMS   # the same bytes
scripts/release-manifest.sh "v$version" snaphop-cli-release.pem
openssl pkeyutl -sign -rawin -inkey snaphop-cli-release-key.pem -in dist/release-manifest.txt \
  -out dist/release-manifest.sig -pkeyopt context-string:snaphop-cli-release
openssl pkeyutl -verify -pubin -inkey snaphop-cli-release.pem -rawin -in dist/release-manifest.txt \
  -sigfile dist/release-manifest.sig -pkeyopt context-string:snaphop-cli-release
gh release upload "v$version" dist/release-manifest.txt dist/release-manifest.sig
gh release edit "v$version" --draft=false
```

A mismatch at any step leaves the release a draft until its cause is found. The version is `auto` by default: the
next minor version when Unreleased has an Added, Changed, Removed or Deprecated section, otherwise the next patch.
`release-cut.sh` refuses when Unreleased lists nothing, and `release-check.sh` refuses a tag that disagrees with the
changelog or whose commit is not on `main`. Publish only what `make dist` built from the tagged commit. The release
key is ML-DSA-65, made with OpenSSL 3.5 or newer, used for nothing else; its public key goes in
`internal/cli/release.go` and the README, a second added before the first is retired.

## License

The CLI is released under the [MIT license](LICENSE). By contributing, you agree that your contribution is licensed
under it too.
