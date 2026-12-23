# SnapHop Maps CLI

> **Deprecated.** 0.9.0 is the last release of `snaphop-maps`. The `snaphop` command, from
> [snaphop/snaphop-cli](https://github.com/snaphop/snaphop-cli), replaces it, and `snaphop maps COMMAND` will do what
> `snaphop-maps COMMAND` does ([ADR 0013](docs/decisions/0013-make-0-9-0-the-final-release.md)). Every run says so
> on standard error, as a `DEPRECATED` warning that changes no exit status.

SnapHop Maps from the command line, built for AI agents. The SnapHop Maps CLI, `snaphop-maps`, publishes interactive
web maps with plain-text markers at a stable link and as embeddable HTML, through SnapHop Maps behind SnapHop's
control plane, at `https://mcp.snaphop.ai/maps`.

It is one static executable with no dependencies. Each command calls one tool of the service's MCP server, so the
CLI offers exactly what the MCP server offers:

| Command          | MCP tool         | What it does                                                        |
| ---------------- | ---------------- | ------------------------------------------------------------------- |
| `get-installation` | `get_installation` | Styles, basemap and delivery that apply to every map here       |
| `create-map`     | `create_map`     | Create a map and, unless `--publish=false`, publish it              |
| `list-maps`      | `list_maps`      | List the workspace's maps                                           |
| `get-map`        | `get_map`        | Read a map: its whole draft, version, page link and embed codes     |
| `update-map`     | `update_map`     | Replace the fields given, keep the rest, and publish                |
| `publish-map`    | `publish_map`    | Publish the current draft as the next release                       |
| `list-releases`  | `list_releases`  | List a map's releases, newest first                                 |
| `rollback-map`   | `rollback_map`   | Make an earlier release live again; the draft is left as it is      |
| `withdraw-map`   | `withdraw_map`   | Take a map down for good (needs `--yes`)                            |
| `list-activity`  | `list_activity`  | The workspace's events of the last month, a page at a time          |
| `call`           | any              | Call any tool by name with `--args` JSON                            |
| `tools`          | `tools/list`     | The service's tools and the JSON Schema of their arguments, live    |
| `guide`          | `initialize`     | The service's own instructions for agents, with this installation's limits |
| `ping`           | `ping`           | Check that the service answers                                      |

Local commands: `credentials` (where the API token a command would send comes from, never the token itself),
`skill` (the Agent Skill for this CLI: print, install or pack it), `schema` (this program described as JSON),
`version` and `help`.

Accounts, people, invitations and API tokens are managed on [dash.snaphop.ai](https://dash.snaphop.ai). 0.9.0
dropped the commands for the eight tools that moved there, and SnapHop Maps API keys, which stopped working on
2026-12-01.

## Install

```sh
go install github.com/snaphop/snaphop-maps-cli/cmd/snaphop-maps@v0.9.0
```

`@latest` installs the same, since no later version is released here, and `go install` reports the module's
deprecation.

Or download a binary from [Releases](https://github.com/snaphop/snaphop-maps-cli/releases). Each is built from
the tagged commit; check the download before running it:

```sh
sha256sum -c SHA256SUMS --ignore-missing
```

Releases after v0.2.2 carry no build provenance attestation (ADR 0007, ADR 0008). To be sure a binary matches the source,
`go install` the tag or build it yourself.

To build every platform yourself, run `make -j dist`. The binaries go in `dist/`, rebuilt each time, next to their
`SHA256SUMS`.

## Use

The user, as an owner or admin of the workspace, signs in to [dash.snaphop.ai](https://dash.snaphop.ai), opens
**API tokens** and creates a token for SnapHop Maps: `maps:workspace:read` to read maps, and `maps:workspace:write`
to create, change, publish and withdraw them. The token is shown once and belongs to that one workspace. Put it in
`$SNAPHOP_TOKEN` in the environment the agent runs in, from a password manager or a secret store, never on a command
line:

```sh
snaphop-maps credentials   # keySource "token", url https://mcp.snaphop.ai/maps

# Create a map and publish it. published.page in the answer is the link to give a person.
snaphop-maps create-map --name "Coffee in Lisbon" --style positron \
  --markers '[{"position": [-9.1427, 38.7107], "title": "A Brasileira", "description": "Open since 1905"},
              {"position": [-9.1365, 38.7139], "title": "Fabrica Coffee Roasters", "color": "#b5452b"}]'

snaphop-maps list-maps
snaphop-maps get-map MAP_ID
snaphop-maps update-map MAP_ID --name "Coffee in Lisbon, 2026"   # publishes unless --publish=false
snaphop-maps list-releases MAP_ID
snaphop-maps rollback-map MAP_ID --release 1                    # make release 1 live again
snaphop-maps withdraw-map MAP_ID --yes
```

Positions are `[longitude, latitude]`: longitude first. Text is plain and is never read as HTML or Markdown.
Without a view, a map opens on all of its markers.

A JSON flag (`--markers`, `--view`, `--controls`, `--args`) takes JSON inline, `@file` or `-` for standard input.
`--args` takes a tool's whole argument object, and flags override its fields, so a draft from `get-map` goes back
as it is:

```sh
snaphop-maps get-map MAP_ID | jq '.draft' > draft.json
snaphop-maps create-map --args @draft.json
```

A token is revoked, and a new one created, on the dashboard's **API tokens** page. An error carries
`correlationId`, the control plane's name for the request, to give SnapHop in a report. An `API_MOVED` answer
(exit status 3) means something answered as SnapHop Maps' old address; its hint says what to do, and the CLI never
sends the token, or anything else, to another address by itself.

## Skills for AI assistants

[`skills/snaphop-maps/SKILL.md`](skills/snaphop-maps/SKILL.md) is an [Agent Skill](https://agentskills.io). It
teaches an assistant when to reach for SnapHop Maps and how to use this CLI well: coordinates longitude first,
confirming before a withdrawal, keeping the token secret, and what each error means. Claude, ChatGPT and Codex, Gemini, Grok, Cursor and the other clients that follow the standard all
read the same file. The binary carries it too, so the skill always matches the version you run:

| Assistant                     | Install                                                   | Where it goes                   |
| ----------------------------- | --------------------------------------------------------- | ------------------------------- |
| Claude Code                   | `snaphop-maps skill install --client claude`              | `~/.claude/skills/snaphop-maps` |
| OpenAI Codex                  | `snaphop-maps skill install --client codex`               | `~/.agents/skills/snaphop-maps` |
| Gemini CLI                    | `snaphop-maps skill install --client gemini`              | `~/.gemini/skills/snaphop-maps` |
| Grok Build                    | `snaphop-maps skill install --client grok`                | `~/.grok/skills/snaphop-maps`   |
| Cursor                        | `snaphop-maps skill install --client cursor`              | `~/.cursor/skills/snaphop-maps` |
| Any client reading `.agents/skills` | `snaphop-maps skill install --client agents`        | `~/.agents/skills/snaphop-maps` |
| claude.ai, ChatGPT, model APIs | Upload the zip from `snaphop-maps skill pack` (attached to each release from v0.2.0) | — |

Add `--project DIR` to install the skill into one project instead of your home directory. The install writes only
the skill's own files, only inside that directory: it refuses a skill directory that is a link or a link that
leads outside it, and replaces a link where a file goes rather than writing through it. `snaphop-maps skill`
prints it, which an assistant can read to learn the CLI in one step. A skill needs a client that can run the binary.
An assistant without a shell can use the same service as an MCP server at `https://mcp.snaphop.ai/maps`, with an
API token.

## Output and exit statuses

On success, standard output holds one JSON document: the tool's structured result, exactly as the service returned
it. `--pretty` indents it. On failure, standard error holds `{"error": {"code", "message", "hint", ...}}`, one JSON
document per line, `--pretty` or not. When the service refused, `code` is the service's own code, or `REFUSED`
when it gave none, the error holds every field the service gave, and `hint` is the next step to take: this
program's for the codes it knows, and otherwise the service's own. A 401 that is not the service's own refusal,
such as a proxy's, is `HTTP_401` with exit status 4 and says nothing about the token. A warning, such as
`DEPRECATED` or `SECRET_ON_COMMAND_LINE`, is `{"warning": {...}}` on standard error and does not change the exit
status.

| Status | Meaning                                                                                                 |
| ------ | ------------------------------------------------------------------------------------------------------- |
| 0      | Done.                                                                                                   |
| 1      | This program could not do its own part, such as reading standard input. Nothing was sent.               |
| 2      | The command line is wrong or incomplete. Nothing was sent.                                              |
| 3      | The service refused the request and changed nothing.                                                    |
| 4      | The exchange failed. Unless `error.outcomeKnown` is true, the request may still have been carried out, and `error.hint` says what to check before repeating it. |
| 5      | The map was saved but its publication was refused. Standard output holds the map, with `publicationError`. |
| 6      | Not used since 0.9.0, which keeps no key.                                                               |
| 7      | The command did its part, but standard output could not take the answer. `error.hint` says what became of it. |

`snaphop-maps schema` returns all of this, every command and every flag as JSON.

## API tokens

A command sends the first token it finds, `--api-key` and then `$SNAPHOP_TOKEN`, as an `Authorization` bearer
header, and keeps none. `--api-key` reaches shell history and the list of processes, so every use warns
`SECRET_ON_COMMAND_LINE`. `$SNAPHOP_TOKEN` is only sent to the service the environment names, `$SNAPHOP_MAPS_URL`
or else `https://mcp.snaphop.ai/maps`, so `--url` alone cannot send it anywhere else (ADRs 0004 and 0012). No
request carries an `Origin` header. A token never appears in an error or a warning: one echoed back, by a mistyped
command line or by an error body, is shown as `[REDACTED]`, and so is anything shaped like a SnapHop API token or an
old SnapHop Maps key. An `apiKey` in `--args` is refused (`API_KEY_ARGUMENT`): no tool takes one.

0.9.0 reads no SnapHop Maps API key: `$SNAPHOP_MAPS_API_KEY`, the credentials file and `--credentials` are gone. An
old `snaphop-maps/credentials.json` under the user's configuration directory is left as it was, unread, and may be
deleted.

| Variable           | Default                                     |
| ------------------ | ------------------------------------------- |
| `SNAPHOP_MAPS_URL` | `https://mcp.snaphop.ai/maps`. An address with a path is the MCP server itself; `/mcp` is added to a bare one. The host `maps.snaphop.ai` is refused |
| `SNAPHOP_TOKEN`    | none; a SnapHop API token from dash.snaphop.ai, only sent to `SNAPHOP_MAPS_URL`'s service, or `https://mcp.snaphop.ai/maps` |

Plain `http` is refused except to this machine (`localhost` or a loopback address, such as `127.0.0.1` or `::1`), so
a token is never sent in the clear. `localhost` is always reached at `127.0.0.1` or `::1`, whatever a hosts file or
resolver says. The CLI follows no redirects. TLS is Go's own, which offers the hybrid post-quantum `X25519MLKEM768`
exchange by default.

## Develop

`make check` runs `gofmt`, `go vet`, the build, and every test with the race detector in random order. It fails
unless every statement in the module is covered. `./scripts/ci-local.sh` also builds every platform concurrently
and runs `govulncheck` and `make security` (policy tests and the full Trivy gate). The full check requires
Python 3.11+, Docker with Buildx and network access; see [security/README.md](security/README.md).
No workflow here releases: a maintainer presses SnapHop's release workflow, which turns
Unreleased in `CHANGELOG.md` into the next version, tags it and publishes it (ADR 0008). See [CONTRIBUTING.md](CONTRIBUTING.md), [AGENTS.md](AGENTS.md)
and [docs/decisions](docs/decisions).

## Repository guidance

The CLI follows SnapHop Maps' project-documentation and review-skill structure, adapted to this Go client.
The [requirements](REQUIREMENTS.md), [architecture](docs/architecture.md), [design contract](DESIGN.md) and
[code review guide](CODE_REVIEW.md) define its boundaries. See the [documentation index](docs/README.md) for
[configuration](docs/configuration.md), [operations](docs/operations.md), [verification](docs/verification.md),
[embedding](docs/embedding.md), [traceability](docs/requirements-traceability.md) and [decisions](docs/decisions/README.md).

Repository development skills cover [bugs](.agents/skills/review-bugs/SKILL.md),
[enhancements](.agents/skills/review-enhancements/SKILL.md), [pull requests](.agents/skills/review-prs/SKILL.md) and
[documentation](.agents/skills/review-documentations/SKILL.md). They live under `.agents/skills/` with Claude
links under `.claude/skills/`, and are separate from the usage skill the binary distributes.

## License

[MIT](LICENSE).
