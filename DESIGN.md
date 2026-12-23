# Command-line design contract

The CLI's interface is designed for agents that execute commands and read JSON. Its design lives in
[`internal/cli/commands.go`](internal/cli/commands.go), rather than a browser stylesheet or component library.
Follow [REQUIREMENTS.md](REQUIREMENTS.md) and [SECURITY.md](SECURITY.md) when changing it.

## Commands and arguments

Use the MCP tool's name with hyphens for a named command and expose its arguments as flags in the command table.
Keep parsing, help, examples and `schema` in step through that table. Required identifiers can be positional where
specified; conflicting identifiers fail instead of choosing one silently. JSON flags accept inline JSON, `@file`
and `-`; explicit flags override fields from `--args`. Write boolean values as `--publish=false`, not as a
separate word. Keep local safety switches out of tool arguments.

## Output and recovery

Service successes are the service's structured JSON result. `--pretty` changes indentation. Local `version`,
`schema` and `credentials` produce JSON. `help` prints text and `skill` prints its Markdown; `skill install` and
`skill pack` return JSON.
Errors and warnings remain one JSON document per stderr line even with `--pretty`. Keep the existing exit statuses
and code meanings stable; add a hint that gives the agent a concrete next action. Report uncertain outcomes
honestly, including on timeouts and unreadable responses. A saved draft with refused publication remains available
on stdout with exit status 5. Exit status 6 is unused since 0.9.0, which keeps no key; output failure uses exit
status 7 and explains whether the request was carried out. Every run's first stderr line is the `DEPRECATED`
warning ([ADR 0013](docs/decisions/0013-make-0-9-0-the-final-release.md)).

## Safety and discoverability

Do not echo tokens in help, errors, warnings or diagnostics. `credentials` describes the source without revealing
the token, and `--api-key` warns on every use. Withdrawal requires `--yes`.
Keep local commands usable offline, even with invalid service configuration.

Update [`skills/snaphop-maps/SKILL.md`](skills/snaphop-maps/SKILL.md) alongside any interface behavior an assistant
relies on. Its examples are executed by tests. Repository review skills under `.agents/skills/` support development
and are separate from that embedded user skill. The CLI has no browser UI or design-system update workflow.
