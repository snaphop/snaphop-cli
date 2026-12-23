---
name: snaphop-maps
description: Create, publish, change and withdraw interactive web maps with markers through the SnapHop Maps CLI (snaphop-maps), with a SnapHop API token. Use when the user wants a map of places, addresses, stops or points of interest that they can open, share as a link or embed in a web page, or wants to change or take down a map made earlier with SnapHop Maps.
license: MIT
compatibility: Needs a shell that can run the snaphop-maps binary, a SnapHop API token in $SNAPHOP_TOKEN, and HTTPS access to https://mcp.snaphop.ai.
metadata:
  homepage: https://github.com/snaphop/snaphop-maps-cli
---

# SnapHop Maps

SnapHop Maps publishes an interactive web map with plain-text markers at a stable link, the **page**, and as HTML to
embed in any web page. The `snaphop-maps` command drives it, through SnapHop Maps' MCP server behind SnapHop's control
plane, at https://mcp.snaphop.ai/maps. Every command but `help` and `skill` prints one JSON document on stdout. A
failure prints `{"error": {"code", "message", "hint", ...}}` on stderr and exits with a nonzero status. Read `hint`: it is
the next step.

## This CLI is being replaced

`snaphop-maps` 0.9.0 is its last release. The `snaphop` command, from https://github.com/snaphop/snaphop-cli, replaces
it, and `snaphop maps COMMAND` will do what `snaphop-maps COMMAND` does. Every run writes a `DEPRECATED` warning to
stderr first. It changes no exit status: ignore it, but mention it to the user once if they ask about the setup.
Keep using `snaphop-maps` until `snaphop` is released.

## Before the first map

1. Check the CLI is there: `snaphop-maps version`. If it is not, install it with
   `go install github.com/snaphop/snaphop-maps-cli/cmd/snaphop-maps@v0.9.0`, or download the binary for this
   platform from https://github.com/snaphop/snaphop-maps-cli/releases.
2. Check for a token: `snaphop-maps credentials`. If `keySource` is `token`, the user gave you a SnapHop API token
   in `$SNAPHOP_TOKEN`, and you are ready. If it is `none`, ask the user to sign in to https://dash.snaphop.ai as an
   owner or admin of their workspace, open **API tokens**, create one for SnapHop Maps with `maps:workspace:write`
   (or `maps:workspace:read` to only read), and set `$SNAPHOP_TOKEN` to it in the environment you run in.
3. Never ask for the token in the conversation, repeat it, write it into a file or put it on a command line.
   `--api-key` still takes a token, but every use warns `SECRET_ON_COMMAND_LINE`: it reaches shell history and the
   list of processes.

The token belongs to one workspace and decides it, so no command names a workspace. SnapHop Maps API keys, from
`register-agent`, `$SNAPHOP_MAPS_API_KEY` or a credentials file, stopped working on 2026-12-01, and this CLI no longer
reads them. People, invitations and API tokens are managed on https://dash.snaphop.ai, not here: tell the user what to
do there.

- `$SNAPHOP_TOKEN` is only sent to `$SNAPHOP_MAPS_URL`, or to https://mcp.snaphop.ai/maps when that is not set.
  `--url` alone never sends it elsewhere (`API_KEY_REQUIRED`). A `--url` or `$SNAPHOP_MAPS_URL` naming
  https://maps.snaphop.ai is refused with `INVALID_URL`: leave it out.
- `API_KEY_INVALID` (exit 3) means the control plane refused the token as unknown, expired or revoked, and
  `TOKEN_REQUIRED` that it got none: ask the user for a new one. Any other 401, such as `ASSERTION_EXPIRED` (exit
  4), is not about the token: nothing was carried out, so try again, and if it repeats, tell the user, with
  `correlationId`. Never ask for a new token because of it.
- `SCOPE_DENIED` or `WORKSPACE_FORBIDDEN` means the token lacks SnapHop Maps' scopes, or the workspace does not
  have SnapHop Maps: ask the user to check on the dashboard, and for a token with `maps:workspace:write`.
- `SIGNING_UNAVAILABLE` or `UPSTREAM_BUSY` (exit 4, `outcomeKnown` true): nothing was carried out. Wait and try
  again.

## Make a map

You supply the coordinates. Every position is **`[longitude, latitude]`, longitude first**. Lisbon is
`[-9.14, 38.71]`, not `[38.71, -9.14]`. Use coordinates you are sure of or that a tool gave you. Never guess them:
a marker in the sea looks as wrong to the user as a missing one.

```sh
snaphop-maps create-map --name "Coffee in Lisbon" --style positron \
  --markers '[{"position": [-9.1427, 38.7107], "title": "A Brasileira", "description": "Open since 1905"},
              {"position": [-9.1365, 38.7139], "title": "Fabrica Coffee Roasters", "color": "#b5452b"}]'
```

- The answer's `id` names the map in every later command. `published.page` is the link to give the user.
  `published.embedScript` and `published.embedFrame` are HTML they can paste into a web page. A new map's page may
  take up to a minute to appear.
- `name` and each marker `title` are 1 to 120 characters. A `description` is at most 1000 characters and may contain
  line breaks. `color` is `#rrggbb`. All of it is plain text: never HTML or Markdown.
- A map holds at most 500 markers. `style` is one of `liberty` (the default), `bright`, `positron`, `dark` or
  `fiord`. `snaphop-maps get-installation` lists the styles this installation offers.
- Leave `--view` out and the map opens on all of its markers. Give one only when the user wants a particular
  opening view: `--view '{"center": [-9.14, 38.71], "zoom": 13}'`. `--controls '{"cooperativeGestures": true}'`
  makes a page scroll past an embedded map until the reader uses two fingers or a modifier key.
- A long marker list is easier to pass from a file, `--markers @markers.json`, or from standard input,
  `--markers -`. Either may hold up to 8 MiB (`INPUT_TOO_LARGE` beyond that).
- `--publish=false` keeps the map a draft, and `snaphop-maps publish-map MAP_ID` publishes it later. A switch takes
  its value after `=`: `--publish false` is refused, since `false` would be read as the map's id.

## Change, publish and withdraw

```sh
snaphop-maps list-maps
snaphop-maps get-map MAP_ID
snaphop-maps update-map MAP_ID --name "Coffee in Lisbon, 2026"
snaphop-maps update-map MAP_ID --markers '[{"position": [-9.1427, 38.7107], "title": "A Brasileira"}]'
snaphop-maps publish-map MAP_ID
snaphop-maps withdraw-map MAP_ID --yes
```

- `list-maps` lists each map's `id`, `name`, `activeRelease`, `unpublishedChanges` and marker count, under `maps`,
  oldest first and 50 at a time. While `nextCursor` is not null there are more: run it again with
  `--cursor` set to that value, and `--limit` up to 200 for bigger pages.
- `get-map` returns the whole map, including its `draft`: the definition you can change.
- `update-map` replaces only the fields you give. `--markers` replaces the **whole** list, so to add one marker,
  read the map with `get-map` and send every marker plus the new one. New markers without a new `--view` get a view
  that shows them all. It publishes unless given `--publish=false`, and the link and every embed show the change
  within about a minute.
- `withdraw-map` takes the map down for good: the link and every embed stop working, and it cannot be undone. Ask
  the user first, and pass `--yes` only once they have agreed.

## Roll back to an earlier release

Each publication makes a new numbered release. If a change went wrong, make an earlier release live again:

```sh
snaphop-maps list-releases MAP_ID
snaphop-maps rollback-map MAP_ID --release 1
```

- `list-releases` lists every release, newest first, with its `number`, state and when it was published and last
  made live, under `releases`. It pages the same way as `list-maps`.
- `rollback-map` makes that release live. The page link and every embed show it within about a minute. The draft
  is left as it is, so the next `publish-map` publishes the draft, not the rolled-back release.
- The rollback is refused with `ACTIVE_RELEASE_CHANGED` if another release went live since you looked.
  `--expected-active N` names the release you expect to be live, and defaults to the one live now.

## Keep a map

- A map stays until it is withdrawn. The workspace's people see it on https://dash.snaphop.ai, and `get-map`
  returns its whole `draft`, which `create-map --args` takes back as it is.
- A token lasts as long as the user chose when they created it. When it expires, commands answer
  `API_KEY_INVALID`: ask the user for a new one.

## Exit statuses and errors

| Status | Meaning | What to do |
| ------ | ------- | ---------- |
| 0 | Done. | Read stdout. |
| 1 | The CLI could not do its own part, such as reading standard input. Nothing was sent. | Follow `hint`. |
| 2 | The command line is wrong. Nothing was sent. | Fix it as `error.message` says. |
| 3 | The service refused and changed nothing. | Act on `error.code` and `hint`. |
| 4 | The exchange failed. | If `error.outcomeKnown` is not true, the request may have been carried out. Follow `hint` before repeating. |
| 5 | The map was saved, but publishing it was refused. | stdout holds the map, with `publicationError`. |
| 6 | Not used since 0.9.0, which keeps no key. | - |
| 7 | The command did its part, but stdout could not take the answer. | `hint` says what became of it. Do not repeat a change before checking it. |

Refusals you will meet:

- `MAP_INVALID`: `error.fields` names each refused field by its path, such as `markers[3].position`. Swapped
  coordinates are the usual cause.
- `MAP_NOT_FOUND`: the id is wrong or the map was withdrawn. Run `list-maps`.
- `RELEASE_UNAVAILABLE`: that release cannot be made live. Run `list-releases`. A map never published has none.
- `DRAFT_CHANGED`: run `get-map` again and redo the change.
- `TOO_MANY_REQUESTS`: wait and try again later.
- `MAP_LIMIT_REACHED`: the workspace is full. Offer to withdraw a map the user no longer needs.
- `REFUSED`: the service refused without a code of its own. `error.detail` holds what it said.
- `API_KEY_INVALID`: the token is unknown, expired or revoked. Check `snaphop-maps credentials` for where it came
  from, and ask the user for a new one.
- `API_KEY_REQUIRED` (exit 2): no token was given for the service, and nothing was sent. See
  [Before the first map](#before-the-first-map).
- `API_KEY_ARGUMENT` (exit 2): `--args` held an `apiKey`, which no tool takes. Leave it out; the token goes in
  `$SNAPHOP_TOKEN`.
- `API_MOVED`: something answered as SnapHop Maps' old address. Leave out `--url` and `$SNAPHOP_MAPS_URL`, and ask
  the user for a SnapHop API token, as `hint` says.
- `UNKNOWN_TOOL`: the service has no such tool. Accounts, members, invitations and tokens are managed on
  https://dash.snaphop.ai.
- `SCOPE_DENIED` or `WORKSPACE_FORBIDDEN`: the token cannot reach SnapHop Maps in its workspace, or the workspace
  does not have SnapHop Maps. Ask the user to check on https://dash.snaphop.ai, and for a token with
  `maps:workspace:write`.
- An error with `correlationId` names the request to SnapHop: give it to the user when you report a failure.
- `HTTP_401` (exit 4) is a refusal from something other than the service, such as a proxy. It says nothing about the
  token: never ask for a new one because of it. Check `--url` and try again.

Never repeat `create-map` after a failed exchange without first running `list-maps` and looking for the map by name.
Otherwise the user may end up with two maps.

## More

- `snaphop-maps get-installation` shows what applies to every map: the styles, the basemap and where maps are
  delivered from. `snaphop-maps list-activity` lists the workspace's events of the last month, such as publications, rollbacks and
  withdrawals, and who did them, under `events`, newest first. It pages the same way as `list-maps`.
- `snaphop-maps help COMMAND` explains one command, and `snaphop-maps schema` describes every command as JSON.
- `snaphop-maps guide` returns the service's own instructions and limits.
- `snaphop-maps tools` lists the service's tools, and `snaphop-maps call TOOL --args JSON` calls any of them.
- `snaphop-maps skill` prints this skill. `snaphop-maps skill install --client NAME` installs it for Claude Code,
  Codex, Gemini CLI, Grok Build, Cursor or `agents`, and `snaphop-maps skill pack` builds a zip to upload.
- `snaphop-maps ping` checks the service answers.
- Without a shell, the same service is an MCP server at https://mcp.snaphop.ai/maps, with a SnapHop API token.
