# Architecture

`snaphop` is a static Go executable with no runtime dependency outside the standard library. It is a client of
each product's stateless Streamable HTTP MCP endpoint behind the control plane, not a second implementation of any
product ([ADR 0001](decisions/0001-call-the-mcp-server-for-parity.md), Stack ADR 0022).

## Boundaries

- `cmd/snaphop/`: entry point, version and process exit handling. `cmd/snaphop-maps/`: the alias, built until
  2027-06-30 ([ADR 0014](decisions/0014-one-repository-for-every-products-tools.md)).
- `internal/catalog/`: each product's copied tool file and its source record, the generator `go generate` runs, and
  the committed table it writes ([ADR 0015](decisions/0015-generate-commands-from-each-products-tool-file.md)).
- `internal/cli/`: the products and their overlays, local commands, argument parsing, help and schema, credential
  choice and binding, keychains and the token command, hybrid-only TLS, release verification, diagnostics and
  command orchestration.
- `internal/credentials/`: the kept tokens' file, its lock, atomic `0600` writes and exposure check
  ([ADR 0016](decisions/0016-keep-tokens-in-the-keychain.md)).
- `internal/mcp/`: JSON-RPC requests to an MCP endpoint, bounded response reading, structured results, proposals
  and transport errors.
- `internal/atomicfile/`: complete file replacement and confined writes, used by the credentials file and the skill.
- `skills/`: the embedded usage skill; `.agents/skills/`: development review workflows, linked from `.claude/skills/`.
- `scripts/`: coverage, local verification and release tooling, including the release manifest. `security/`: scanner
  policy and regression suite.

A command reads the product, finds its command in the generated table or the local one, parses its arguments, works
out the product's address, chooses the credential bound to that address, then calls one MCP tool or method. Tool
results go to stdout unchanged apart from JSON formatting and redaction of any secret the run holds. Refusals and
failed exchanges go to stderr with stable codes and hints. A proposal exits 8. Unknown outcomes remain unknown;
there is no automatic retry that could duplicate a change.

The product owns validation, workspace authorization, confirmation classes and limits. Its changes reach this CLI
through a new copy of its tool file and a release, never through logic copied here.

[SECURITY.md](../SECURITY.md) defines credential, transport, release and public CI boundaries.
[Operations](operations.md) describes the release owner and [verification](verification.md) the evidence limits.
