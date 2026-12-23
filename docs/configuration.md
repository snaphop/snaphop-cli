# Configuration

Use `snaphop-maps schema` for every command and flag, and `snaphop-maps help COMMAND` for one command.
The authoritative global flag definitions are in [`internal/cli/commands.go`](../internal/cli/commands.go).

| Setting | Default and behavior |
| --- | --- |
| `--url`, `SNAPHOP_MAPS_URL` | `https://mcp.snaphop.ai/maps`; the flag selects the service for this invocation. An address with a path is the MCP server itself; `/mcp` is added to a bare one. The host `maps.snaphop.ai` is refused |
| `SNAPHOP_TOKEN` | A SnapHop API token from `https://dash.snaphop.ai`, sent only to `SNAPHOP_MAPS_URL`'s service, or the default |
| `--api-key` | A token in place of `SNAPHOP_TOKEN`, sent to the service `--url` names; every use warns `SECRET_ON_COMMAND_LINE` |
| `--timeout` | `60s`, a positive Go duration |
| `--pretty` | Off; indent stdout JSON when set; stderr stays one JSON document per line |

`SNAPHOP_TOKEN` is bound to the environment's service, `SNAPHOP_MAPS_URL` or else `https://mcp.snaphop.ai/maps`, not
to a service selected only by `--url` ([ADR 0012](decisions/0012-reach-maps-behind-the-control-plane.md)). 0.9.0
reads no SnapHop Maps API key: `SNAPHOP_MAPS_API_KEY`, `SNAPHOP_MAPS_CREDENTIALS`, `--credentials` and the
credentials file are gone ([ADR 0013](decisions/0013-make-0-9-0-the-final-release.md)). See
[SECURITY.md](../SECURITY.md) before changing these rules. HTTPS is required except for loopback HTTP, and
`localhost` is always dialled at `127.0.0.1` or `::1`; redirects are refused.

`--args` accepts an object inline, from `@file`, or from `-` for stdin; explicit flags override its fields.
JSON input from files and stdin and network responses are bounded at 8 MiB. Relative input, project and output paths
resolve against the invocation's working directory.

Offline `help`, `version`, `schema` and `skill` need neither a valid URL nor a timeout. `credentials` inspects
configuration without revealing a token. Installation-specific limits and map defaults come from the service's
`guide`, `tools` and `get-installation`, not local configuration.

For development, set `SNAPHOP_MAPS_URL` to a local plane, such as `http://localhost:8084`, or to a local control
plane's MCP address for Maps, with its path, and `SNAPHOP_TOKEN` to a token it issued. Never use production
publication to verify a change.
