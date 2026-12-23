# Command-line design contract

The CLI's interface is designed for agents that execute commands and read JSON. Its design lives in the command
tables: [`internal/cli/commands.go`](internal/cli/commands.go) for local commands and global flags,
[`internal/catalog/catalog_gen.go`](internal/catalog/catalog_gen.go) for each product's generated commands, and the
overlays beside them. Follow [REQUIREMENTS.md](REQUIREMENTS.md) and [SECURITY.md](SECURITY.md) when changing it.

## Commands and arguments

A command is `snaphop PRODUCT COMMAND` or a local `snaphop COMMAND`. A product's command is its MCP tool's name in
kebab case, generated with a flag per argument; the tool's own name works too. Keep parsing, help, examples and
`schema` in step through the tables. Global flags (`--url`, `--workspace`, `--timeout`, `--pretty`) come before or
after the command. A positional the overlay names may stand for its flag; given twice it fails instead of choosing
one silently. JSON flags accept inline JSON, `@file` and `-`; explicit flags override fields from `--args`. Write
boolean values as `--publish=false`. Keep local safety switches, such as `--yes`, out of tool arguments.

## Output and recovery

Product successes are the product's structured JSON result. `--pretty` changes indentation. Local `products`,
`auth`, `workspace`, `verify-release`, `version` and `schema` answer JSON. `help` prints text and `skill` its
Markdown. Errors and warnings remain one JSON document per stderr line even with `--pretty`. Keep the exit statuses
and code meanings stable; give every error a hint with a concrete next action. Report uncertain outcomes honestly.
Exit 5 is Maps' saved draft whose publication was refused; 6 a token `auth login` could not keep, revoked when it
could be; 7 an answer stdout could not take; 8 a proposal for a person to confirm on dash, printed with its link.
The alias's first stderr line is the `RENAMED` warning.

## Safety and discoverability

No output holds a token or session: not help, errors, warnings, `auth status` or the answer itself. No flag takes a
secret. `--yes` exists only for an explicitly destructive tool. Keep local commands usable offline, even with
invalid service configuration.

Update [`skills/snaphop/SKILL.md`](skills/snaphop/SKILL.md) alongside any behaviour an assistant relies on. Its
examples are executed by tests. Repository review skills under `.agents/skills/` support development and are
separate from that embedded skill. The CLI has no browser UI or design-system update workflow.
