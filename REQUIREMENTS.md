# SnapHop Maps CLI requirements

This is the implemented product contract for `snaphop-maps`. The CLI is an agent-first Go client of
SnapHop Maps' MCP server. [Traceability](docs/requirements-traceability.md) connects these requirements to tests.

## 1. Service parity

- **CLI-01:** Every MCP tool has a named command with the same arguments; the API token goes as a header, never an
  argument.
  The command table drives parsing, help and `schema`; the service's tool-list fixture checks parity.
- **CLI-02:** Each service operation makes one stateless MCP request. Print the structured result as received;
  validation of map definitions, draft merging, fitted views, permissions and publication belong to the service.
  `call` permits tools newer than the binary; `tools`, `guide` and `ping` expose MCP discovery and readiness.

## 2. Agent interface

- **CLI-03:** Service successes emit one JSON document on stdout. Errors and warnings emit one JSON document per
  line on stderr, with stable codes, actionable hints and the exit statuses documented in [README.md](README.md).
  An uncertain exchange must not imply that repeating a mutation is safe. Local `help` output is text and `skill`
  output is Markdown.
- **CLI-04:** JSON arguments accept inline JSON, `@file` and stdin (`-`). Explicit flags override `--args` fields.
  Ambiguous command lines and missing required arguments fail before sending anything. Withdrawal requires
  `--yes`, including through `call`.
- **CLI-05:** Embed, print, install and pack the version-matched usage skill. Installation confines project writes
  to the chosen directory and does not write through hostile links. Offline commands need no service configuration.

## 3. Credentials and transport

- **CLI-06:** Send an API token from `--api-key`, with a `SECRET_ON_COMMAND_LINE` warning, or else from
  `$SNAPHOP_TOKEN`, bound to `$SNAPHOP_MAPS_URL`'s service or the default, as a bearer header. Send no `Origin`,
  redact tokens and anything shaped like one from diagnostics, require HTTPS except loopback HTTP, dial `localhost`
  at a loopback address, and follow no redirects. Refuse an `apiKey` in `--args` before sending, and never advise a
  new token on a 401 the control plane did not write.
- **CLI-10:** Reach SnapHop Maps behind the control plane ([ADRs 0012](docs/decisions/0012-reach-maps-behind-the-control-plane.md)
  and [0013](docs/decisions/0013-make-0-9-0-the-final-release.md)): `https://mcp.snaphop.ai/maps` is the default
  service, an address with a path is the MCP server itself, the host `maps.snaphop.ai` is refused before sending,
  and `API_MOVED` says where to go without sending anything elsewhere.
- **CLI-07:** Keep no credential. Read no SnapHop Maps API key, from `$SNAPHOP_MAPS_API_KEY` or a credentials file
  ([ADR 0013](docs/decisions/0013-make-0-9-0-the-final-release.md)); this replaces the credential storage of 0.8.0
  and earlier.
- **CLI-11:** Say it is deprecated ([ADR 0013](docs/decisions/0013-make-0-9-0-the-final-release.md), Stack ADR 0022):
  every run writes a `DEPRECATED` warning naming `github.com/snaphop/snaphop-cli` first on stderr, without changing
  the exit status, `schema` answers `deprecated`, and `go.mod` carries the `// Deprecated:` comment.

## 4. Build and distribution

- **CLI-08:** Build a static executable using only the Go standard library. Any module dependency needs an ADR.
  Keep every statement covered, with race tests in randomized order, and build Linux, macOS and Windows on
  amd64 and arm64. Cross-compilation does not substitute for platform-specific tests.
- **CLI-09:** Run public CI on GitHub-hosted runners with read-only tokens, no secrets and pinned actions. Keep
  source security checks and vulnerability checks blocking; no workflow here releases. Release only on a
  maintainer's instruction through snaphop-build-deploy, with the documented fallback and tagged artifacts.

## 5. Scope

The CLI owns parsing, transport, diagnostics and skill distribution. It does not own map
validation, storage, rendering, the browser widget, publication or delivery infrastructure, identity policies,
accounts, members, API tokens or installation limits. It does not cache or reconstruct service results, host a viewer,
provision an installation, or test against production. Consult `guide` and `tools` on the selected local
installation for its current contract; change the service before extending named map operations here.
