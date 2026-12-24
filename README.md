# SnapHop CLI

SnapHop's products from the command line, built for AI agents. `snaphop` reaches the tools of each product behind
SnapHop's control plane, at `https://mcp.snaphop.ai/<product>`, one command per tool:

```sh
snaphop maps create-map --name "Coffee in Lisbon" \
  --markers '[{"position": [-9.1427, 38.7107], "title": "A Brasileira"}]'
snaphop sign tools
snaphop jobrobot call TOOL --args '{}'
```

It is one static executable with no dependencies outside Go's standard library. Each command calls one tool of the
product's MCP server, so it offers exactly what that server offers, and prints the tool's result as the product gave
it ([Stack ADR 0022](https://github.com/snaphop/snaphop-ai-stack/blob/main/docs/decisions/0022-one-snaphop-cli-for-every-products-tools.md);
ADRs [0001](docs/decisions/0001-call-the-mcp-server-for-parity.md) and
[0014](docs/decisions/0014-one-repository-for-every-products-tools.md)).

| Product | Commands |
| --- | --- |
| `maps`, SnapHop Maps | one per tool, generated from its tool file: `get-installation`, `create-map`, `list-maps`, `get-map`, `update-map`, `publish-map`, `list-releases`, `rollback-map`, `withdraw-map` (needs `--yes`), `list-activity`; and `tools`, `call`, `guide`, `ping` |
| `jobrobot`, SnapHop Job Robot | `tools`, `call`, `guide`, `ping`, until its tool file is copied |
| `sign`, SnapHop Sign | `tools`, `call`, `guide`, `ping`, until its tool file is copied |

`tools` is the product's live `tools/list`, with each tool's JSON Schema; `call TOOL --args JSON` calls any tool;
`guide` is the product's own instructions for agents; `ping` checks it answers.

`call` on `jobrobot` and `sign` has no `--yes` guard yet. Their tool files are not included in this build, so it
cannot tell which of their tools are destructive and calls any of them without asking for `--yes`. On `maps`, both
`withdraw-map` and `call withdraw_map` need it.

Local commands: `products` (what this build knows, offline), `auth` (keep a token, see which would be sent, revoke
it), `workspace` (list or choose the kept tokens' workspaces), `verify-release` (check a downloaded release's
signature), `skill` (the Agent Skill: print, install or pack it), `schema` (all of this as JSON), `version` and
`help`.

Accounts, people, invitations and API tokens are managed on [dash.snaphop.ai](https://dash.snaphop.ai), and so is
anything a person must confirm.

## Install

```sh
go install github.com/snaphop/snaphop-cli/cmd/snaphop@latest
```

Or download a binary from [Releases](https://github.com/snaphop/snaphop-cli/releases) and check it before running
it. From 0.10.0 each release carries `release-manifest.txt`, which names the tag, the commit and the SHA-256 of
`SHA256SUMS`, and `release-manifest.sig`, its ML-DSA-65 signature by a maintainer, made after rebuilding the tag to
the same bytes ([ADR 0020](docs/decisions/0020-sign-each-release-with-ml-dsa-65.md)). With a copy of `snaphop` you
already trust:

```sh
snaphop verify-release ~/Downloads/snaphop-v0.10.0 --tag v0.10.0
```

Download into a directory of its own: `verify-release` refuses one that holds anything `SHA256SUMS` does not list,
with `UNLISTED_FILE`. That includes a stray `.DS_Store` that Finder left, and a partial download such as
`snaphop-linux-amd64.part` or `.crdownload`: remove it, or download into a new directory. A build that is no tagged
release, such as one from `go build`, cannot tell an older release: unless `--tag` names the release, it says so with
`OLDER_NOT_CHECKED`.

Or with OpenSSL 3.5 or newer, then the manifest's `tag` and `sha256sums` by eye, then the files:

```sh
openssl pkeyutl -verify -pubin -inkey snaphop-cli-release.pem -rawin -in release-manifest.txt \
  -sigfile release-manifest.sig -pkeyopt context-string:snaphop-cli-release
sha256sum release-manifest.txt SHA256SUMS
sha256sum -c SHA256SUMS --ignore-missing
```

The release public key is [`snaphop-cli-release.pem`](snaphop-cli-release.pem), built into `snaphop` from 0.10.0.
Its `key-sha256`, the SHA-256 of its DER, which each manifest names, is
`25663fbfeb63d496e421a888158a9e8a8113f6bcb2e2975a9546e37c6fa5a1af`. Check a copy with
`openssl pkey -pubin -in snaphop-cli-release.pem -outform DER | sha256sum`.

`snaphop-maps`, the command snaphop-maps-cli 0.9.0 installed, is built beside it until 2027-06-30. It runs
`snaphop maps COMMAND` with 0.9.0's names, flags and exit statuses, warns `RENAMED` on every run, and refuses
`--api-key` (exit status 2): set `$SNAPHOP_TOKEN` instead.

To build every platform yourself, run `make -j dist`. The binaries go in `dist/`, next to their `SHA256SUMS`.

## Tokens

A workspace's owner or admin signs in to [dash.snaphop.ai](https://dash.snaphop.ai), opens **API tokens** and
creates one with the product's scopes, such as `maps:workspace:write`. The token belongs to that one workspace and
decides it, so no command names a workspace. A command sends the first credential it finds:

| Source | Sent as | Sent only to |
| --- | --- | --- |
| `$SNAPHOP_AGENT_SESSION`, on a contained VM | `SnapHop-Agent-Session`, no `Authorization` | `$SNAPHOP_MCP_URL/<product>`, the host's proxy; refused without it |
| `$SNAPHOP_TOKEN_COMMAND`, a JSON array: a program that prints a token | bearer header | `$SNAPHOP_MCP_URL/<product>`, or `https://mcp.snaphop.ai/<product>` |
| `$SNAPHOP_TOKEN` | bearer header | the same |
| a kept token, for the active workspace or `--workspace` | bearer header | the control plane it was kept for, and no other |

`--url` alone never sends any of them anywhere. No flag takes a token, and no output ever holds one: a token echoed
back, by a mistyped command line or an error body, is `[REDACTED]`
([ADRs 0016](docs/decisions/0016-keep-tokens-in-the-keychain.md) and
[0017](docs/decisions/0017-run-a-program-for-a-token.md)).

```sh
snaphop auth login --with-token --workspace ws_01JQ... < token-file   # reads one token from standard input
snaphop auth status                                                   # where a command's token comes from, never the token
snaphop workspace list
snaphop workspace use ws_01JQ...
snaphop auth logout                                                   # revokes it, then forgets it
```

A kept token goes in the system keychain, with no secret on any command line: the macOS keychain through
`/usr/bin/security -i`, the Secret Service through `secret-tool`, which reads it from standard input, or the Windows
Credential Manager, called directly. Where none can be reached, it goes in `<config dir>/snaphop/credentials.json`,
mode `0600`, with a `CREDENTIALS_IN_FILE` warning. A keychain protects the token at rest only: any program of the
same user can read it, as it could read the file. Tokens last 24 hours by default.

`$SNAPHOP_TOKEN_COMMAND` runs its program directly, with no shell, for at most 10 seconds, reads at most 4 KiB of
its output, which must be one token, and never shows what it wrote to standard error.

| Variable | Default |
| --- | --- |
| `SNAPHOP_MCP_URL` | `https://mcp.snaphop.ai`; another control plane's MCP host, such as a local one. A product's server is its address and `/<product>` |
| `SNAPHOP_API_URL` | `https://api.snaphop.ai`; that control plane's API, for `auth login` and `auth logout`. With `SNAPHOP_MCP_URL` set and this not, nothing goes to `api.snaphop.ai` |
| `SNAPHOP_MAPS_URL` | none; SnapHop Maps' MCP server alone, as 0.9.0 read it, until the alias goes. A bare address is a Maps plane, at `/mcp` |
| `SNAPHOP_TOKEN`, `SNAPHOP_TOKEN_COMMAND`, `SNAPHOP_AGENT_SESSION` | none; see above |

Every https request is TLS 1.3 offering only the hybrid post-quantum `X25519MLKEM768` exchange, and a server or
proxy that settles on anything else is refused, `TLS_REFUSED`, with no opt-out
([ADR 0019](docs/decisions/0019-offer-only-the-hybrid-key-exchange.md)). Plain http goes only to this machine, and
redirects are never followed.

## Maps

```sh
snaphop maps create-map --name "Coffee in Lisbon" --style positron \
  --markers '[{"position": [-9.1427, 38.7107], "title": "A Brasileira", "description": "Open since 1905"},
              {"position": [-9.1365, 38.7139], "title": "Fabrica Coffee Roasters", "color": "#b5452b"}]'
snaphop maps list-maps
snaphop maps get-map MAP_ID
snaphop maps update-map MAP_ID --name "Coffee in Lisbon, 2026"   # publishes unless --publish=false
snaphop maps list-releases MAP_ID
snaphop maps rollback-map MAP_ID --release 1
snaphop maps withdraw-map MAP_ID --yes
```

Positions are `[longitude, latitude]`. `published.page` in the answer is the link to give a person. A JSON flag
takes JSON inline, `@file` or `-` for standard input, and `--args` takes a tool's whole argument object, which flags
override, so a draft from `get-map` goes back as it is:

```sh
snaphop maps get-map MAP_ID | jq '.draft' > draft.json
snaphop maps create-map --args @draft.json
```

## Output and exit statuses

On success, standard output holds one JSON document: the tool's structured result, exactly as the product returned
it. `--pretty` indents it. On failure, standard error holds `{"error": {"code", "message", "hint", ...}}`, one JSON
document per line. `code` is the product's own when it refused, and `hint` the next step. A warning is
`{"warning": {...}}` and changes no exit status.

| Status | Meaning |
| --- | --- |
| 0 | Done. |
| 1 | This program could not do its own part, such as running `$SNAPHOP_TOKEN_COMMAND`, reading a kept token or verifying a release. Nothing was sent to a product. `auth logout` may still have revoked the token before it failed to forget it; `error.message` says whether. |
| 2 | The command line or the environment is wrong or incomplete. Nothing was sent. |
| 3 | The product refused and changed nothing. `PERSON_REQUIRED` means only a person can do it, on dash. |
| 4 | The exchange failed. Unless `error.outcomeKnown` is true, it may have been carried out; `error.hint` says what to check. |
| 5 | SnapHop Maps only: the map was saved but its publication was refused. Standard output holds the map. |
| 6 | `auth login` received a token but could not keep it. `error.revoked` says whether it was revoked. |
| 7 | The command did its part, but standard output could not take the answer. `error.hint` says what became of it. |
| 8 | Proposed: nothing is applied until a person confirms it on dash. Standard output holds the answer, with its `link`. Do not repeat it. |

([ADR 0018](docs/decisions/0018-exit-8-for-a-proposal.md).) `snaphop schema` returns all of this as JSON.

## Skills for AI assistants

[`skills/snaphop/SKILL.md`](skills/snaphop/SKILL.md) is an [Agent Skill](https://agentskills.io) that teaches an
assistant to use this CLI: where tokens come from and never go, coordinates longitude first, confirming before a
withdrawal, what a proposal is and what each error means. The binary carries it, so it always matches the version
you run:

| Assistant | Install | Where it goes |
| --- | --- | --- |
| Claude Code | `snaphop skill install --client claude` | `~/.claude/skills/snaphop` |
| OpenAI Codex | `snaphop skill install --client codex` | `~/.agents/skills/snaphop` |
| Gemini CLI | `snaphop skill install --client gemini` | `~/.gemini/skills/snaphop` |
| Grok Build | `snaphop skill install --client grok` | `~/.grok/skills/snaphop` |
| Cursor | `snaphop skill install --client cursor` | `~/.cursor/skills/snaphop` |
| Any client reading `.agents/skills` | `snaphop skill install --client agents` | `~/.agents/skills/snaphop` |
| claude.ai, ChatGPT, model APIs | Upload the zip from `snaphop skill pack`, also attached to each release | — |

Add `--project DIR` to install into one project. The install writes only the skill's own files, inside that
directory, and never through a link.

## Develop

`make check` runs `gofmt`, `go vet`, the build, and every test with the race detector in random order, and fails
unless every statement is covered. `./scripts/ci-local.sh` also builds every platform, runs `govulncheck` and
`make security` (policy tests and the full Trivy gate). Commands come from each product's copied tool file:
see [ADR 0015](docs/decisions/0015-generate-commands-from-each-products-tool-file.md) and
[CONTRIBUTING.md](CONTRIBUTING.md). No workflow here releases (ADRs 0008 and 0020).

## Repository guidance

The [requirements](REQUIREMENTS.md), [architecture](docs/architecture.md), [design contract](DESIGN.md),
[security policy](SECURITY.md) and [code review guide](CODE_REVIEW.md) define its boundaries. The
[documentation index](docs/README.md) links configuration, operations, verification, embedding, traceability and
the [decisions](docs/decisions/README.md). Repository development skills live under `.agents/skills/`, with Claude
links under `.claude/skills/`, separate from the usage skill the binary distributes.

This repository was seeded with the history of [snaphop-maps-cli](https://github.com/snaphop/snaphop-maps-cli),
whose 0.9.0 is its last release.

## License

[MIT](LICENSE).
