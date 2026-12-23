# 0017 — Run a program for a token, with no shell, and show nothing it says

Accepted 2026-12-23. Carries out decision 5 of Stack ADR 0022 for `$SNAPHOP_TOKEN_COMMAND`, and its rule for
`$SNAPHOP_AGENT_SESSION`.

## Context

- A token from control plane ADR 0066's signer is minted per task. Keeping it in the environment for a whole
  session leaves it in every child process and in any dump of the environment.
- A program that prints a token may also print diagnostics, which may hold a secret of its own.

## Decision

- `$SNAPHOP_TOKEN_COMMAND` is a JSON array of strings: a program and its arguments, such as
  `["snaphop-agent-key", "token", "--grant", "agr_..."]`. Anything else, an empty array or an empty program, is
  refused with `INVALID_TOKEN_COMMAND`, exit status 2, before anything runs.
- The program is run directly, with no shell, once per command that sends a credential, and only when the command
  goes to the address an environment token is for: `--url` elsewhere runs nothing (`TOKEN_NOT_FOR_ADDRESS`). It gets
  no standard input, at most 10 seconds, and is waited for at most one more second after it ends. It gets this
  program's environment without any `SNAPHOP_` variable, so `$SNAPHOP_TOKEN`, `$SNAPHOP_AGENT_SESSION`,
  `$SNAPHOP_MAPS_API_KEY` and the rest never reach it; so do the keychains' command lines, `security` and
  `secret-tool`.
- Its standard output is read up to 4 KiB, and must be one SnapHop API token of the documented shape and at most a
  newline. Its standard error is discarded and never echoed, since it may hold a secret.
- A failure is `TOKEN_COMMAND_FAILED`, exit status 1, nothing sent, saying only how the program ended: it did not
  finish in time, it exited with a status (`error.exitStatus`), it printed more than 4 KiB, it could not be run, or
  it printed something other than one token. Whatever it printed is never shown.
- The credential order is `$SNAPHOP_AGENT_SESSION`, then `$SNAPHOP_TOKEN_COMMAND`, then `$SNAPHOP_TOKEN`, then the
  kept token. The token the program prints is sent only to `$SNAPHOP_MCP_URL/<product>`, or
  `https://mcp.snaphop.ai/<product>`, as `$SNAPHOP_TOKEN` is.
- `$SNAPHOP_AGENT_SESSION`, a `ses_` value, is sent as `SnapHop-Agent-Session` with no `Authorization`, only to
  `$SNAPHOP_MCP_URL/<product>`, the host's proxy. It is refused (`AGENT_SESSION_WITHOUT_PROXY`, exit status 2) when
  `$SNAPHOP_MCP_URL` is unset or names `snaphop.ai` or any host under it, whatever its case, port or trailing dot, so
  a session never goes to one of SnapHop's own services, and `$SNAPHOP_MAPS_URL` is not that proxy.

## Consequences

- Tests run the real runner on a helper program that writes a token to standard output and a secret to standard
  error, floods its output, sleeps past its deadline and exits 3, and check that no secret appears in any output.
  Another helper prints the `SNAPHOP_` variables it was given, and must print none.
- A program the user names runs with their rights; naming it is their trust decision, as a shell alias would be.
