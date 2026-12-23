# 0015 — Generate commands from each product's tool file

Accepted 2026-12-23. Carries out decisions 4 and 9 of Stack ADR 0022. Keeps [0001](0001-call-the-mcp-server-for-parity.md):
the CLI calls the product's MCP server, and re-implements none of its rules.

## Context

- snaphop-maps-cli kept a hand-written command table and a fixture of Maps' `tools/list` that a test held it to.
  For three products and then more, a table per product by hand would drift, and its errors would be found late.
- Each product's MCP server on `mcp.snaphop.ai` already states every tool, its arguments as JSON Schema, and its
  annotations. Stack ADR 0022 has each product commit that list as `docs/mcp-tools.json` and test it against its own
  server.

## Decision

- A maintainer copies a product's file, after the product deploys and once the owner has confirmed that product, to
  `internal/catalog/<product>.json`, and writes `internal/catalog/<product>.source.json` beside it: the product's
  slug, the file's name, the product commit it came from and the file's SHA-256.
- `go generate ./internal/catalog` runs `internal/catalog/generate`, which reads only those copies. It refuses a
  source whose SHA-256, slug or file does not match, a field it does not know, a tool or flag that would take a
  reserved name (`call`, `guide`, `help`, `ping`, `tools`; `args`, `help`, `pretty`, `timeout`, `url`,
  `workspace`, `yes`), and two tools or two arguments with the same command or flag. It writes
  `internal/catalog/catalog_gen.go`, which is committed and reviewed. The build never reads a product.
- A tool is a command in kebab case, `create_map` as `create-map`; an argument is a flag in kebab case, of the JSON
  Schema type it has: `string`, `integer`, `number`, `boolean`, and JSON (inline, `@file` or `-`) for anything else.
  Its schema is kept and shown in `help` and `schema`. Properties keep the order the file gives them.
- A tool is read-only or destructive only when its annotations say so explicitly. Only a tool with
  `destructiveHint: true` takes `--yes` ([0018](0018-exit-8-for-a-proposal.md)).
- A small hand-written overlay per product (`internal/cli/overlay_<product>.go`) adds only what a schema cannot
  say: a positional argument, an example, what to do when an answer is lost, refusal hints, the scopes a token
  needs, and Maps' own exit status 5. `TestEveryOverlayNamesWhatTheToolFileHas` fails when it names a tool or
  argument the copy lacks, and `TestEveryToolIsACommand` when a tool has no command.
- `snaphop version` and `snaphop products` print each copy's product commit and SHA-256.
- Maps' copy is the fixture 0.9.0 tested against, taken at snaphop-maps commit
  `5e3587c2d03df3366fa318c1d4a2a80be3c5e7b2`, the last to change `McpTools.java`; its strings match that file.
  Maps does not commit `docs/mcp-tools.json` yet, so the next copy comes from there once it does.
- Job Robot and Sign have no copy yet, so they have `tools`, `call`, `guide` and `ping` only.

## Consequences

- A product's change reaches the CLI in a release that copies its new file; until then `call` and `--args` reach
  any tool, and an `UNKNOWN_TOOL` for a tool the copy has says to update snaphop.
- CI here never reaches a product: the repository is public and holds no token.
