package cli

import (
	"context"
	"strings"
)

// AliasUntil is the last day releases build the snaphop-maps alias (Stack ADR 0022, decision 2; ADR
// 0014 here).
const AliasUntil = "2027-06-30"

// renamed is the warning every run of the alias writes first.
var renamed = Problem{
	Code: "RENAMED",
	Message: "snaphop-maps is now `snaphop maps`, from github.com/snaphop/snaphop-cli. This alias is built until " + AliasUntil +
		", and then no longer.",
	Hint: "Run `snaphop maps COMMAND` in its place, with the same flags and exit statuses; install it with " +
		"`go install github.com/snaphop/snaphop-cli/cmd/snaphop@latest`. This warning changes no exit status.",
}

// RunMaps runs a snaphop-maps 0.9.0 command line as `snaphop maps`, with 0.9.0's command names, flags
// and exit statuses, except --api-key: snaphop takes no secret on a command line, so it is refused.
func RunMaps(ctx context.Context, env Env) int {
	env = defaults(env)
	inv := &invocation{env: env}
	inv.warn(renamed)
	for _, arg := range env.Args {
		if name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "="); strings.HasPrefix(arg, "-") && name == "api-key" {
			return inv.usage("SECRET_ON_COMMAND_LINE", "snaphop takes no token on its command line, so the snaphop-maps alias refuses --api-key: it reaches shell history and the list of processes. Nothing was sent.",
				"Set $SNAPHOP_TOKEN to the token instead, or keep it with `snaphop auth login --with-token --workspace ws_...`.")
		}
	}
	env.Args = mapsArgs(env.Args)
	return run(ctx, env)
}

// mapsArgs is a snaphop-maps command line as a snaphop one: its own local commands as snaphop's, and
// every other command as maps's.
func mapsArgs(args []string) []string {
	name, rest, _ := splitCommand(args)
	switch name {
	case "":
		return append([]string{"maps"}, args...)
	case "version", "schema", "skill":
		return append([]string{name}, rest...)
	case "help":
		return append([]string{"help", "maps"}, rest...)
	case "credentials":
		return append([]string{"auth", "status"}, rest...)
	}
	return append([]string{"maps", name}, rest...)
}
