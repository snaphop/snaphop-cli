package main

import (
	"os"
	"testing"
)

// TestMainExitsWithTheStatus runs the alias's real entry point with the real environment, as a shell
// would, and checks the exit status it ends with: --api-key is refused, as nothing else is.
func TestMainExitsWithTheStatus(t *testing.T) {
	arguments, ended := os.Args, exit
	defer func() { os.Args, exit = arguments, ended }()
	code := -1
	exit = func(status int) { code = status }
	for args, want := range map[string][]string{"version": {"version"}, "refused": {"--api-key=x", "ping"}} {
		os.Args = append([]string{"snaphop-maps"}, want...)
		main()
		if wantCode := map[string]int{"version": 0, "refused": 2}[args]; code != wantCode {
			t.Fatalf("snaphop-maps %v exited %d, want %d", want, code, wantCode)
		}
	}
}
