# 0013 — Make 0.9.0 the final release, behind the control plane

Accepted 2026-12-23. Carries out decision 2 of SnapHop's Stack ADR 0022, "One `snaphop` command line for every
product's tools", which the owner accepted on 2026-12-23. Supersedes the parts of [0004](0004-send-a-key-only-to-its-service.md),
[0005](0005-keep-a-new-key-before-printing-it.md) and [0012](0012-reach-maps-behind-the-control-plane.md) that kept
SnapHop Maps API keys and the commands that moved to the dashboard.

## Context

- SnapHop Maps switched to the control plane on 2026-12-01 (snaphop-maps ADR 0072), and its rollback window ended on
  2026-12-18. Since then `https://maps.snaphop.ai/mcp` and every `/api/` path there answer `410 API_MOVED`, and no
  SnapHop Maps API key works.
- 0.8.0's default service is still `https://maps.snaphop.ai`. Without `$SNAPHOP_TOKEN`, every released copy fails.
- Behind the control plane, SnapHop Maps offers ten tools (`McpTools.PLATFORM` in snaphop-maps). None takes an
  `apiKey`, and the server refuses an argument a tool does not name. The other eight tools in 0.8.0's table,
  `register_agent`, `replace_key`, `get_account`, `invite_person`, `list_invitations`, `revoke_invitation`,
  `list_members` and `remove_member`, moved to `https://dash.snaphop.ai`.
- Stack ADR 0022 replaces this CLI with `snaphop`, from the new repository `snaphop/snaphop-cli`, seeded with this
  repository's history. This repository is archived after one last release, so that `go install
  github.com/snaphop/snaphop-maps-cli/cmd/snaphop-maps@latest` keeps installing it and shows its deprecation notice.

## Decision

**0.9.0 is the last release of `snaphop-maps`. It makes SnapHop Maps behind the control plane its only service, and
keeps nothing.**

- **The default service** is `https://mcp.snaphop.ai/maps`, with or without `$SNAPHOP_TOKEN`. `--url` and
  `$SNAPHOP_MAPS_URL` still name another, such as a local plane. An address on the host `maps.snaphop.ai`, in any
  case, port, path or trailing dot, is refused with `INVALID_URL`, exit status 2, before anything is sent.
- **The token** comes from `--api-key`, then `$SNAPHOP_TOKEN`, and goes only as an `Authorization` bearer header.
  `$SNAPHOP_TOKEN` is still bound to `$SNAPHOP_MAPS_URL`'s service, or the default, as 0012 decided: `--url` alone
  never sends it elsewhere.
- **`--api-key` stays, for a token only.** Every use warns `SECRET_ON_COMMAND_LINE`, since a secret on a command line
  reaches shell history and the list of processes. The warning leaves the exit status alone. `snaphop` takes no
  secret on its command line, and its `snaphop-maps` alias refuses `--api-key`.
- **No key is kept or read.** `$SNAPHOP_MAPS_API_KEY`, `$SNAPHOP_MAPS_CREDENTIALS`, `--credentials`, the credentials
  file and `internal/credentials` are gone. An old credentials file is left where it is, unread: its keys work
  nowhere, and the user may delete it. `$SNAPHOP_MAPS_API_KEY`'s value is still taken out of standard error, in case
  an answer echoes it.
- **The eight commands that moved are gone**, with `--no-save`, `--overwrite`, `legacyOnly` and
  `MOVED_TO_DASHBOARD`. `call` still reaches any tool; the service answers `UNKNOWN_TOOL` for one it has not, and the
  hint names the dashboard. `testdata/tools.json` holds the ten tools, without `apiKey`.
- **An `apiKey` in `--args` is refused** with `API_KEY_ARGUMENT`, exit status 2, before anything is sent. No tool
  takes one, and the service would refuse it with `INVALID_ARGUMENTS` only after the secret had reached it.
- **`credentials` stays**, answering only `url`, `endpoint` and `keySource` (`flag`, `token` or `none`).
  `snaphop auth status` replaces it.
- **Exit status 6 is no longer used.** Its meaning is not reused here; snaphop-cli redefines it under Stack ADR 0022.
- **Every run says it is deprecated.** Its first line on standard error is `{"warning": {"code": "DEPRECATED", ...}}`,
  naming `github.com/snaphop/snaphop-cli`. It changes no exit status. `schema` answers `deprecated` with the same
  message, and `help` says so.
- **`go.mod` carries `// Deprecated: use github.com/snaphop/snaphop-cli`**, which `go install` and `go get` report
  while 0.9.0 is the module's newest tag. `TestTheModuleIsDeprecated` keeps it there.
- **TLS stays as Go makes it.** Go's client offers the hybrid `X25519MLKEM768` by default, and the control plane's
  hosts negotiate it (#1123 in snaphop-ai-stack). Refusing a classical exchange is snaphop-cli's change, under Stack
  ADR 0022 decision 5, not this release's.

After 0.9.0 nothing more is released from this repository, and it is archived once snaphop-cli 0.10.0 is out.

## Consequences

- A released copy of 0.9.0 works with `$SNAPHOP_TOKEN` and nothing else, as 0.8.0 does not.
- Anyone still relying on a SnapHop Maps API key gets `API_KEY_REQUIRED` with a hint to make an API token. Their key
  stopped working on 2026-12-01 in any case.
- This is a minor release because it removes commands, flags and variables. `scripts/release-cut.sh auto` picks
  0.9.0 from the changelog's Removed and Deprecated sections.
- Agents see the `DEPRECATED` warning on every run and can ignore it; the skill says so.
- snaphop-maps' `llms.txt` and its test pin `@v0.9.0` until snaphop-cli 0.10.0 is released, then move to snaphop-cli.
