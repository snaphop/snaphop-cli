# AGENTS.md

This repository builds the SnapHop CLI, `snaphop`, and until 2027-06-30 its `snaphop-maps` alias. It is designed for
AI agents first, and it is written in Go as a single static executable that depends on nothing outside the standard
library. It carries out Stack ADR 0022, "One `snaphop` command line for every product's tools". Read `README.md` and
`REQUIREMENTS.md` for what it does, `CONTRIBUTING.md` for how to change it, `docs/architecture.md` for its
boundaries, and `SECURITY.md` before changing how tokens are found, kept or sent, how TLS is set up, or how releases
are verified. Read `DESIGN.md` before changing commands or output, `CODE_REVIEW.md` when reviewing changes, and
`docs/operations.md` before release work. Record material decisions in `docs/decisions/` and observable changes in
`CHANGELOG.md`.

Core invariants:

- **Parity with each product's MCP server, by construction.** Every product command calls one tool or method of
  that product's MCP server (`https://mcp.snaphop.ai/<product>`; stateless Streamable HTTP, JSON responses) with the
  arguments given, and prints the tool's structured result exactly as it came. Never re-implement a product's logic
  here: validation, limits and refusal codes belong to the product (ADR 0001).
- **Commands come from copied tool files.** `internal/catalog/<product>.json` is a product's `tools/list`, copied
  after it deploys, with `<product>.source.json` naming its commit and SHA-256. `go generate ./internal/catalog`
  builds `catalog_gen.go` from the copies alone; commit both. The hand-written overlay in
  `internal/cli/overlay_<product>.go` adds only what a schema cannot say (ADR 0015). Never edit `catalog_gen.go` by
  hand, and never commit a product's copy before the owner has confirmed that product.
- **Agent-first output.** On success, stdout holds one JSON document. On failure, stderr holds one JSON error per
  line with a stable `code` and a `hint`, and the exit status comes from the table in `commands.go`, 0 to 8. Never
  print prose to stdout, never change what an existing exit status means, and never put a token or an agent session
  in any output.
- **Credentials go only where they are bound.** `$SNAPHOP_AGENT_SESSION` only to `$SNAPHOP_MCP_URL`'s proxy;
  `$SNAPHOP_TOKEN_COMMAND`'s token and `$SNAPHOP_TOKEN` only to the plane the environment names; a kept token only to
  the control plane it was kept for. `--url` alone sends nothing. No flag takes a secret, and no secret is ever a
  program's argument (ADRs 0016 and 0017). TLS 1.3 offers only `X25519MLKEM768` (ADR 0019). Redirects are never
  followed.
- **The CLI confirms nothing for a person.** `--yes` exists only for a tool whose annotations say
  `destructiveHint: true`; a proposal exits 8 with its dash link (ADR 0018).
- **The skill is part of the interface.** `skills/snaphop/SKILL.md` is the Agent Skill every assistant reads
  (ADR 0003), and the binary embeds it. Change it in the same change as any command, flag, error or behaviour an
  agent relies on. Its tests check its frontmatter, that it shows every command, and run every example in its code
  blocks.
- **Nothing outside the standard library.** Adding a module dependency needs an ADR.

Run `make check` before handoff. It runs `gofmt`, `go vet`, the build, and every test under the race detector in
random order, and it fails unless every statement in the module is covered: the floor is 100.0% and never drops, on
Linux, macOS and Windows alike. Write tests with `t.Parallel()` against the fake service in
`internal/cli/harness_test.go`, which runs with no keychain and no program unless a test gives one. Mutate no package
state except in `cmd/*/main_test.go`. `./scripts/ci-local.sh` is the full handoff check: it also runs `make -j
dist`, `govulncheck`, and `make security` for policy tests and the full pinned Trivy gate. It needs Python 3.11+,
Docker with Buildx and network access. Anything touching a keychain is also run natively on that system.

This repository is public. CI runs only on GitHub-hosted runners with a read-only token and no secrets, because pull
requests from forks run there. Never add a self-hosted runner, a secret, a write permission or
`pull_request_target`. No workflow here releases (ADRs 0008 and 0020): snaphop-build-deploy's CLI Release builds a
draft, and a maintainer rebuilds, signs with the release key on their own machine, and publishes. Keep
`scripts/release-*.sh`, `scripts/ci-local.sh` and `make dist` working as `CONTRIBUTING.md` shows. Cutting a release
is a maintainer's decision that no routine change implies. Never commit a real token, a private key or production
data. Test against a local plane, never on production.

## Repository review skills and documentation

Asked to review a whole queue, follow its repository-local skill ([ADR 0010](docs/decisions/0010-adopt-repository-review-skills-and-documentation.md)):

- [`review-bugs`](.agents/skills/review-bugs/SKILL.md) for all open bug reports.
- [`review-enhancements`](.agents/skills/review-enhancements/SKILL.md) for all enhancement requests.
- [`review-prs`](.agents/skills/review-prs/SKILL.md) for open pull requests.
- [`review-documentations`](.agents/skills/review-documentations/SKILL.md) for the complete documentation set.

Canonical skills live under `.agents/skills/`; `.claude/skills/` links to them. These development workflows are
separate from the embedded usage skill in `skills/snaphop/`. Review alone does not authorize external tracker
changes, merging or branch deletion. Follow the scope the user authorized. The CLI has no design-system update skill.

The [documentation index](docs/README.md) links configuration, operations, verification, embedding guidance,
requirements traceability and the [ADR index](docs/decisions/README.md). Keep them current with related changes.
