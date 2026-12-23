# Configuration

Use `snaphop schema` for every product, command and flag, and `snaphop help PRODUCT COMMAND` for one command. The
authoritative global flags and environment are in [`internal/cli/commands.go`](../internal/cli/commands.go).

| Setting | Default and behavior |
| --- | --- |
| `--url` | none; one product's MCP server, for this command alone. An address with a path is the server; a bare one is a control plane's MCP host, or for `maps` a Maps plane, at `/mcp`. No credential goes to it unless it is the address that credential is bound to |
| `--workspace` | the active workspace; which kept token to send, as `ws_...`. A credential from the environment wins, with a warning |
| `--timeout` | `60s`, a positive Go duration |
| `--pretty` | off; indent stdout JSON; stderr stays one JSON document per line |
| `SNAPHOP_MCP_URL` | `https://mcp.snaphop.ai`; another control plane's MCP host. A kept token for another plane is not sent to it |
| `SNAPHOP_API_URL` | `https://api.snaphop.ai`; that control plane's API. With `SNAPHOP_MCP_URL` set and this not, nothing goes to `api.snaphop.ai`, and `auth login` refuses |
| `SNAPHOP_MAPS_URL` | none; SnapHop Maps' server alone, winning over `SNAPHOP_MCP_URL` for `maps`, until the alias goes |
| `SNAPHOP_AGENT_SESSION` | none; a contained VM's `ses_` session, sent only to `SNAPHOP_MCP_URL`, the host's proxy |
| `SNAPHOP_TOKEN_COMMAND` | none; a JSON array naming a program that prints one token, run with no shell for at most 10 seconds |
| `SNAPHOP_TOKEN` | none; a SnapHop API token from `https://dash.snaphop.ai` |

The credential order is `SNAPHOP_AGENT_SESSION`, `SNAPHOP_TOKEN_COMMAND`, `SNAPHOP_TOKEN`, then the kept token. Kept
tokens are in the system keychain, or in `<config dir>/snaphop/credentials.json` (`os.UserConfigDir`: `~/.config`
on Linux, `~/Library/Application Support` on macOS, `%AppData%` on Windows), recorded with the control plane they
are for ([ADR 0016](decisions/0016-keep-tokens-in-the-keychain.md)). See [SECURITY.md](../SECURITY.md) before
changing these rules. TLS 1.3 with `X25519MLKEM768` alone is required except for loopback http, `localhost` is
always dialled at `127.0.0.1` or `::1`, and redirects are refused.

`--args` accepts an object inline, from `@file`, or from `-` for stdin; explicit flags override its fields. JSON
input and network responses are bounded at 8 MiB. Relative paths resolve against the invocation's working
directory.

`products`, `help`, `version`, `schema`, `skill`, `workspace` and `verify-release` need neither a valid address nor
a timeout. Product limits and defaults come from each product's `guide` and `tools`, not local configuration.
