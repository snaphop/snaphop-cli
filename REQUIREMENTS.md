# SnapHop CLI requirements

This is the implemented product contract for `snaphop`, an agent-first Go client of the MCP servers of SnapHop's
products behind the control plane (Stack ADR 0022). [Traceability](docs/requirements-traceability.md) connects these
requirements to tests.

## 1. Product parity

- **CLI-01:** Every tool in a product's copied tool file has a generated command, `snaphop PRODUCT TOOL`, whose
  flags are its arguments, of their JSON Schema types; the generated table drives parsing, help and `schema`, and a
  hand-written overlay adds only positionals, examples, lost-answer hints, refusal hints, scopes and Maps' exit 5
  ([ADR 0015](docs/decisions/0015-generate-commands-from-each-products-tool-file.md)). `snaphop products` and
  `snaphop version` name each copy's product commit and SHA-256.
- **CLI-02:** Each operation makes one stateless MCP request and prints the structured result as received;
  validation, permissions and limits belong to the product. Every product has `call` for tools newer than the
  build, and `tools`, `guide` and `ping`. `maps`, `jobrobot` and `sign` are known; Maps has generated commands.

## 2. Agent interface

- **CLI-03:** Successes emit one JSON document on stdout. Errors and warnings emit one JSON document per line on
  stderr, with stable codes, actionable hints and the exit statuses 0 to 8 in [README.md](README.md). An uncertain
  exchange must not imply that repeating a change is safe. `help` is text and `skill` Markdown.
- **CLI-04:** JSON arguments accept inline JSON, `@file` and stdin (`-`). Explicit flags override `--args` fields.
  Ambiguous command lines and missing required arguments fail before sending anything. A tool whose annotations say
  `destructiveHint: true` explicitly needs `--yes`, through `call` too; nothing else does.
- **CLI-05:** Embed, print, install and pack the version-matched usage skill. Installation confines project writes
  to the chosen directory and does not write through hostile links. Offline commands need no service configuration.
- **CLI-12:** The CLI confirms nothing for a person. A `202` with a `pending_action`, or a result waiting for one,
  prints the answer with its dash link and exits 8; `PERSON_REQUIRED` exits 3 with the reason
  ([ADR 0018](docs/decisions/0018-exit-8-for-a-proposal.md)).

## 3. Credentials and transport

- **CLI-06:** Choose the credential in order: `$SNAPHOP_AGENT_SESSION`, `$SNAPHOP_TOKEN_COMMAND`, `$SNAPHOP_TOKEN`,
  the kept token for `--workspace` or the active workspace. Send each only to the address it is bound to; `--url`
  alone sends none. Send a token only as a bearer header and a session only as `SnapHop-Agent-Session`, with no
  `Origin`. Redact every secret the run holds and anything shaped like one from all output. Refuse an `apiKey` in
  Maps' `--args`. Never advise a new token on a 401 the control plane did not write.
- **CLI-07:** Keep a token from `auth login --with-token` in the system keychain, reached with no secret on any
  program's command line, or else a `0600` file with a warning, bound to the control plane it was kept for; revoke
  it on `auth logout` and when it cannot be kept, exit 6
  ([ADR 0016](docs/decisions/0016-keep-tokens-in-the-keychain.md)).
- **CLI-13:** Run `$SNAPHOP_TOKEN_COMMAND`, a JSON array, with no shell, a 10-second timeout and a 4 KiB output cap;
  accept only one token; never show its stderr or output
  ([ADR 0017](docs/decisions/0017-run-a-program-for-a-token.md)).
- **CLI-10:** Require TLS 1.3 offering only `X25519MLKEM768` on every https host and refuse any other exchange; allow
  plain http only to loopback, dial `localhost` at a loopback address, follow no redirects, and refuse the host
  `maps.snaphop.ai` ([ADR 0019](docs/decisions/0019-offer-only-the-hybrid-key-exchange.md)).
- **CLI-11:** Build `snaphop-maps` until 2027-06-30: it runs 0.9.0 command lines as `snaphop maps`, warns `RENAMED`
  first on every run, and refuses `--api-key` with exit 2
  ([ADR 0014](docs/decisions/0014-one-repository-for-every-products-tools.md)).

## 4. Build and distribution

- **CLI-08:** Build a static executable using only the Go standard library. Any module dependency needs an ADR.
  Keep every statement covered, with race tests in randomized order, and build Linux, macOS and Windows on amd64 and
  arm64. Cross-compilation does not substitute for platform-specific tests.
- **CLI-09:** Run public CI on GitHub-hosted runners with read-only tokens, no secrets and pinned actions. Keep
  source security checks and vulnerability checks blocking; no workflow here releases.
- **CLI-14:** Verify a release with `verify-release`: an ML-DSA-65 signature over `release-manifest.txt`, under the
  context `snaphop-cli-release`, by a key built in, then its tag, `SHA256SUMS` and only then the files
  ([ADR 0020](docs/decisions/0020-sign-each-release-with-ml-dsa-65.md)).

## 5. Scope

The CLI owns parsing, transport, credentials, diagnostics, release verification and skill distribution. It does not
own any product's validation, storage or rendering, identity policies, accounts, members, token creation or
confirmation of proposals, which are dash's. It does not cache or reconstruct product results or test against
production. Not built yet: browser sign-in (RFC 8252) and token introspection, which wait for the control plane's
flow, and generated commands for Job Robot and Sign, which wait for their tool files.
