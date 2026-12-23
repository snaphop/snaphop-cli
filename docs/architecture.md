# Architecture

`snaphop-maps` is a static Go executable with no runtime dependency outside the standard library. It is a client
of the service's stateless Streamable HTTP MCP endpoint, not a second map implementation ([ADR 0001](decisions/0001-call-the-mcp-server-for-parity.md)).

## Boundaries

- `cmd/snaphop-maps/`: entry point, version and process exit handling.
- `internal/cli/`: command table, argument parsing, help and schema, token selection, diagnostics and command orchestration.
- `internal/mcp/`: JSON-RPC requests to the MCP endpoint (`https://mcp.snaphop.ai/maps` behind the control plane,
  or `/mcp` on a local plane, [ADRs 0012](decisions/0012-reach-maps-behind-the-control-plane.md) and
  [0013](decisions/0013-make-0-9-0-the-final-release.md)), bounded response reading, structured results and transport errors.
- `internal/atomicfile/`: complete file replacement and confined writes used by skill installation and packing.
- `skills/`: embedded usage skill; `.agents/skills/`: development review workflows, linked from `.claude/skills/`.
- `scripts/`: coverage, local verification and release tooling. `security/`: scanner policy and regression suite.

A command writes the `DEPRECATED` warning, reads the table, parses its arguments, selects the intended service and token, then calls one
MCP tool or method. Tool results go to stdout unchanged apart from JSON formatting. Service refusal and exchange
failure go to stderr with stable codes and hints. Unknown outcomes remain unknown; there is no automatic retry
that could duplicate a mutation. Nothing is kept on disk.

Help, schema and parsing share a table. `TestEveryToolIsACommand` checks the table against the service's recorded
`tools/list`. The usage skill is embedded and tested against commands and executable examples. The service owns
validation, workspace authorization, draft merging, publication, viewer rendering and limits. Its changes may
require a fixture refresh and a new CLI release, but do not justify implementing its logic here.

[SECURITY.md](../SECURITY.md) defines token, transport and public CI boundaries.
[Operations](operations.md) describes the release owner and [verification](verification.md) the evidence limits.
