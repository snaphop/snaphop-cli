// Command snaphop-maps is the alias that runs `snaphop maps COMMAND` for a snaphop-maps 0.9.0 command
// line, with a RENAMED warning on every run. Releases build it until 2027-06-30 (Stack ADR 0022,
// decision 2). It refuses --api-key: set $SNAPHOP_TOKEN instead.
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/snaphop/snaphop-cli/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// exit ends the process; tests replace it.
var exit = os.Exit

func main() {
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.RunMaps(ctx, cli.Env{
		Args:      os.Args[1:],
		Stdin:     os.Stdin,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		Getenv:    os.Getenv,
		HomeDir:   os.UserHomeDir,
		ConfigDir: os.UserConfigDir,
		Version:   cli.Version(version, debug.ReadBuildInfo),
	})
	stop()
	exit(code)
}
