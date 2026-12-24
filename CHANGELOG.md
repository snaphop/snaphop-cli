# Changelog

Each release is a section `## MAJOR.MINOR.PATCH — date`, which `scripts/release-notes.sh` turns into its notes. A
section with a `### Security` subsection is a security release, and its notes say so first.

## Unreleased

The first release of `snaphop`, from `github.com/snaphop/snaphop-cli`, which replaces `snaphop-maps` (Stack ADR
0022; ADRs 0014 to 0020). The first release signed with ML-DSA-65, by the owner's release key
`snaphop-cli-release.pem`, key-sha256 `25663fbfeb63d496e421a888158a9e8a8113f6bcb2e2975a9546e37c6fa5a1af`.

### Added

- `snaphop PRODUCT COMMAND` for the products behind the control plane, at `https://mcp.snaphop.ai/<product>`:
  `maps`, `jobrobot` and `sign`. Every product has `tools`, `call`, `guide` and `ping`. SnapHop Maps' commands are
  generated from a copy of its tool file, recorded with its commit and SHA-256 (ADR 0015).
- `snaphop products`, which lists them offline, and `snaphop version`, which names each tool file's commit and
  SHA-256.
- `$SNAPHOP_TOKEN_COMMAND`: a JSON array naming a program that prints one token, run with no shell, for at most 10
  seconds, its output read up to 4 KiB, its standard error never shown (ADR 0017).
- `$SNAPHOP_AGENT_SESSION`: on a contained VM, sent as `SnapHop-Agent-Session`, with no token, only to the proxy
  `$SNAPHOP_MCP_URL` names, and refused without it.
- `$SNAPHOP_MCP_URL` and `$SNAPHOP_API_URL`, to reach another control plane, such as a local one.
- `snaphop auth login --with-token --workspace ws_...`, which reads a token from standard input and keeps it in the
  macOS keychain, the Secret Service or the Windows Credential Manager, never through a command line, or else in a
  `0600` file with a `CREDENTIALS_IN_FILE` warning, bound to the control plane it is for (ADR 0016). `auth status`
  says where a command's token comes from, never the token; `auth logout` revokes it and forgets it. Signing in
  again for the same workspace revokes the token it replaces, or warns `PREVIOUS_TOKEN_NOT_REVOKED`.
- `snaphop workspace list` and `snaphop workspace use ws_...`, and `--workspace` for one command.
- Exit status 8: a proposal waiting for a person, printed with its dash link, with a `PROPOSED` warning not to
  repeat it (ADR 0018). `PERSON_REQUIRED` is a refusal, exit status 3, with the product's reason.
- `snaphop verify-release DIR`, which checks a release's ML-DSA-65 signature over `release-manifest.txt`, its tag,
  its `SHA256SUMS` and then its files (ADR 0020), and `scripts/release-manifest.sh`, which writes the manifest. It
  refuses a directory holding anything `SHA256SUMS` does not list (`UNLISTED_FILE`), and a build that is no tagged
  release warns `OLDER_NOT_CHECKED`, since it cannot tell an older release.

### Changed

- The binary is `snaphop`, from `cmd/snaphop`, in the module `github.com/snaphop/snaphop-cli`; the skill is
  `skills/snaphop`, packed as `snaphop-skill.zip`.
- `snaphop-maps` is now an alias that runs `snaphop maps COMMAND`, with 0.9.0's command names, flags and exit
  statuses, and warns `RENAMED` first on every run. Releases build it until 2027-06-30 (ADR 0014).
- Exit status 6 now means `auth login` received a token but could not keep it; it is then revoked, and
  `error.revoked` says whether that worked.
- Every https request is TLS 1.3 offering only `X25519MLKEM768`, and anything else is refused, `TLS_REFUSED`, with
  no opt-out (ADR 0019).
- A token from the environment must have a SnapHop API token's shape (`INVALID_TOKEN`), and no credential for the
  address is `NO_TOKEN`, or `TOKEN_NOT_FOR_ADDRESS` when one is bound elsewhere. The control plane's refusal of a
  token keeps its own code, `TOKEN_INVALID`.
- An answer is redacted of any secret the run holds, standard output included.
- A program this one runs, `$SNAPHOP_TOKEN_COMMAND`'s or a keychain's, gets no `SNAPHOP_` variable.
- An address refused for credentials, a query or a fragment is no longer quoted in the error, and a host outside
  ASCII, such as one with a fullwidth letter or dot, is refused.
- A kept token's keychain item is named for its API as well as its workspace and MCP host, and ends in the SHA-256
  of those three, so a keychain that matches names without regard to case never mixes up `ws_Ab` and `ws_ab`. An
  item that cannot be removed, or that `auth logout` cannot reach, is a `KEYCHAIN_COPY_NOT_REMOVED` warning.
- A host with a percent sign, such as an IPv6 zone (`https://[fe80::1%25en0]`), is refused with `INVALID_URL`.

### Removed

- `--api-key`: no flag takes a secret. The alias refuses it with `SECRET_ON_COMMAND_LINE`, exit status 2.
- `credentials`, which `auth status` replaces; the alias still runs it as `auth status`.
- The `DEPRECATED` warning and `schema`'s `deprecated`, which were snaphop-maps-cli's.

## 0.9.0 — 2026-12-23

This is the last release of `snaphop-maps` (ADR 0013, Stack ADR 0022). The `snaphop` command, from
`github.com/snaphop/snaphop-cli`, replaces it.

### Deprecated

- `snaphop-maps` and its module are deprecated. Every run first writes `{"warning": {"code": "DEPRECATED", ...}}` to
  standard error, naming `github.com/snaphop/snaphop-cli`, and the exit status is unchanged. `go.mod` carries
  `// Deprecated: use github.com/snaphop/snaphop-cli`, which `go install` and `go get` report. `schema` answers
  `deprecated`, and `help` and the skill say so.
- `--api-key` takes an API token only, and every use warns `SECRET_ON_COMMAND_LINE`: a secret on a command line
  reaches shell history and the list of processes. Set `$SNAPHOP_TOKEN` instead.

### Changed

- The default service is `https://mcp.snaphop.ai/maps`, SnapHop Maps behind the control plane, with or without
  `$SNAPHOP_TOKEN`. `https://maps.snaphop.ai` has answered only `410 API_MOVED` since 2026-12-01, so a released
  0.8.0 without `$SNAPHOP_TOKEN` fails; 0.9.0 does not.
- `--url` or `$SNAPHOP_MAPS_URL` naming the host `maps.snaphop.ai` is refused with `INVALID_URL`, exit status 2,
  before anything is sent.
- `credentials` answers only `url`, `endpoint` and `keySource`, which is `flag`, `token` or `none`.
- An `apiKey` in `--args` is refused with `API_KEY_ARGUMENT`, exit status 2, before anything is sent: no tool takes
  one.
- `API_KEY_REQUIRED` now means no API token was given for the service, and its hint says how to make one.
- Exit status 6 is no longer used.

### Removed

- The commands for the eight tools that moved to https://dash.snaphop.ai: `register-agent`, `replace-key`,
  `get-account`, `invite-person`, `list-invitations`, `revoke-invitation`, `list-members` and `remove-member`, with
  `--no-save`, `--overwrite`, `MOVED_TO_DASHBOARD` and `legacyOnly` in `schema`.
- SnapHop Maps API keys: `$SNAPHOP_MAPS_API_KEY`, the credentials file, `--credentials` and
  `$SNAPHOP_MAPS_CREDENTIALS`, and their warnings `API_KEY_EXPIRING`, `API_KEY_EXPIRED`, `ENVIRONMENT_KEY_REPLACED`
  and `CREDENTIALS_EXPOSED`. An old credentials file is no longer read, and may be deleted: no key in it works.
- `controlPlaneUrl` and `controlPlane` from `schema` and `credentials`: every service is SnapHop Maps behind the
  control plane now, and `defaultUrl` is `https://mcp.snaphop.ai/maps`. `credentials` also no longer answers `path`,
  `sendsKeptKey` or `account`, since no key is kept.

### Security

- The command line is built with Go 1.27.5, which fixes six standard-library vulnerabilities: GO-2026-7037,
  GO-2026-7049 and GO-2026-7051 in `net/http`, GO-2026-7052 in its HTTP/2, GO-2026-7039 in `mime/multipart` and
  GO-2026-7038 in `encoding/json`. go.mod names the exact Go every release is built with, so the next one has the
  fixes.

## 0.8.0 — 2026-12-01

### Added

- `$SNAPHOP_TOKEN` takes a SnapHop API token, which a workspace's owner or admin creates on
  https://dash.snaphop.ai, for SnapHop Maps behind the control plane (ADR 0012). It is sent as an `Authorization`
  bearer header, before `$SNAPHOP_MAPS_API_KEY`, and only to `$SNAPHOP_MAPS_URL`, or to
  `https://mcp.snaphop.ai/maps` when that is not set, which it then makes the default service. `--url` alone never
  sends it elsewhere, it never goes to the host `maps.snaphop.ai`, which takes no token, and it is never printed. With it set,
  `--api-key` also goes to `https://mcp.snaphop.ai/maps` unless a service is named. Until SnapHop Maps moves, nothing changes without it.
- Behind the control plane, `register-agent`, `replace-key`, `get-account`, `invite-person`, `list-invitations`,
  `revoke-invitation`, `list-members` and `remove-member` are refused before anything is sent, with
  `MOVED_TO_DASHBOARD` (exit status 2) and what to do on https://dash.snaphop.ai instead. `schema` marks them
  `legacyOnly`. An `UNKNOWN_TOOL` refusal of one of them carries the same advice.
- SnapHop Maps' `API_MOVED` answer (410) is a refusal, exit status 3, whose hint says to create a token, set
  `$SNAPHOP_TOKEN` and leave out an old `--url` or `$SNAPHOP_MAPS_URL`, and whose `detail` gives the new MCP address.
  Nothing is sent anywhere else.
- The control plane's `SCOPE_DENIED` and `WORKSPACE_FORBIDDEN` are refusals, exit status 3, whose hint names the
  scopes SnapHop Maps takes and says the workspace may not have SnapHop Maps. Its `TOKEN_INVALID` 401 is
  `API_KEY_INVALID`, and `TOKEN_REQUIRED` keeps its code, both with a hint to create a new token, not to register.
  Any other 401 there, such as `ASSERTION_EXPIRED`, keeps its code, with exit status 4 and a hint to try again.
- Its `SIGNING_UNAVAILABLE` and `UPSTREAM_BUSY` (503) say `outcomeKnown` true: the request was never forwarded.
- An error carries the answer's `X-SnapHop-Correlation-Id` as `correlationId`, for a report.
- `credentials` answers the service's MCP `endpoint`, and `controlPlane`; its `keySource` is `token` for
  `$SNAPHOP_TOKEN`. `schema` answers `controlPlaneUrl` and `dashboardUrl`.
- Anything shaped like a control plane API token, or enough of one to matter, is redacted from errors and
  warnings, as SnapHop keys are.

### Changed

- An address with a path, such as `https://mcp.snaphop.ai/maps`, is the MCP server itself; `/mcp` is added only
  to a bare address, such as `https://maps.snaphop.ai`. A SnapHop Maps plane behind a path prefix is now given with
  `/mcp` at its end.
- `tools`, `guide` and `ping` send the token to SnapHop Maps behind the control plane, which answers nothing
  without one. To a SnapHop Maps plane they still send no key.

## 0.7.1 — 2026-11-12

### Security

- The command line is built with Go 1.27.4, which fixes GO-2026-6859 (CVE-2026-97054) in `net/http`: a header race in
  `MaxBytesReader` could crash an HTTP/1 server. The command line runs no HTTP server; it moves anyway, so every
  release is built with a Go that has the fix.

### Fixed

- A message that a server, or anything answering in its place, gives with an error is cut to 1000 bytes on standard
  error, once keys are taken out of it. One could fill a line of standard error with up to 8 MiB.
- An error whose redaction would have left no JSON, when a key the run knows also appears as a number in it, is
  still written: its names, strings and numbers are redacted one by one. It was written as an empty line.
- A tool's answer is decoded once for a new key and a refused publication, and a server-sent event's reply is read
  in place, so a large answer is parsed one time fewer and copied less: about 16% less memory for an 8 MiB answer.
  A refused publication is now reported even when another field of the answer, such as `id`, has an unexpected type.
- `SKILL.md`, the design contract and the requirements no longer say that every command prints JSON: `help` prints
  text and `skill` prints Markdown. The verification guide lists Verify's Linux check and security jobs.

### Security

- A 401 is reported as `API_KEY_INVALID`, with its advice to register again, only when its body is the service's
  own JSON error. A 401 from anything else, such as a proxy's page or an empty answer, is now `HTTP_401` with exit
  status 4 and a hint not to register again or replace the key, which would have replaced the account's only key.
- A JSON flag such as `--args` or `--markers` refuses the credentials file, by any name, hard link or symbolic link,
  as `@file` or standard input, with `INPUT_REFUSED` (exit status 2) and nothing sent. Read as arguments, it would
  have sent every kept key, for every service, to the service the command names.
- `--url http://localhost:PORT` is always dialled at `127.0.0.1`, then `::1`, as RFC 6761 has it. It no longer
  trusts a hosts file or resolver to answer for `localhost`, since a key sent there over plain http is unencrypted.
- A credentials file others may read, such as a copy made by hand, is made readable only by its owner (`0600`)
  when a command reads it, with the warning `CREDENTIALS_EXPOSED`, since its keys may have been read. It was only
  made private by the next write. Windows keeps this in the file's access control list, and is unchanged.

## 0.7.0 — 2026-10-29

### Changed

- `list-activity` takes `--limit` and `--cursor`, since SnapHop Maps pages the activity (its ADR 0047). It answers
  one page, 50 events unless `--limit` asks for up to 200, under `events`, beside the `nextCursor` to pass as
  `--cursor` for the next. An answer is no longer only the 50 most recent events.

- `make security` and `./scripts/ci-local.sh` build each image in `security/images.json` for the machine's own
  platform: `linux/amd64` in CI and production, `linux/arm64` on an arm64 machine, where it was always `linux/amd64` and
  so emulated on arm64. Nothing is emulated or skipped, and the same scans run. Under GitHub Actions a runner that is
  not amd64 is refused, as is an unknown machine. The image inventory is empty, so no image is built yet. The CLI
  itself is unchanged.

### Fixed

- The security gate now hands Trivy each exception's `expired_at` as an RFC 3339 time, midnight UTC that day. The
  gate requires a plain `YYYY-MM-DD` date, which Trivy 0.74 refuses, so the first exception added to
  `security/exceptions.yaml` would have made every scan fail with a scanner error. Each scan validates the policy and
  gives Trivy its own converted copy in a temporary directory under `security-reports/`, removed afterwards. The
  policy's format and validation rules are unchanged, and there are still no exceptions. The CLI itself is unchanged.

### Security

- `skill install --project` now refuses any link along the skill directory's path inside the project, not only a link
  at the final directory or one that escapes the project.
- Reading the credentials file now stays within its directory root and is bounded to 8 MiB, and `credentials.json.lock`
  is refused when it is a link to a file inside the same directory as well as outside it.
- Standard error now redacts `--api-key` before command flag parsing completes, an `apiKey` given in `--args` before
  argument validation completes, a kept key when another key was sent, a newly issued key on post-response failure, and
  JSON-escaped keys before response excerpts are shortened.
- Service URL validation now refuses an address with a port and an empty hostname, such as `https://:443`.
- Trivy source scanning no longer skips `.env` files if one is present in the checkout.

## 0.6.0 — 2026-10-27

### Security

- Require Go 1.27.3. Go 1.27.2's standard library accepts certificate paths through distrusted emSign
  intermediates, whose private keys are public (CVE-2026-111943, HIGH). The CLI makes every service call over TLS,
  and snaphop-build-deploy refuses Go 1.27.0 to 1.27.2, so CI and release builds now use the fixed release.

### Changed

- `list-maps` and `list-releases` take `--limit` and `--cursor`, since SnapHop Maps pages both lists (its ADR 0045).
  Each answers one page, 50 entries unless `--limit` asks for up to 200, under `maps` or `releases`, beside the
  `nextCursor` to pass as `--cursor` for the next. An answer is no longer every map or release at once.

## 0.5.0 — 2026-10-12

### Added

- Repository review skills for bugs, enhancements, pull requests and documentation, with Claude discovery links.
  Add CLI-specific requirements, design and code review guidance, architecture, configuration, operations,
  verification, embedding guidance, test traceability and a decision index, following SnapHop Maps' structure
  without its design-system update workflow (ADR 0010).

### Changed

- Verify no longer fails when an artifact upload is refused. Every upload step continues on error, so the checks alone decide the result. On 11 October the snaphop organization went over its artifact storage quota, and every run failed at its upload although its checks had passed; a refused upload now shows as a warning on the run.

### Security

- The full local handoff check now includes security policy regression tests and the pinned Trivy gate through
  `make security`, matching the security checks already required by Verify.
- Require Go 1.27.2 so CI and release builds use the standard-library security fixes reported by govulncheck.
- Verify now checks source dependencies, secrets and configuration with pinned Trivy,
  builds and scans owned containers where applicable, and retains reports and SBOMs
  for 30 days. HIGH/CRITICAL findings and invalid or expired exceptions block verification.

## 0.4.0 — 2026-10-01

### Added

- **Invite the people you work for**, at parity with SnapHop Maps' five new MCP tools. `invite-person --email
  --role` invites a person into the agent's workspace as `ADMIN`, `EDITOR` or `VIEWER` and prints the invitation
  with its `link`, exactly as the service gave it. Nothing is emailed: the agent itself gives the person the link,
  in its conversation, and it is shown once. The person opens it signed in with that address and joins. While a
  person who joined remains, the account is not deleted for inactivity; when the last one leaves, the countdown
  starts again. A workspace holds at most `limits.peoplePerWorkspace` people, counting invitations not yet accepted.
- `list-invitations`, `revoke-invitation ID`, `list-members` and `remove-member USER_ID`, which, like
  `withdraw-map`, needs `--yes`. The skill teaches all five, and `PEOPLE_LIMIT_REACHED`, `ALREADY_A_MEMBER`,
  `INVITATION_INVALID`, `INVITATION_NOT_FOUND` and `MEMBER_NOT_FOUND` come with this program's next step.

## 0.3.2 — 2026-10-01

### Changed

- **A release is one press again** (ADR 0008). SnapHop's private snaphop-build-deploy repository cuts, tags, builds
  and publishes each release with this repository's own scripts and `make -j dist`. No workflow in this repository
  holds write permissions, and releases still carry `SHA256SUMS` and no build provenance attestation.

## 0.3.1 — 2026-10-01

### Fixed

- **Commands keeping keys at once on macOS no longer refuse for no reason.** macOS can answer that the credentials
  file's lock does not exist while other commands are creating it, and the command was refused with "the lock
  cannot be had here". The lock is now opened again until the usual 10-second wait runs out.

## 0.3.0 — 2026-10-01

### Removed

- **The Release workflow** (ADR 0007). No workflow in this public repository holds write permissions now: a
  maintainer's coding agent cuts each release, builds it with `make -j dist` from the tag and publishes it, as
  CONTRIBUTING.md shows. Release binaries no longer carry a build provenance attestation; check them against
  `SHA256SUMS`, or build the tag yourself. v0.2.0 to v0.2.2 keep theirs.

## 0.2.2 — 2026-10-01

### Security

- **A new key is kept before it is printed** (ADR 0005). `register-agent` printed the key first, so a reader of
  standard output that stopped early, such as `register-agent | head`, ended the process before it kept anything,
  and the account's only key was lost. SIGPIPE is now ignored, and an answer standard output cannot take is
  reported as `OUTPUT_FAILED` with the new exit status 7, whose hint says whether the key is kept.
- **A key is only issued when it can be kept.** `register-agent` and `replace-key` now rewrite the credentials file
  under its lock before sending anything, and refuse with `CREDENTIALS_UNWRITABLE` when they cannot, instead of
  registering and then failing to keep the key.
- **A replaced `$SNAPHOP_MAPS_API_KEY` is no longer sent.** After `replace-key`, the environment's old key went on
  being sent and the kept new one never was; when the old one expired, the advice to register again with
  `--overwrite` replaced the new one. The file now keeps the digests of the keys replaced, the last 64, so the
  variable's key is recognised however many replacements ago it was; a command sends the kept key in its place
  with the warning `ENVIRONMENT_KEY_REPLACED`, and a refused key never leads to that advice while another key is
  kept.
- **No part of a key reaches standard error.** An error body is redacted before it is cut to 200 characters, which
  could leave the start of a key; anything shaped like a SnapHop key (`sh_agent_…`) is redacted, including one
  typed where the command's name goes; and an unknown flag before the command is refused by its name alone.
- **The credentials lock is opened inside its directory, and waited for at most 10 seconds.** A link at
  `credentials.json.lock` that led elsewhere was followed, and a stuck lock hung a command for good.
- **The release is refused when its tag was moved while it built,** and runs for different tags no longer cancel
  each other. SECURITY.md and ADR 0002 now say that only a ruleset on `v*` tags makes "a tag on `main`" hold.

### Fixed

- A request that may have run is no longer reported as "Nothing was carried out": an HTTP 2xx other than 200, and
  a JSON-RPC error other than parse, invalid request, unknown method and invalid parameters, are now
  `outcomeKnown: false`. `call` with a tool this build does not know no longer says "It is safe to repeat."
- `withdraw-map --id keep-me --yes other` withdrew `other`: an id given both ways is now refused with
  `CONFLICTING_ARGUMENT`. `--publish false` sent `false` as the map's id: a switch followed by `true` or `false` is
  now refused, with a hint to write `--publish=false`.
- A JSON flag followed by a stray `]` or `}` was sent as valid; it is now `INVALID_JSON`. `--args '{"apiKey": null}'`
  sent no key at all; `apiKey` that is not a key is now refused.
- `$SNAPHOP_MAPS_API_KEY` was not sent with `--url https://maps.snaphop.ai:443`: a scheme's own port is now dropped
  from a service address. A key kept under an address with `:443` or `:80` is found under the address without it,
  and moves there with its agent, workspace and every other field when `replace-key` or `register-agent
  --overwrite` replaces it, so the old key is not left behind.
- `help`, `version`, `schema` and `skill` failed when `$SNAPHOP_MAPS_URL` or `--timeout` was invalid; they no
  longer read either. `INVALID_URL` names `$SNAPHOP_MAPS_URL` when that is where the address came from.
- `--pretty` spread errors over several lines; standard error is now always one JSON document per line.
- A 401 when no key was sent, from `ping`, `tools`, `guide` or `register-agent`, was reported as `API_KEY_INVALID`.
- `skill install` without `--project` failed when the home skills directory, such as `~/.claude`, is a link a
  dotfile manager made. Only a project's links are now confined.
- The skill files and `skill pack`'s zip were always `0644`; they now honour the umask.
- On Windows, a command replacing the credentials file could fail while another read it. Reads now take the lock,
  shared, so that commands reading at once do not queue, and each command reads the file once. On a file system
  that cannot lock, such as some network ones, reading still works; keeping a key is refused, as before.
- `--credentials`, `$SNAPHOP_MAPS_CREDENTIALS` and `--project` are read relative to the working directory a run
  is given, as `@file` and `--output` are. A global flag written `--url=…` before the command is now read.
- The credentials file keeps fields a newer build wrote. `schema` lists no flags as `[]`, not `null`, and says that
  `call` sends a key and `skill` writes files. `SKILL.md` covers exit statuses 6 and 7, `INPUT_TOO_LARGE`, where
  the environment's key is sent, and switches.
- Answers sent as server-sent events are read, and a deadline that passes while an answer arrives is `TIMEOUT`.
- A refusal now reaches standard error with every field the service gave, and the service's own `hint` when this
  program has none for its code. A refusal in plain text is `REFUSED` with the text as `detail`, exit status 3,
  not an unreadable answer that may have been carried out.
- An answer to `register-agent` or `replace-key` without an `apiKey` is `INVALID_RESPONSE`, exit status 4, not
  `CREDENTIALS_NOT_SAVED`, whose hint pointed to a key that was not there.
- A string flag's value that is a switch's name, as in `update-map --name publish true`, is no longer taken for that
  switch and refused. An unknown flag with no command, such as `snaphop-maps --verison`, is now `INVALID_FLAG`, exit
  status 2, not the help with exit status 0.
- An error body with a byte that is not UTF-8, such as a page in Latin-1, lost everything from that byte on; each
  such byte is now shown as U+FFFD.
- A key given as `--args '{"apiKey": ...}'` that the service refused got the advice to register again with
  `--overwrite`, which would replace the key kept for the service. Its hint now points to the kept key, as for a
  refused `--api-key` or `$SNAPHOP_MAPS_API_KEY`.
- The documentation and `schema` now say that a key written into `--args` goes as that argument rather than a
  header, that `$SNAPHOP_MAPS_API_KEY` is passed over once the kept key replaced it, that a new key is kept before
  it is printed, and that a refusal without a code of its own is `REFUSED`. `SKILL.md` covers `API_KEY_EXPIRED`.
- `make dist` rebuilt nothing once `dist/` held a file; it now rebuilds every file. The coverage floor counted a
  rounded percentage and passed at 99.95%; it now counts statements. macOS and Windows now run the coverage floor
  too, and `scripts/ci-local.sh` checks staged changes for whitespace errors.

## 0.2.1 — 2026-09-30

### Security

Advisory [GHSA-4phv-xxcc-m8m6](https://github.com/snaphop/snaphop-maps-cli/security/advisories/GHSA-4phv-xxcc-m8m6)
covers the first two. Every version up to 0.2.0 is affected; upgrade to 0.2.1.

- **`skill install` no longer writes through links.** A project could plant `.claude/skills/snaphop-maps/SKILL.md`
  as a link to the credentials file, and `skill install --project` then replaced every kept key with the skill.
  The install now writes only inside the home or `--project` directory, refuses a skill directory that is a link
  or a link that leads outside, and replaces a link where a file goes. `skill pack --output` replaces a link too.
- **`$SNAPHOP_MAPS_API_KEY` is only sent to the environment's service** (ADR 0004): `$SNAPHOP_MAPS_URL`, or
  `https://maps.snaphop.ai` when that is not set. `--url` alone, such as a prompt could add to an agent's command,
  no longer sends it elsewhere; the command then uses the key kept for that service, or fails with
  `API_KEY_REQUIRED`.
- **Commands that keep keys at the same time no longer lose one.** Every writer of the credentials file now holds
  a lock, and `register-agent` and `replace-key` decide what to keep against the file as it is then; a key another
  command kept meanwhile is left in place, and the new one is printed with exit status 6. The file is also synced
  before and after it is renamed into place, so a crash cannot leave it empty.
- **Errors and warnings never show a key.** A key the command knows, from `--api-key`, `$SNAPHOP_MAPS_API_KEY` or
  the one it sent, is shown as `[REDACTED]` wherever a mistyped command line or an error body echoes it.
- Every GitHub Action is pinned to a full commit SHA, kept current by Dependabot, and `scripts/release-check.sh`
  refuses a release it cannot check against `main`.

### Fixed

- An answer that arrived with HTTP 200 but could not be read, such as one without structured content or one over
  8 MiB, was reported with `outcomeKnown: true` and "Nothing was carried out", although the tool may have run: an
  agent that repeated `create-map` could make two maps. It is now `outcomeKnown: false` with the tool's advice on
  repeating it, as is a JSON-RPC internal error.
- A JSON argument read from standard input was cut at 8 MiB and then refused as malformed. Standard input and
  `@file` are now both limited to 8 MiB and refused with `INPUT_TOO_LARGE`, and `@file` is read relative to the
  working directory a run is given.

## 0.2.0 — 2026-09-30

### Added

- **Parity with SnapHop Maps' 13 MCP tools** (its ADR 0026). New commands `get-account`, `get-installation`,
  `list-releases`, `rollback-map` (`--release N`, optionally `--expected-active N`) and `list-activity` call the
  server's new tools. The skill shows how to roll a map back, and `testdata/tools.json` is the server's tool list
  at snaphop-maps `05b98bb`.
- **An Agent Skill for AI assistants** (ADR 0003). `skills/snaphop-maps/SKILL.md` teaches Claude, ChatGPT and
  Codex, Gemini, Grok, Cursor and every other client that reads Agent Skills when and how to use the CLI. The
  binary embeds it: `snaphop-maps skill` prints it, `skill install --client claude|codex|gemini|grok|cursor|agents`
  installs it where that client looks, and `skill pack` writes the zip that claude.ai, ChatGPT and the model APIs
  take. Each release attaches the zip.
- `CONTRIBUTING.md`.
- **Releases publish themselves** (ADR 0002). Pushing a tag `vMAJOR.MINOR.PATCH` on `main` checks that the tag and
  this file agree, runs every check, builds each platform in its own concurrent job, attests each binary's build
  provenance, and publishes a GitHub release with the binaries, `SHA256SUMS` and this file's section as its notes.
  Running the workflow by hand with a tag rehearses that release from `main` and publishes nothing.

### Fixed

- `--view`'s help gave the opening zoom as 0 to 20. The service takes 0 to 22, and 20 is only the default
  `maxZoom`.

### Changed

- The README calls the project the SnapHop Maps CLI.

## 0.1.0 — 2026-09-30

### Added

- **`snaphop-maps`**, the SnapHop Maps command line for AI agents (ADR 0001). It has one command per MCP tool:
  `register-agent`, `create-map`, `list-maps`, `get-map`, `update-map`, `publish-map`, `withdraw-map` and
  `replace-key`. `call` reaches any tool, and `tools`, `guide` and `ping` return the server's `tools/list`,
  `initialize` and `ping`. It writes JSON on stdout, JSON errors with hints on stderr, and uses stable exit
  statuses. `schema` describes the program as JSON. Keys are kept per service in a `0600` credentials file.
- The CLI is released under the MIT license.
