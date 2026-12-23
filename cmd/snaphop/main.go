// Command snaphop is SnapHop's products from the command line, for AI agents: `snaphop PRODUCT
// COMMAND`. Run it without arguments for help, or `snaphop schema` for the same as JSON.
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
	// A reader of standard output that goes away must not end the process before it has done its part:
	// writing then fails, and the failure is reported.
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, cli.Env{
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
