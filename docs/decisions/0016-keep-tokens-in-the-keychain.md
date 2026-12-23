# 0016 — Keep a token in the system keychain, bound to its control plane, never on a command line

Accepted 2026-12-23. Carries out decisions 5 and 6 of Stack ADR 0022. Keeps [0004](0004-send-a-key-only-to-its-service.md)'s
rule that a credential goes only to the service it is bound to. Supersedes [0013](0013-make-0-9-0-the-final-release.md)'s
"nothing is kept".

## Context

- A person who gives an agent a token wants it kept, not exported in every shell. Stack ADR 0022 asks for the
  system keychain, reached without cgo and without passing a secret as a program's argument, and a `0600` file
  where that is not possible.
- `security add-generic-password -w TOKEN` puts the token in the list of processes, so it may never be used.
- Browser sign-in (RFC 8252) needs a control plane flow that is not built yet. Until it is, a token is pasted on
  standard input.

## Decision

`snaphop auth login --with-token --workspace ws_...` reads one token from standard input, up to 4 KiB, and keeps it
for that workspace, bound to the control plane the environment names: `$SNAPHOP_MCP_URL` and `$SNAPHOP_API_URL`,
or `https://mcp.snaphop.ai` and `https://api.snaphop.ai`. With `$SNAPHOP_MCP_URL` set and `$SNAPHOP_API_URL` not, it
refuses (`API_URL_REQUIRED`): a token would have nowhere to be revoked. `--workspace` is required, as the control
plane cannot yet say which workspace a token is for.

The keychain, per system, keeping the secret off every command line:

| System | Keychain | How the secret travels |
| --- | --- | --- |
| macOS | the login keychain, through `/usr/bin/security` at its fixed path | `security -i`, which reads `add-generic-password -U -a ACCOUNT -s snaphop-cli -l LABEL -w TOKEN` from standard input. Each word is quoted, and a word holding a quote, a backslash or a line break is refused. Reading back uses `find-generic-password -w`, whose answer is on standard output. |
| Linux and the BSDs | the freedesktop Secret Service (GNOME Keyring, KWallet), through `secret-tool` from `PATH` | `secret-tool store --label=LABEL service snaphop-cli account ACCOUNT` reads the secret from standard input; `lookup` prints it. |
| Windows | the Credential Manager, through `CredWriteW`, `CredReadW` and `CredDeleteW` in `advapi32.dll` | `syscall`, with no program run: a generic credential named `snaphop-cli:ACCOUNT`, persisted for the local machine. |

`ACCOUNT` is `WORKSPACE@MCP-URL api=API-URL sha256=DIGEST`, where `DIGEST` is the lowercase hex SHA-256 of
`WORKSPACE@MCP-URL api=API-URL` exactly as written. The readable part names the workspace, MCP host and API a kept
token is found by, so a person can tell the items apart; a space separates its parts, which no address the CLI
accepts holds. The digest makes the name unique even to a keychain that matches names without regard to case, as the
Windows Credential Manager may: `ws_Ab` and `ws_ab`, or addresses whose paths differ only in case, give digests that
differ in more than case, so no two kept tokens ever share an item, and a token read from an item is always the one
kept for that workspace and the API it is then sent to, to be revoked or replaced. Items named as builds of this
branch named them before, `WORKSPACE@MCP-URL` or the readable part alone, were never released and are never read:
their kept token is refused unsent (`KEPT_TOKEN_UNREADABLE`) until the person signs in again, and the item may be
removed by hand. On Windows the item's `UserName`, which Windows caps at 513 characters, is not set, so a long
address cannot fail it; a name past `TargetName`'s 32767 characters is refused. On macOS the `security -i` line is
refused past 4000 bytes: Apple's `security` reads each interactive line into a 4096-byte buffer and reads what does
not fit as the next command. A refused name keeps the token in the file, with `CREDENTIALS_IN_FILE` saying why.
Every program runs with no shell, for at most 10 seconds, with its standard error discarded. After storing, the
token is read back and compared: a keychain whose command line says it kept what it did not leaves the token in the
file instead, and its item is removed; an item that cannot be removed, then or on `auth logout`, is a
`KEYCHAIN_COPY_NOT_REMOVED` warning. So is a token kept in a keychain that `auth logout` cannot reach, whose token
it can then neither read nor revoke: the warning says the token may still be live. Signing in again for the same
workspace, MCP host and API revokes the token kept before, or warns `PREVIOUS_TOKEN_NOT_REVOKED`.

Where no keychain is reachable (`secret-tool` not installed, no session bus, a build for another system), or it
failed, the token goes in `<user config dir>/snaphop/credentials.json`: written whole and renamed into place under
an exclusive lock, mode `0600`, with a `CREDENTIALS_IN_FILE` warning saying why. A file that others could read is
made private again, with a `CREDENTIALS_FILE_EXPOSED` warning. The file records each token's workspace, MCP and
API address, storage and when it was kept, and holds the secret only for the file's own tokens.

- A kept token is sent only to `MCP-URL/<product>` it was kept for and revoked only at its API. It is never sent to
  an address `--url`, `$SNAPHOP_MCP_URL` or `$SNAPHOP_MAPS_URL` names unless that address is the one it was kept
  for: with another `$SNAPHOP_MCP_URL`, it is not even found.
- `snaphop workspace list` lists the kept tokens without their secrets; `snaphop workspace use ws_...` makes one
  active; `--workspace ws_...` chooses one for a command. A credential from the environment wins, with a
  `WORKSPACE_IGNORED` warning if `--workspace` was also given.
- `snaphop auth status` says where a command's credential would come from (`agentSession`, `tokenCommand`,
  `token`, `kept` or `none`), and the kept token's workspace and storage, never the token. `introspection` is false
  until the control plane can say a token's scopes and expiry.
- `snaphop auth logout` revokes the kept token with `DELETE /v1/token` at its API, then forgets it, from the
  keychain and the file. A token that could not be revoked is still forgotten, and `TOKEN_NOT_REVOKED` says it stays
  valid until it expires.
- No output ever holds a token. There is no `auth login --print` and no `--no-save` until browser sign-in, the only
  way a token reaches this program that a person did not already hold, is built.

A keychain is protection at rest only. It encrypts the token, locks it with the session and keeps it out of plain
files and their backups. It is no stronger than the `0600` file against another process of the same user: an item
`security` creates trusts `security`, which any such process can run, and the Secret Service and Credential Manager
answer any of them too. Short token lifetimes, 24 hours by default, bound that.

## Consequences

- `TestWorkspacesThatDifferInCaseHaveItemsOfTheirOwn` keeps `ws_Ab` and `ws_ab` in a fake keychain that matches
  names without regard to case, and checks that each is sent only its own token.
- `TestAKeychainItemIsOnlyItsOwnAPIs` keeps tokens for one workspace and MCP host under two APIs and checks that
  neither API ever sees the other's token.
- `TestATokenIsKeptInTheKeychainAndNeverAnArgument` runs each path's program calls against a fake and fails if any
  argument holds the token. `TestTheWindowsCredentialManager` runs the real Credential Manager on Windows CI.
- The macOS keychain and the Secret Service themselves are exercised natively only by a person on such a machine;
  CI runs neither.
