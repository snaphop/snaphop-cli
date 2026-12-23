package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// ProgramTimeout is how long a program this one runs may take: $SNAPHOP_TOKEN_COMMAND's, or a
// keychain's command line, which may wait for a locked keychain.
const ProgramTimeout = 10 * time.Second

// goos and lookPath are this system's, unless a test gives its own.
var (
	goos     = runtime.GOOS
	lookPath = exec.LookPath
)

// errOutputTooLarge is a program that printed more than it may.
var errOutputTooLarge = errors.New("the program printed more than it may")

// programRunner runs a program directly, with no shell: argv is its path or name and its arguments,
// which never hold a secret. stdin, which may, is all it reads. It gets this program's environment
// without the SNAPHOP_ variables. It returns what the program printed,
// up to limit bytes, or errOutputTooLarge past that; what it wrote to standard error is discarded.
// The program is ended when ctx is.
type programRunner func(ctx context.Context, argv []string, stdin []byte, limit int) ([]byte, error)

// runProgram is the programRunner of this system.
func runProgram(ctx context.Context, argv []string, stdin []byte, limit int) ([]byte, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.Env = childEnvironment(os.Environ())
	out := &capped{limit: limit}
	cmd.Stdout = out
	// A child that leaves the output open past its own end, as one that starts another may, is not
	// waited for long.
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if err == nil && out.over {
		err = errOutputTooLarge
	}
	return out.kept.Bytes(), err
}

// childEnvironment is this program's environment without any SNAPHOP_ variable, so that no token,
// agent session or other credential it was given reaches a program it runs.
func childEnvironment(environ []string) []string {
	kept := []string{}
	for _, entry := range environ {
		if name, _, _ := strings.Cut(entry, "="); !strings.HasPrefix(strings.ToUpper(name), "SNAPHOP_") {
			kept = append(kept, entry)
		}
	}
	return kept
}

// capped keeps what is written up to its limit, and says whether more came. It takes all of it, so
// that the program is not stopped for writing. Its buffer is a field, not embedded, so that no copy
// reaches the buffer's own ReadFrom past the limit.
type capped struct {
	kept  bytes.Buffer
	limit int
	over  bool
}

func (c *capped) Write(p []byte) (int, error) {
	n := len(p)
	if room := c.limit - c.kept.Len(); n > room {
		c.over = true
		p = p[:max(room, 0)]
	}
	c.kept.Write(p)
	return n, nil
}
