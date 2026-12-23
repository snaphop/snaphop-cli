# Security Policy

## Reporting a vulnerability

This repository is public. **Never open a public issue, pull request or discussion for a suspected
vulnerability.** Report it by email to <security@snaphop.com>. Describe the issue and its impact, how to reproduce
it with synthetic values, and the affected version or commit. Never include a real API token, a credentials file,
workspace data or production configuration. You should receive an acknowledgement within three business days.

A vulnerability in the SnapHop Maps service itself is reported the same way. It is fixed in snaphop-maps, not here.

## Threat model

The CLI holds a SnapHop API token, which the user made on `https://dash.snaphop.ai` for one workspace and which acts
in that workspace until it expires or is revoked. With `maps:workspace:write` it can create, publish and withdraw
every map there. The CLI sends it to a network service, and runs in environments where other processes, logs and
transcripts may observe its arguments and output. It keeps nothing on disk: 0.9.0 dropped SnapHop Maps API keys and
the credentials file ([ADR 0013](docs/decisions/0013-make-0-9-0-the-final-release.md)).

## Boundaries

- A token the CLI finds, from `--api-key` or `$SNAPHOP_TOKEN`, MUST only be sent as an `Authorization` bearer header.
  The CLI MUST NOT send an `Origin` header. An `apiKey` in a tool's arguments MUST be refused before anything is
  sent. A token MUST only travel over https, or over http to a loopback address, and `localhost` MUST be dialled at a
  loopback address whatever a resolver says. The CLI MUST NOT follow redirects, which could carry a request to
  another host.
- A token from `$SNAPHOP_TOKEN` MUST only be sent to `$SNAPHOP_MAPS_URL`'s service, or else
  `https://mcp.snaphop.ai/maps`, never to one that `--url` alone names (ADRs 0004 and 0012). A command MUST NOT go to
  the host `maps.snaphop.ai`, whatever the address's case, port, path or trailing dot (ADR 0013). An `API_MOVED`
  answer MUST NOT make the CLI send a token to another address.
- Every use of `--api-key` MUST warn `SECRET_ON_COMMAND_LINE`. A hint MUST NOT advise asking for a new token after a
  401 whose body is not the control plane's own JSON error, since a proxy or gateway may send one.
- No output may contain a token. `credentials`, errors, warnings and hints MUST NOT contain one: a token the run
  knows, an old SnapHop Maps key still in `$SNAPHOP_MAPS_API_KEY`, or anything shaped like a control plane API token
  or a SnapHop Maps key, that is echoed back, by the command line or by a response body, is redacted, and a body is
  redacted before it is shortened.
- An answer that arrived but could not be read MUST be reported with `outcomeKnown` false: the tool may have run.
- The CLI MUST NOT execute anything the service returns or render it as markup. Its output is JSON, and map text
  stays plain text.
- `skill install` MUST write only the skill's own files, in the skill's own directory under the chosen client's
  skills directory, inside the home or `--project` directory. A project may come from anyone: the install MUST NOT
  follow a link out of that directory, MUST refuse a skill directory that is a link, and MUST replace a link where
  a file goes rather than write through it. `skill pack` MUST likewise replace, not follow, a link at its output. The skill MUST NOT tell an assistant to reveal, log or pass on the API token, or to withdraw a
  map without the user's agreement.
- The module MUST depend on the Go standard library alone. A new dependency needs an ADR and review.
- CI runs untrusted pull requests from forks. It MUST use GitHub-hosted runners, a read-only token and no secrets,
  and MUST NOT use `pull_request_target`. Every action MUST be pinned to a full commit SHA.
- No workflow in this repository may hold write permissions or publish a release. A release MUST be cut only when a
  maintainer presses snaphop-build-deploy's Maps CLI Release workflow, or, when it cannot run, by the maintainer or
  their coding agent with the maintainer's own credentials, which MUST NOT be committed or printed. In that workflow,
  the module's Go code MUST NOT run in a job that holds its token. The binaries MUST be built by `make dist` from a tag
  on `main` that `release-check.sh` accepts, after `./scripts/ci-local.sh` passes, and published with their
  `SHA256SUMS`. A repository ruleset MUST restrict creating, moving and deleting `v*` tags to maintainers and the owner
  of that workflow's token (ADR 0008).
- Tests MUST NOT reach production. Publishing maps on production is not a verification step.

`--api-key` and `--args` are visible to other processes on the same machine. Prefer `$SNAPHOP_TOKEN`. Go's TLS
client offers the hybrid post-quantum `X25519MLKEM768` exchange by default, and the control plane's hosts negotiate
it; 0.9.0 does not refuse a classical exchange, which snaphop-cli will.

## Supported versions

Only the current `main` branch and its last release, 0.9.0, are supported, until snaphop-cli replaces them
([ADR 0013](docs/decisions/0013-make-0-9-0-the-final-release.md)).
