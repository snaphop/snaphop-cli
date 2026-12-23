# Security Policy

## Reporting a vulnerability

This repository is public. **Never open a public issue, pull request or discussion for a suspected
vulnerability.** Report it by email to <security@snaphop.com>. Describe the issue and its impact, how to reproduce
it with synthetic values, and the affected version or commit. Never include a real API token, an agent session, a
credentials file, workspace data or production configuration. You should receive an acknowledgement within three
business days.

A vulnerability in a product itself is reported the same way. It is fixed in that product, not here.

## Threat model

The CLI holds a SnapHop API token, which a person made on `https://dash.snaphop.ai` for one workspace and which acts
there, under its scopes, until it expires or is revoked; or an agent session that a contained VM's proxy turns into
one. It sends them to network services, may keep a token on disk, runs a program the user names to get one, and runs
where other processes, logs and transcripts may observe its arguments and output. It also tells a user whether a
downloaded release is the one its maintainers signed.

## Boundaries

- A credential MUST be sent only to the address it is bound to (ADRs 0004, 0016 and 0017):
  - `$SNAPHOP_AGENT_SESSION` only as `SnapHop-Agent-Session`, with no `Authorization`, to `$SNAPHOP_MCP_URL/<product>`,
    and never when `$SNAPHOP_MCP_URL` is unset or names `snaphop.ai` or a host under it;
  - the token `$SNAPHOP_TOKEN_COMMAND` prints, and `$SNAPHOP_TOKEN`, only to `$SNAPHOP_MCP_URL/<product>` or else
    `https://mcp.snaphop.ai/<product>`, or for `maps` to `$SNAPHOP_MAPS_URL` while the alias is built;
  - a kept token only to the MCP host it was kept for, and revoked only at the API it was kept for. With another
    `$SNAPHOP_MCP_URL` or `$SNAPHOP_API_URL`, it MUST NOT be found, sent or revoked;
  - nothing to an address `--url` alone names.
  A token MUST travel only as an `Authorization` bearer header. No request may carry an `Origin` header. An `apiKey`
  in Maps' `--args` MUST be refused before anything is sent.
- No flag may take a secret. The `snaphop-maps` alias MUST refuse `--api-key`. No secret may be a program's argument:
  the macOS keychain is reached through `/usr/bin/security -i` with its command on standard input, the Secret Service
  through `secret-tool`, which reads the secret from standard input, and the Windows Credential Manager directly.
- `$SNAPHOP_TOKEN_COMMAND` MUST be a JSON array, run with no shell, for at most 10 seconds, with at most 4 KiB of its
  output read, which MUST be one token. Its standard error MUST be discarded and never echoed, and what it printed
  MUST NOT be shown. It, and every keychain command line, MUST run without any `SNAPHOP_` variable in its
  environment.
- A kept token MUST be in the system keychain where one can be reached, read back to check, or else in a file
  written whole, renamed into place under a lock, with mode `0600`, with a warning. A file others could read MUST be
  made private, with a warning. Each workspace, MCP host and API MUST have a keychain item of its own, and a token
  MUST NOT be read from an item named for another API. A keychain that fails the read-back MUST be left without
  the token, or a warning given. A token received
  but not kept MUST be revoked, and the error MUST say whether it was. A token replaced by a new `auth login` for the
  same workspace and control plane MUST be revoked, or a `PREVIOUS_TOKEN_NOT_REVOKED` warning given.
  `auth logout` MUST forget the token even when it cannot revoke it, and say it stays valid.
- No output may contain a token or a session: not standard output, not errors, warnings, hints or `auth status`. A
  secret the run holds is redacted everywhere it writes, the answer included; anything shaped like a SnapHop token is
  redacted from standard error. A body is redacted before it is shortened. There is no `auth login --print`.
- Every https request MUST be TLS 1.3 offering only `X25519MLKEM768`, and MUST be refused if the connection used
  anything else (ADR 0019). There is no opt-out. Plain http MUST go only to a loopback address, and `localhost` MUST be
  dialled at a loopback address whatever a resolver says. The CLI MUST NOT follow redirects, and MUST NOT go to the
  host `maps.snaphop.ai`. An address refused for credentials, a query or a fragment MUST NOT be quoted back in the error, and a host
  outside ASCII MUST be refused.
- An answer that arrived but could not be read MUST be reported with `outcomeKnown` false: the tool may have run.
- The CLI MUST NOT confirm anything for a person. `--yes` MUST exist only for a tool its product marks
  `destructiveHint: true` explicitly. A proposal MUST exit 8 and say not to repeat it.
- The CLI MUST NOT execute anything a product returns or render it as markup. Its output is JSON.
- `verify-release` MUST check the ML-DSA-65 signature, under the context `snaphop-cli-release` and with a key built
  in, before trusting any field of the manifest; then the tag, refusing an older release unless `--allow-older`, or
  saying it cannot when the build is no tagged release; then `SHA256SUMS`; and only then the files, through no link
  out of the directory, refusing anything in it that `SHA256SUMS` does not list (ADR 0020). The signing key MUST
  NOT reach any GitHub workflow, and MUST NOT be committed.
- `skill install` MUST write only the skill's own files, in its own directory, inside the home or `--project`
  directory, MUST NOT follow a link out of it, MUST refuse a skill directory that is a link, and MUST replace a link
  where a file goes rather than write through it. `skill pack` MUST likewise replace, not follow, a link at its
  output. The skill MUST NOT tell an assistant to reveal, log or pass on a token, or to withdraw or delete without
  the user's agreement.
- The module MUST depend on the Go standard library alone. A new dependency needs an ADR and review.
- CI runs untrusted pull requests from forks. It MUST use GitHub-hosted runners, a read-only token and no secrets,
  and MUST NOT use `pull_request_target`. Every action MUST be pinned to a full commit SHA.
- No workflow in this repository may hold write permissions or publish a release. snaphop-build-deploy's CLI Release
  builds a draft; a maintainer rebuilds the tag to the same `SHA256SUMS`, checks the tag is the reviewed commit on
  `main`, signs the manifest on their own machine and publishes. A repository ruleset MUST restrict creating, moving
  and deleting `v*` tags to maintainers and the owner of that workflow's token (ADRs 0008 and 0020).
- Tests MUST NOT reach production.

A keychain protects a kept token at rest only: any program of the same user can read it, through `security`, the
Secret Service or the Credential Manager, as it could read the `0600` file. Tokens last 24 hours by default.
`--args` and other flags are visible to other processes on the same machine; put no secret in them.

## Supported versions

Only the current `main` branch and its latest release are supported. snaphop-maps-cli 0.9.0 is supported until
snaphop-cli 0.10.0 is released.
