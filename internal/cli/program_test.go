package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// helperProgram, as the test binary's first argument, makes it a program for runProgram to run: one
// that prints a token, writes a secret to standard error, prints too much, sleeps or exits 3.
const helperProgram = "snaphop-test-program"

func TestMain(m *testing.M) {
	if len(os.Args) > 2 && os.Args[1] == helperProgram {
		os.Exit(helper(os.Args[2], os.Args[3:]))
	}
	os.Exit(m.Run())
}

func helper(mode string, args []string) int {
	switch mode {
	case "token":
		fmt.Fprintln(os.Stderr, "secret on stderr "+otherToken)
		fmt.Println(controlPlaneToken)
	case "echo":
		// Prints its standard input and its arguments.
		in, _ := io.ReadAll(os.Stdin)
		fmt.Printf("%s|%s", in, strings.Join(args, " "))
	case "flood":
		fmt.Print(strings.Repeat("x", 5000))
	case "sleep":
		time.Sleep(time.Minute)
	case "exit3":
		fmt.Fprintln(os.Stderr, "failed with "+otherToken)
		return 3
	}
	return 0
}

// TestRunProgram is the real programRunner: no shell, standard input given, standard error discarded,
// output capped, and the program ended at its deadline.
func TestRunProgram(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	out, err := runProgram(ctx, []string{os.Args[0], helperProgram, "token"}, nil, 4<<10)
	if err != nil || string(out) != controlPlaneToken+"\n" {
		t.Fatalf("token: %q, %v", out, err)
	}
	// No shell reads the arguments: $HOME and ; are only words.
	out, err = runProgram(ctx, []string{os.Args[0], helperProgram, "echo", "$HOME;", "`id`"}, []byte("in"), 4<<10)
	if err != nil || string(out) != "in|$HOME; `id`" {
		t.Fatalf("echo: %q, %v", out, err)
	}
	out, err = runProgram(ctx, []string{os.Args[0], helperProgram, "flood"}, nil, 4<<10)
	if !errors.Is(err, errOutputTooLarge) || len(out) != 4<<10 {
		t.Fatalf("flood: %d bytes, %v", len(out), err)
	}
	var exit *exec.ExitError
	if out, err = runProgram(ctx, []string{os.Args[0], helperProgram, "exit3"}, nil, 4<<10); !errors.As(err, &exit) || exit.ExitCode() != 3 || len(out) != 0 {
		t.Fatalf("exit3: %q, %v", out, err)
	}
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err = runProgram(short, []string{os.Args[0], helperProgram, "sleep"}, nil, 4<<10); err == nil || time.Since(started) > 20*time.Second {
		t.Fatalf("sleep: %v after %s", err, time.Since(started))
	}
	if _, err = runProgram(ctx, []string{"/no/such/program"}, nil, 4<<10); err == nil {
		t.Fatal("a missing program ran")
	}
}

// TestATokenCommandRunsForReal: the whole path, through the real runner, with a program that writes a
// secret to standard error, which is never shown, and one that fails the same way.
func TestATokenCommandRunsForReal(t *testing.T) {
	t.Parallel()
	s, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"ok": true}) })
	delete(h.vars, "SNAPHOP_TOKEN")
	h.program = runProgram
	h.vars["SNAPHOP_TOKEN_COMMAND"] = `["` + strings.ReplaceAll(os.Args[0], `\`, `\\`) + `", "` + helperProgram + `", "token"]`
	o := h.maps("list-maps")
	o.success(t)
	if r := s.only(); r.Auth != "Bearer "+controlPlaneToken || strings.Contains(o.stdout+o.stderr, otherToken) {
		t.Fatalf("sent %q; stderr %s", r.Auth, o.stderr)
	}
	h.vars["SNAPHOP_TOKEN_COMMAND"] = strings.Replace(h.vars["SNAPHOP_TOKEN_COMMAND"], `"token"`, `"exit3"`, 1)
	o = h.maps("list-maps")
	if p := o.failure(t, exitFailure, "TOKEN_COMMAND_FAILED"); *p.ExitStatus != 3 || strings.Contains(o.stderr, otherToken) || strings.Contains(o.stderr, "failed with") {
		t.Fatalf("error %+v", p)
	}
}

func TestCappedTakesEverything(t *testing.T) {
	t.Parallel()
	c := &capped{limit: 3}
	if n, err := c.Write([]byte("ab")); n != 2 || err != nil || c.over {
		t.Fatal("under the limit")
	}
	if n, err := c.Write([]byte("cdef")); n != 4 || err != nil || !c.over || c.kept.String() != "abc" {
		t.Fatalf("over the limit: %d %v %q", n, err, c.kept.String())
	}
	if n, _ := c.Write([]byte("g")); n != 1 || c.kept.String() != "abc" {
		t.Fatal("past the limit")
	}
}

// TestTheDefaultsAreThisSystems: a caller that gives none gets this system's runner, keychain and keys.
func TestTheDefaultsAreThisSystems(t *testing.T) {
	t.Parallel()
	env := defaults(Env{})
	if env.HTTP == nil || env.goos != goos || env.program == nil || env.lookPath == nil || env.programTimeout != ProgramTimeout ||
		env.releaseKeys == nil || env.now == nil {
		t.Fatalf("defaults %+v", env)
	}
}
