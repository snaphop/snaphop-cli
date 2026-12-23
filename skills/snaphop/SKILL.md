---
name: snaphop
description: Use SnapHop's products from a shell through the snaphop CLI, with a SnapHop API token: SnapHop Maps (create, publish, change, roll back and withdraw interactive web maps with markers), and the tools of SnapHop Job Robot and SnapHop Sign. Use when the user wants a map of places they can share as a link or embed, or wants to call a SnapHop product's tools, check which token a command would send, or verify a downloaded snaphop release.
license: MIT
compatibility: Needs a shell that can run the snaphop binary, a SnapHop API token in $SNAPHOP_TOKEN or kept with `snaphop auth login`, and HTTPS access to https://mcp.snaphop.ai.
metadata:
  homepage: https://github.com/snaphop/snaphop-cli
---

# SnapHop

`snaphop` reaches the tools of SnapHop's products behind the control plane, at
https://mcp.snaphop.ai/PRODUCT, one command per tool: `snaphop maps create-map`, `snaphop sign tools`. Every
command but `help` and `skill` prints one JSON document on stdout. A failure prints
`{"error": {"code", "message", "hint", ...}}` on stderr and exits with a nonzero status. Read `hint`: it is the next
step. A line `{"warning": ...}` on stderr changes nothing.

```sh
snaphop products
snaphop version
```

`products` lists each product, its MCP server and how many tools this build has commands for. SnapHop Maps has a
command per tool. SnapHop Job Robot and SnapHop Sign have `tools`, `call`, `guide` and `ping` for now.

## Before the first command

1. Check the CLI is there: `snaphop version`. If it is not, install it with
   `go install github.com/snaphop/snaphop-cli/cmd/snaphop@latest`, or download it from
   https://github.com/snaphop/snaphop-cli/releases and check it with `snaphop verify-release DIRECTORY`.
2. Check for a token: `snaphop auth status`. If `source` is `none`, ask the user to sign in to
   https://dash.snaphop.ai as an owner or admin of their workspace, open **API tokens**, create one with the
   scopes the product needs (for SnapHop Maps `maps:workspace:write`, or `maps:workspace:read` to only read), and
   either set `$SNAPHOP_TOKEN` to it where you run, or keep it themselves with
   `snaphop auth login --with-token --workspace ws_... < token-file`.
3. Never ask for the token in the conversation, repeat it, write it into a file you show, or put it on a command
   line. No flag of this CLI takes one. No output of this CLI ever holds it.

The token belongs to one workspace and decides it, so no command names a workspace. People, invitations and API
tokens are managed on https://dash.snaphop.ai, not here: tell the user what to do there.

- `$SNAPHOP_TOKEN` is sent only to https://mcp.snaphop.ai, or to the control plane `$SNAPHOP_MCP_URL` names. A kept
  token goes only to the control plane it was kept for. `--url` alone sends neither anywhere
  (`TOKEN_NOT_FOR_ADDRESS`, exit 2).
- `snaphop auth status` says where a command's token would come from: `agentSession`, `tokenCommand`, `token`,
  `kept` or `none`, and never the token. `snaphop workspace list` lists the kept ones, and
  `snaphop workspace use ws_...` chooses one. `snaphop auth logout` revokes the kept token and forgets it.
- On a contained VM, `$SNAPHOP_AGENT_SESSION` and `$SNAPHOP_MCP_URL` are set for you, and the host's proxy adds the
  token. Leave them as they are.

## Maps: make one

You supply the coordinates. Every position is **`[longitude, latitude]`, longitude first**. Lisbon is
`[-9.14, 38.71]`, not `[38.71, -9.14]`. Use coordinates you are sure of or that a tool gave you. Never guess them.

```sh
snaphop maps create-map --name "Coffee in Lisbon" --style positron \
  --markers '[{"position": [-9.1427, 38.7107], "title": "A Brasileira", "description": "Open since 1905"},
              {"position": [-9.1365, 38.7139], "title": "Fabrica Coffee Roasters", "color": "#b5452b"}]'
```

- The answer's `id` names the map in every later command. `published.page` is the link to give the user.
  `published.embedScript` and `published.embedFrame` are HTML they can paste into a web page.
- `name` and each marker `title` are 1 to 120 characters, a `description` at most 1000, `color` is `#rrggbb`. All of
  it is plain text, never HTML or Markdown. A map holds at most 500 markers. `snaphop maps get-installation` lists
  the styles this installation offers.
- Leave `--view` out and the map opens on all of its markers. A long marker list is easier to pass from a file,
  `--markers @markers.json`, or from standard input, `--markers -`.
- `--publish=false` keeps the map a draft. A switch takes its value after `=`: `--publish false` is refused.

## Maps: change, publish, roll back and withdraw

```sh
snaphop maps list-maps
snaphop maps get-map MAP_ID
snaphop maps update-map MAP_ID --name "Coffee in Lisbon, 2026"
snaphop maps publish-map MAP_ID
snaphop maps list-releases MAP_ID
snaphop maps rollback-map MAP_ID --release 1
snaphop maps list-activity
snaphop maps withdraw-map MAP_ID --yes
```

- `list-maps`, `list-releases` and `list-activity` page: while `nextCursor` is not null, run it again with
  `--cursor` set to it.
- `update-map` replaces only the fields you give, and `--markers` the **whole** list: to add one, read the map with
  `get-map` and send every marker plus the new one.
- `rollback-map` makes an earlier release live; the draft stays as it is.
- `withdraw-map` takes the map down for good. Ask the user first, and pass `--yes` only once they have agreed.
  `--yes` exists only for a tool its product calls destructive, and confirms nothing for a person.
- Exit 5: the map was saved, but its publication was refused. stdout holds the map, with `publicationError`.

## Job Robot, Sign and any tool

```sh
snaphop jobrobot tools
snaphop sign tools
snaphop sign call TOOL --args '{}'
snaphop jobrobot call TOOL --args '{"limit": 5}'
snaphop sign guide
snaphop jobrobot guide
snaphop sign ping
snaphop jobrobot ping
snaphop maps tools
snaphop maps call list_maps --args '{"limit": 5}'
snaphop maps guide
snaphop maps ping
```

`tools` lists each tool with the JSON Schema of its arguments; `call TOOL --args JSON` calls one. `guide` returns
the product's own instructions: read it before a product's first call. `ping` checks it answers.

`call` on `jobrobot` and `sign` has no `--yes` guard yet: this build has no copy of their tool files, so it cannot
tell which of their tools are destructive, and calls any of them straight away. Before calling a Job Robot or Sign
tool that deletes, sends or withdraws something, read its annotations in `tools` and ask the user first.

## When a person must confirm

Some actions are proposed, not done: exit **8**, with stdout holding the product's answer and its `link` to
https://dash.snaphop.ai, and a `PROPOSED` warning. Nothing is applied until a person confirms it there. Give the
user the link, and do not repeat the request: it would propose it again.

`PERSON_REQUIRED` (exit 3) means only a person can do this at all, signed in on https://dash.snaphop.ai. Tell the
user what you were asked to do and `error.detail`'s reason, and ask them to do it there.

## Exit statuses and errors

| Status | Meaning | What to do |
| ------ | ------- | ---------- |
| 0 | Done. | Read stdout. |
| 1 | The CLI could not do its own part, such as running `$SNAPHOP_TOKEN_COMMAND` or reading a kept token. Nothing was sent. | Follow `hint`. |
| 2 | The command line or environment is wrong. Nothing was sent. | Fix it as `error.message` says. |
| 3 | The service refused and changed nothing. | Act on `error.code` and `hint`. |
| 4 | The exchange failed. | If `error.outcomeKnown` is not true, it may have been carried out: follow `hint` before repeating. |
| 5 | SnapHop Maps: saved, but publishing was refused. | stdout holds the map, with `publicationError`. |
| 6 | `auth login` got a token but could not keep it. | `error.revoked` says whether it was revoked. |
| 7 | The command did its part, but stdout could not take the answer. | `hint` says what became of it. |
| 8 | Proposed: a person confirms it on dash. | Give the user the `link`. Do not repeat. |

- `TOKEN_INVALID` (exit 3): the control plane refused the token as unknown, expired or revoked. Ask the user for a
  new one. `NO_TOKEN` (exit 2): none was given for this address. Any other 401, such as `ASSERTION_EXPIRED` (exit
  4), is not about the token: try again, and if it repeats, tell the user, with `correlationId`.
- `SCOPE_DENIED` or `WORKSPACE_FORBIDDEN`: the token lacks the product's scopes, or the workspace lacks the product.
- `UNKNOWN_TOOL`: the product has no such tool; `hint` says whether to update snaphop.
- `MAP_INVALID`: `error.fields` names each refused field, such as `markers[3].position`: swapped coordinates, often.
- `MAP_NOT_FOUND`, `DRAFT_CHANGED`, `RELEASE_UNAVAILABLE`, `ACTIVE_RELEASE_CHANGED`, `MAP_LIMIT_REACHED` and
  `TOO_MANY_REQUESTS` each come with the next step in `hint`.

Never repeat `create-map` after a failed exchange without first running `list-maps` and looking for the map by name.

## More

- `snaphop help`, `snaphop help maps` and `snaphop help maps create-map` explain the CLI, a product and a command;
  `snaphop schema` describes all of it as JSON.
- `snaphop skill` prints this skill. `snaphop skill install --client NAME` installs it for Claude Code, Codex,
  Gemini CLI, Grok Build, Cursor or `agents`, and `snaphop skill pack` builds a zip to upload.
- `snaphop verify-release DIRECTORY --tag vX.Y.Z` checks a downloaded release's ML-DSA-65 signature and files.
- `snaphop-maps`, the old command, still runs as `snaphop maps` until 2027-06-30, with a `RENAMED` warning.
