# 0014 — One repository, snaphop-cli, for every product's tools, and the snaphop-maps alias

Accepted 2026-12-23. Carries out decisions 1 to 3 of SnapHop's Stack ADR 0022, "One `snaphop` command line for
every product's tools", which the owner accepted on 2026-12-23. Follows [0013](0013-make-0-9-0-the-final-release.md),
which made snaphop-maps-cli 0.9.0 its last release.

## Context

- snaphop-maps-cli reaches one product. Job Robot and Sign serve their tools on `https://mcp.snaphop.ai` too, behind
  the same control plane and the same API tokens, and more products follow.
- Renaming the public repository would leave `go install github.com/snaphop/snaphop-maps-cli/...@latest` resolving to
  whatever the renamed module tags next, under a module path that no longer matches. A new repository keeps the old
  path frozen at 0.9.0, with its deprecation notice.
- People and agents have scripts that run `snaphop-maps COMMAND`. 0.9.0 still takes `--api-key`, with a warning.

## Decision

- This repository, `snaphop/snaphop-cli`, is seeded with snaphop-maps-cli's full history and none of its tags. Its
  module is `github.com/snaphop/snaphop-cli`, its binary `snaphop`, from `cmd/snaphop`, and its versions continue
  from 0.10.0. It stays Go on the standard library.
- A command is `snaphop PRODUCT COMMAND`, where `PRODUCT` is the control plane's slug (`maps`, `jobrobot`, `sign`).
  Every product has `tools`, `call`, `guide` and `ping`; a product with a copied tool file also has a command per
  tool ([0015](0015-generate-commands-from-each-products-tool-file.md)). Local commands stay top level:
  `products`, `auth`, `workspace`, `verify-release`, `skill`, `schema`, `version` and `help`.
- `snaphop products` lists the products this build knows, each with its MCP server and its copied tool file's
  commit, SHA-256 and number of tools. It reads nothing remote.
- Until 2027-06-30, releases also build `snaphop-maps`, from `cmd/snaphop-maps`: a small main that runs a 0.9.0
  command line as `snaphop maps ...`, with 0.9.0's command names, flags and exit statuses. Its own local commands
  map to snaphop's: `version`, `schema`, `skill` and `help` as themselves, `credentials` as `auth status`. Every run
  first writes `{"warning": {"code": "RENAMED", ...}}` to standard error, which changes no exit status.
- The alias refuses `--api-key`, in any spelling, with `SECRET_ON_COMMAND_LINE`, exit status 2, before anything is
  read or sent: snaphop takes no secret on a command line. The hint says to set `$SNAPHOP_TOKEN`.
- `$SNAPHOP_MAPS_URL` is read for `maps` alone until the alias goes, and wins over `$SNAPHOP_MCP_URL` for it. An
  address with a path is the MCP server; a bare one is a Maps plane, whose server is at `/mcp`, as 0.9.0 read it.
- The Agent Skill becomes `skills/snaphop/SKILL.md`, with a section per product; `snaphop skill pack` writes
  `snaphop-skill.zip`.

## Consequences

- `go install github.com/snaphop/snaphop-maps-cli/cmd/snaphop-maps@latest` keeps installing 0.9.0, and
  `go install github.com/snaphop/snaphop-cli/cmd/snaphop@latest` installs this.
- A script that passes `--api-key` stops with exit status 2 under the alias, and says what to do instead.
- After 2027-06-30 a release drops `cmd/snaphop-maps`, `$SNAPHOP_MAPS_URL` and the Makefile's `ALIASES`, under a new
  ADR here.
