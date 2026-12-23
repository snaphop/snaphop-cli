package cli

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/snaphop/snaphop-cli/internal/credentials"
)

// fakeKeychain is the command line of a system keychain, secret-tool's or macOS's security, as a
// programRunner: it keeps secrets by account, and records every program's arguments.
type fakeKeychain struct {
	mu      sync.Mutex
	secrets map[string]string
	argv    [][]string
	stdin   []string
	// fail fails the named action: store, lookup or clear.
	fail string
	// lie makes lookup give back something other than what was stored.
	lie bool
	// fold matches names without regard to case, as the Windows Credential Manager may.
	fold bool
}

func newFakeKeychain() *fakeKeychain { return &fakeKeychain{secrets: map[string]string{}} }

func (k *fakeKeychain) run(_ context.Context, argv []string, stdin []byte, _ int) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.argv = append(k.argv, argv)
	k.stdin = append(k.stdin, string(stdin))
	action, account, secret := "", "", string(stdin)
	switch {
	case slices.Equal(argv, []string{macSecurity, "-i"}):
		// One line, every word in double quotes.
		words := strings.Split(strings.Trim(strings.TrimSuffix(string(stdin), "\n"), `"`), `" "`)
		action, account, secret = "store", words[slices.Index(words, "-a")+1], words[slices.Index(words, "-w")+1]
	case argv[0] == macSecurity:
		action = map[string]string{"find-generic-password": "lookup", "delete-generic-password": "clear"}[argv[1]]
		account = argv[slices.Index(argv, "-a")+1]
	default:
		action, account = argv[1], argv[len(argv)-1]
	}
	if action == k.fail {
		return nil, errors.New(action + " failed")
	}
	if k.fold {
		account = strings.ToLower(account)
	}
	switch action {
	case "store":
		k.secrets[account] = secret
	case "lookup":
		if k.lie {
			return []byte(otherToken + "\n"), nil
		}
		held, ok := k.secrets[account]
		if !ok {
			return nil, errors.New("no such item")
		}
		return []byte(held + "\n"), nil
	case "clear":
		delete(k.secrets, account)
	}
	return nil, nil
}

// noSecretInArguments fails a test whose programs were given a secret among their arguments.
func (k *fakeKeychain) noSecretInArguments(t *testing.T, secrets ...string) {
	t.Helper()
	for _, argv := range k.argv {
		for _, word := range argv {
			for _, secret := range secrets {
				if strings.Contains(word, secret) {
					t.Errorf("a program was given a secret among its arguments: %q", argv)
				}
			}
		}
	}
}

// keychainHarness is a harness whose system has the keychain of goos, as fake.
func keychainHarness(t *testing.T, system string, plane *service) (*harness, *fakeKeychain) {
	t.Helper()
	h := newHarness(t, nil).plane(plane)
	chain := newFakeKeychain()
	h.goos, h.program = system, chain.run
	h.lookPath = func(name string) (string, error) { return "/usr/bin/" + filepath.Base(name), nil }
	return h, chain
}

func controlPlane(t *testing.T, revoke func(r request) answer) *service {
	t.Helper()
	return newServiceAt(t, "", func(r request) answer {
		if r.Method == http.MethodDelete {
			return revoke(r)
		}
		return tool(map[string]any{"ok": true})
	})
}

func revoked(request) answer { return answer{status: http.StatusNoContent} }

// TestATokenIsKeptInTheKeychainAndNeverAnArgument is Stack ADR 0022, decision 5, and ADR 0016 here: on
// macOS and on the Secret Service, the token goes in the keychain by standard input, is read back to
// check, is sent from there, and is removed on logout. No program is ever given it as an argument.
func TestATokenIsKeptInTheKeychainAndNeverAnArgument(t *testing.T) {
	t.Parallel()
	for system, storage := range map[string]string{"darwin": "macos-keychain", "linux": "secret-service", "freebsd": "secret-service"} {
		t.Run(system, func(t *testing.T) {
			t.Parallel()
			s := controlPlane(t, revoked)
			h, chain := keychainHarness(t, system, s)
			h.stdin = strings.NewReader(controlPlaneToken + "\n")
			o := h.run("auth", "login", "--with-token", "--workspace", "ws_1")
			if out := o.success(t); out["storage"] != storage || out["workspace"] != "ws_1" || out["mcpUrl"] != s.server.URL || len(o.warnings(t)) != 0 {
				t.Fatalf("login %s, stderr %s", o.stdout, o.stderr)
			}
			path, _ := credentials.DefaultPath(h.config)
			if data, _ := os.ReadFile(path); strings.Contains(string(data), controlPlaneToken) || !strings.Contains(string(data), storage) {
				t.Fatalf("the file holds %s", data)
			}
			h.maps("list-maps").success(t)
			if r := s.received()[0]; r.Auth != "Bearer "+controlPlaneToken {
				t.Fatalf("sent %q", r.Auth)
			}
			if out := h.run("auth", "status").success(t); out["source"] != "kept" || out["storage"] != storage || out["workspace"] != "ws_1" {
				t.Fatalf("status %v", out)
			}
			if out := h.run("auth", "logout").success(t); out["revoked"] != true || out["forgotten"] != true {
				t.Fatalf("logout %v", out)
			}
			if r := s.received()[1]; r.Method != http.MethodDelete || r.Path != "/v1/token" || r.Auth != "Bearer "+controlPlaneToken {
				t.Fatalf("revoke %+v", r)
			}
			if len(chain.secrets) != 0 {
				t.Fatalf("the keychain still holds %v", chain.secrets)
			}
			chain.noSecretInArguments(t, controlPlaneToken, "Qw7-Qw7")
			if !slices.Contains(chain.stdin, controlPlaneToken) && system != "darwin" {
				t.Fatalf("the secret did not go by standard input: %q", chain.stdin)
			}
		})
	}
}

// TestAKeychainThatFailsLeavesTheFile: a keychain that cannot store, or that gives back another
// secret, leaves the token in the 0600 file, with a warning saying why.
func TestAKeychainThatFailsLeavesTheFile(t *testing.T) {
	t.Parallel()
	for _, setup := range []func(*fakeKeychain){
		func(k *fakeKeychain) { k.fail = "store" },
		func(k *fakeKeychain) { k.fail = "lookup" },
		func(k *fakeKeychain) { k.lie = true },
	} {
		s := controlPlane(t, revoked)
		h, chain := keychainHarness(t, "linux", s)
		setup(chain)
		h.stdin = strings.NewReader(controlPlaneToken)
		o := h.run("auth", "login", "--with-token", "--workspace", "ws_1")
		if out := o.success(t); out["storage"] != "file" || strings.Join(o.warnings(t), " ") != "CREDENTIALS_IN_FILE" ||
			!strings.Contains(o.stderr, "secret-service did not keep it") {
			t.Fatalf("login %s, stderr %s", o.stdout, o.stderr)
		}
		// No copy is left in the keychain, where auth logout would not look for it.
		if len(chain.secrets) != 0 {
			t.Fatalf("the keychain still holds %v", chain.secrets)
		}
		chain.fail, chain.lie = "", false
		h.maps("list-maps").success(t)
		if r := s.only(); r.Auth != "Bearer "+controlPlaneToken {
			t.Fatalf("sent %q", r.Auth)
		}
	}
}

// TestASecondLoginRevokesTheTokenItReplaces: signing in again for the same workspace and control plane
// revokes the token kept before, through its own API, unless it is the same token. A revocation that
// fails, or a kept token that cannot be read, still keeps the new one, with a warning.
func TestASecondLoginRevokesTheTokenItReplaces(t *testing.T) {
	t.Parallel()
	login := func(h *harness, token string) outcome {
		h.stdin = strings.NewReader(token)
		return h.run("auth", "login", "--with-token", "--workspace", "ws_1")
	}
	deletes := func(s *service) []string {
		var auths []string
		for _, r := range s.received() {
			if r.Method == http.MethodDelete && r.Path == "/v1/token" {
				auths = append(auths, r.Auth)
			}
		}
		return auths
	}
	t.Run("revoked", func(t *testing.T) {
		t.Parallel()
		s := controlPlane(t, revoked)
		h := newHarness(t, nil).plane(s)
		login(h, controlPlaneToken).success(t)
		if o := login(h, otherToken); slices.Contains(o.warnings(t), "PREVIOUS_TOKEN_NOT_REVOKED") || o.success(t)["storage"] != "file" {
			t.Fatalf("second login: %s %s", o.stdout, o.stderr)
		}
		if got := deletes(s); !slices.Equal(got, []string{"Bearer " + controlPlaneToken}) {
			t.Fatalf("revoked %q", got)
		}
		// The same token again is not revoked: it is the one now kept.
		login(h, otherToken).success(t)
		if got := deletes(s); len(got) != 1 {
			t.Fatalf("revoked %q", got)
		}
	})
	t.Run("not revoked", func(t *testing.T) {
		t.Parallel()
		s := controlPlane(t, func(request) answer { return answer{status: http.StatusBadGateway} })
		h := newHarness(t, nil).plane(s)
		login(h, controlPlaneToken).success(t)
		o := login(h, otherToken)
		if o.success(t)["active"] != true || !slices.Contains(o.warnings(t), "PREVIOUS_TOKEN_NOT_REVOKED") || !strings.Contains(o.stderr, "answered 502") ||
			strings.Contains(o.stderr, "Qw7-Qw7") {
			t.Fatalf("second login: %s %s", o.stdout, o.stderr)
		}
		h.maps("list-maps").success(t)
		if r := s.received()[len(s.received())-1]; r.Auth != "Bearer "+otherToken {
			t.Fatalf("sent %q", r.Auth)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		t.Parallel()
		s := controlPlane(t, revoked)
		h, _ := keychainHarness(t, "linux", s)
		login(h, controlPlaneToken).success(t)
		h.lookPath = func(name string) (string, error) { return "", errors.New(name + " not found") }
		o := login(h, otherToken)
		if o.success(t)["storage"] != "file" || strings.Join(o.warnings(t), " ") != "PREVIOUS_TOKEN_NOT_REVOKED CREDENTIALS_IN_FILE" || len(deletes(s)) != 0 {
			t.Fatalf("second login: %s %s", o.stdout, o.stderr)
		}
	})
}

// TestAKeychainItemIsOnlyItsOwnAPIs: two kept tokens for one workspace on one MCP host, with different
// APIs, have items of their own. Logging in again against another API never reads, sends or revokes the
// token kept for the real one there.
func TestAKeychainItemIsOnlyItsOwnAPIs(t *testing.T) {
	t.Parallel()
	t1 := "sh_T1aaaaaa_" + strings.Repeat("1", 43)
	t2 := "sh_T2aaaaaa_" + strings.Repeat("2", 43)
	t3 := "sh_T3aaaaaa_" + strings.Repeat("3", 43)
	real := controlPlane(t, revoked)
	evil := controlPlane(t, revoked)
	h, chain := keychainHarness(t, "linux", real)
	login := func(api, token string) {
		t.Helper()
		h.vars["SNAPHOP_API_URL"] = api
		h.stdin = strings.NewReader(token)
		if o := h.run("auth", "login", "--with-token", "--workspace", "ws_1"); o.success(t)["storage"] != "secret-service" || len(o.warnings(t)) != 0 {
			t.Fatalf("login: %s %s", o.stdout, o.stderr)
		}
	}
	login(evil.server.URL, t2)
	login(real.server.URL, t1)
	login(evil.server.URL, t3)
	if len(chain.secrets) != 2 {
		t.Fatalf("the keychain holds %v", chain.secrets)
	}
	h.run("auth", "logout", "--workspace", "ws_1").success(t)
	h.vars["SNAPHOP_API_URL"] = real.server.URL
	h.run("auth", "logout", "--workspace", "ws_1").success(t)
	var sentToEvil, sentToReal []string
	for _, r := range evil.received() {
		sentToEvil = append(sentToEvil, r.Auth)
	}
	for _, r := range real.received() {
		if r.Method == http.MethodDelete {
			sentToReal = append(sentToReal, r.Auth)
		}
	}
	if slices.Contains(sentToEvil, "Bearer "+t1) || !slices.Equal(sentToEvil, []string{"Bearer " + t2, "Bearer " + t3}) ||
		!slices.Equal(sentToReal, []string{"Bearer " + t1}) || len(chain.secrets) != 0 {
		t.Fatalf("the other API got %q, the real one %q; the keychain holds %v", sentToEvil, sentToReal, chain.secrets)
	}
}

// TestWorkspacesThatDifferInCaseHaveItemsOfTheirOwn, in a keychain that matches names without regard to
// case: ws_Ab and ws_ab never share an item, and neither is ever sent the other's token.
func TestWorkspacesThatDifferInCaseHaveItemsOfTheirOwn(t *testing.T) {
	t.Parallel()
	s := controlPlane(t, revoked)
	h, chain := keychainHarness(t, "linux", s)
	chain.fold = true
	tokens := map[string]string{"ws_Ab": controlPlaneToken, "ws_ab": otherToken}
	for _, workspace := range []string{"ws_Ab", "ws_ab"} {
		h.stdin = strings.NewReader(tokens[workspace])
		if o := h.run("auth", "login", "--with-token", "--workspace", workspace); o.success(t)["storage"] != "secret-service" || len(o.warnings(t)) != 0 {
			t.Fatalf("login %s: %s", workspace, o.stderr)
		}
	}
	if len(chain.secrets) != 2 {
		t.Fatalf("the keychain holds %v", chain.secrets)
	}
	for _, workspace := range []string{"ws_Ab", "ws_ab", "ws_Ab"} {
		h.maps("list-maps", "--workspace", workspace).success(t)
		if r := s.received()[len(s.received())-1]; r.Auth != "Bearer "+tokens[workspace] {
			t.Fatalf("%s sent %q", workspace, r.Auth)
		}
	}
}

// TestAnItemNamedTheOldWayIsNeverRead: an item named WORKSPACE@MCP-URL, as builds before items were
// named for their API too, is not read: the token is refused unsent, and nothing is revoked with it.
func TestAnItemNamedTheOldWayIsNeverRead(t *testing.T) {
	t.Parallel()
	s := controlPlane(t, revoked)
	h, chain := keychainHarness(t, "linux", s)
	keep(t, h, credentials.Token{Workspace: "ws_1", MCPURL: s.server.URL, APIURL: s.server.URL, Storage: "secret-service"}, true)
	// Both earlier namings: WORKSPACE@MCP-URL, and the same with its API but without the digest.
	chain.secrets["ws_1@"+s.server.URL] = controlPlaneToken
	chain.secrets["ws_1@"+s.server.URL+" api="+s.server.URL] = controlPlaneToken
	if p := h.maps("list-maps").failure(t, exitFailure, "KEPT_TOKEN_UNREADABLE"); !strings.Contains(p.Hint, `'ws_1@`+s.server.URL+`'`) ||
		!strings.Contains(p.Hint, `secret-tool clear service snaphop-cli account 'ws_1@`+s.server.URL+` api=`+s.server.URL+`'`) {
		t.Fatalf("hint %q", p.Hint)
	}
	h.stdin = strings.NewReader(otherToken)
	if o := h.run("auth", "login", "--with-token", "--workspace", "ws_1"); strings.Join(o.warnings(t), " ") != "PREVIOUS_TOKEN_NOT_REVOKED" {
		t.Fatalf("login: %s %s", o.stdout, o.stderr)
	}
	for _, r := range s.received() {
		if r.Auth == "Bearer "+controlPlaneToken {
			t.Fatalf("the old item's token was sent: %+v", r)
		}
	}
}

// TestAKeychainCopyThatStaysIsReported: a keychain item that cannot be removed, on logout or after a
// read-back that failed, is a KEYCHAIN_COPY_NOT_REMOVED warning.
func TestAKeychainCopyThatStaysIsReported(t *testing.T) {
	t.Parallel()
	s := controlPlane(t, revoked)
	h, chain := keychainHarness(t, "linux", s)
	h.stdin = strings.NewReader(controlPlaneToken)
	h.run("auth", "login", "--with-token", "--workspace", "ws_1").success(t)
	chain.fail = "clear"
	o := h.run("auth", "logout")
	if out := o.success(t); out["revoked"] != true || strings.Join(o.warnings(t), " ") != "KEYCHAIN_COPY_NOT_REMOVED" || strings.Contains(o.stderr, "Qw7-Qw7") {
		t.Fatalf("logout: %s %s", o.stdout, o.stderr)
	}
	chain.lie = true
	h.stdin = strings.NewReader(controlPlaneToken)
	o = h.run("auth", "login", "--with-token", "--workspace", "ws_2")
	if out := o.success(t); out["storage"] != "file" || strings.Join(o.warnings(t), " ") != "KEYCHAIN_COPY_NOT_REMOVED CREDENTIALS_IN_FILE" {
		t.Fatalf("login: %s %s", o.stdout, o.stderr)
	}
	// A token kept in the keychain but not recorded in the file is revoked, and its item removed, or, where
	// it cannot be, said to stay.
	chain.lie = false
	path, _ := credentials.DefaultPath(h.config)
	unlockable(t, path)
	for _, fail := range []string{"", "clear"} {
		chain.fail = fail
		before := len(s.received())
		h.stdin = strings.NewReader(otherToken)
		o = h.run("auth", "login", "--with-token", "--workspace", "ws_3")
		p := o.failure(t, exitNotKept, "TOKEN_NOT_KEPT")
		item := account(credentials.Token{Workspace: "ws_3", MCPURL: s.server.URL, APIURL: s.server.URL})
		_, stays := chain.secrets[item]
		want := map[string]string{"": "", "clear": "KEYCHAIN_COPY_NOT_REMOVED"}[fail]
		if p.Revoked == nil || !*p.Revoked || strings.Join(o.warnings(t), " ") != want || stays != (fail == "clear") ||
			strings.Contains(o.stdout+o.stderr, otherToken) || strings.Contains(o.stdout+o.stderr, "aB3-aB3") {
			t.Fatalf("fail %q: item stays %v; %s", fail, stays, o.stderr)
		}
		if r := s.received()[before:]; len(r) != 1 || r[0].Method != http.MethodDelete || r[0].Auth != "Bearer "+otherToken {
			t.Fatalf("fail %q: requests %+v", fail, r)
		}
	}
}

// TestALineTooLongForSecurityIsRefused: a name that would make security -i's line longer than it reads
// whole keeps the token in the file instead, saying why, and never runs security with it.
func TestALineTooLongForSecurityIsRefused(t *testing.T) {
	t.Parallel()
	s := controlPlane(t, revoked)
	h, chain := keychainHarness(t, "darwin", s)
	h.vars["SNAPHOP_MCP_URL"] = s.server.URL + "/" + strings.Repeat("p", 4000)
	h.stdin = strings.NewReader(controlPlaneToken)
	o := h.run("auth", "login", "--with-token", "--workspace", "ws_1")
	if out := o.success(t); out["storage"] != "file" || !strings.Contains(o.stderr, "longer than the 4000 bytes") || slices.ContainsFunc(chain.argv, func(argv []string) bool {
		return slices.Equal(argv, []string{macSecurity, "-i"})
	}) {
		t.Fatalf("login %s %s", o.stdout, o.stderr)
	}
}

func TestShellQuote(t *testing.T) {
	t.Parallel()
	if got := shellQuote("a b'c"); got != `'a b'\''c'` {
		t.Fatalf("%s", got)
	}
}

// TestTheFileIsTheFallback where no keychain can be reached, as on a server without a session bus.
func TestTheFileIsTheFallback(t *testing.T) {
	t.Parallel()
	cases := map[string]func(h *harness){
		"no secret-tool": func(*harness) {},
		"no security":    func(h *harness) { h.goos = "darwin" },
		"the Windows Credential Manager only in a build for Windows": func(h *harness) {
			h.goos = "windows"
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := controlPlane(t, revoked)
			h := newHarness(t, nil).plane(s)
			setup(h)
			h.stdin = strings.NewReader(controlPlaneToken + "\r\n")
			o := h.run("auth", "login", "--with-token", "--workspace", "ws_1")
			if h.goos == "windows" && runtime.GOOS == "windows" {
				// A build for Windows reaches the real Credential Manager instead.
				if out := o.success(t); out["storage"] != "windows-credential-manager" {
					t.Fatalf("login %s, stderr %s", o.stdout, o.stderr)
				}
				h.run("auth", "logout").success(t)
				return
			}
			if out := o.success(t); out["storage"] != "file" || strings.Join(o.warnings(t), " ") != "CREDENTIALS_IN_FILE" {
				t.Fatalf("login %s, stderr %s", o.stdout, o.stderr)
			}
			path, _ := credentials.DefaultPath(h.config)
			if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
				t.Fatalf("file %v, %v", info, err)
			}
			h.run("auth", "logout").success(t)
		})
	}
}

// TestAKeptTokenThatCannotBeReadSendsNothing: one in a keychain this system cannot reach, or one whose
// keychain gives back what is not a token.
func TestAKeptTokenThatCannotBeReadSendsNothing(t *testing.T) {
	t.Parallel()
	s := controlPlane(t, revoked)
	h, chain := keychainHarness(t, "linux", s)
	keep(t, h, credentials.Token{Workspace: "ws_1", MCPURL: s.server.URL, APIURL: s.server.URL, Storage: "macos-keychain"}, true)
	// The hint about items named the old way is only for a keychain that was reached and had no item.
	if p := h.maps("list-maps").failure(t, exitFailure, "KEPT_TOKEN_UNREADABLE"); strings.Contains(p.Hint, "earlier build") {
		t.Fatalf("hint %q", p.Hint)
	}
	ws2 := credentials.Token{Workspace: "ws_2", MCPURL: s.server.URL, APIURL: s.server.URL, Storage: "secret-service"}
	keep(t, h, ws2, false)
	chain.secrets[account(ws2)] = "garbage"
	if p := h.maps("list-maps", "--workspace", "ws_2").failure(t, exitFailure, "KEPT_TOKEN_UNREADABLE"); !strings.Contains(p.Message, "not a token") ||
		strings.Contains(p.Hint, "earlier build") {
		t.Fatalf("error %+v", p)
	}
	// Logout still forgets it, and says it was not revoked, and that its item, out of reach, stays.
	o := h.run("auth", "logout")
	p := o.failure(t, exitFailure, "TOKEN_NOT_REVOKED")
	if p.Revoked == nil || *p.Revoked || strings.Join(o.warnings(t), " ") != "KEYCHAIN_COPY_NOT_REMOVED" || !strings.Contains(o.stderr, "may still be live") ||
		!strings.Contains(o.stderr, `ws_1@`+s.server.URL+` api=`) {
		t.Fatalf("logout: %s", o.stderr)
	}
	if out := h.run("workspace", "list").success(t); len(out["workspaces"].([]any)) != 1 || out["active"] != nil {
		t.Fatalf("list %v", out)
	}
	if len(s.received()) != 0 {
		t.Fatalf("sent %+v", s.received())
	}
}

func TestLoginRefusals(t *testing.T) {
	t.Parallel()
	s := controlPlane(t, revoked)
	cases := []struct {
		name  string
		args  []string
		stdin string
		vars  map[string]string
		exit  int
		code  string
	}{
		{"no browser sign-in yet", []string{"auth", "login"}, "", nil, exitUsage, "BROWSER_SIGN_IN_UNAVAILABLE"},
		{"no workspace", []string{"auth", "login", "--with-token"}, controlPlaneToken, nil, exitUsage, "INVALID_WORKSPACE"},
		{"not a workspace", []string{"auth", "login", "--with-token", "--workspace", "w1"}, controlPlaneToken, nil, exitUsage, "INVALID_WORKSPACE"},
		{"not a token", []string{"auth", "login", "--with-token", "--workspace", "ws_1"}, "hello", nil, exitUsage, "INVALID_TOKEN"},
		{"two tokens", []string{"auth", "login", "--with-token", "--workspace", "ws_1"}, controlPlaneToken + "\n" + otherToken, nil, exitUsage, "INVALID_TOKEN"},
		{"too much", []string{"auth", "login", "--with-token", "--workspace", "ws_1"}, strings.Repeat("x", 5000), nil, exitUsage, "INVALID_TOKEN"},
		{"no API for another plane", []string{"auth", "login", "--with-token", "--workspace", "ws_1"}, controlPlaneToken,
			map[string]string{"SNAPHOP_API_URL": ""}, exitUsage, "API_URL_REQUIRED"},
		{"a bad plane", []string{"auth", "login", "--with-token", "--workspace", "ws_1"}, controlPlaneToken,
			map[string]string{"SNAPHOP_MCP_URL": "ftp://x"}, exitUsage, "INVALID_URL"},
		{"no action", []string{"auth"}, "", nil, exitUsage, "UNKNOWN_ACTION"},
		{"another action", []string{"auth", "refresh"}, "", nil, exitUsage, "UNKNOWN_ACTION"},
		{"status of a bad plane", []string{"auth", "status"}, "", map[string]string{"SNAPHOP_MCP_URL": "ftp://x"}, exitUsage, "INVALID_URL"},
		{"logout of a bad plane", []string{"auth", "logout"}, "", map[string]string{"SNAPHOP_MCP_URL": "ftp://x"}, exitUsage, "INVALID_URL"},
		{"logout of nothing", []string{"auth", "logout"}, "", nil, exitUsage, "NOT_SIGNED_IN"},
		{"logout of a bad workspace", []string{"auth", "logout", "--workspace", "x"}, "", nil, exitUsage, "INVALID_WORKSPACE"},
		{"status of a bad workspace", []string{"auth", "status", "--workspace", "x"}, "", nil, exitUsage, "INVALID_WORKSPACE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, nil).plane(s)
			for name, value := range tc.vars {
				h.vars[name] = value
			}
			h.stdin = strings.NewReader(tc.stdin)
			o := h.run(tc.args...)
			p := o.failure(t, tc.exit, tc.code)
			if p.Hint == "" || strings.Contains(o.stderr, controlPlaneToken) {
				t.Fatalf("error %+v", p)
			}
		})
	}
	h := newHarness(t, nil).plane(s)
	h.stdin = failingReader{}
	h.run("auth", "login", "--with-token", "--workspace", "ws_1").failure(t, exitFailure, "INPUT_UNREADABLE")
	if len(s.received()) != 0 {
		t.Fatalf("sent %+v", s.received())
	}
}

// TestATokenThatCannotBeKeptIsRevoked is Stack ADR 0022, decision 8: exit 6, and error.revoked says
// whether it can still do anything.
func TestATokenThatCannotBeKeptIsRevoked(t *testing.T) {
	t.Parallel()
	for _, answered := range []int{http.StatusNoContent, http.StatusUnauthorized, http.StatusInternalServerError} {
		s := controlPlane(t, func(request) answer { return answer{status: answered} })
		h, chain := keychainHarness(t, "linux", s)
		// The file cannot be written: its directory is a file.
		h.config = func() (string, error) { return h.file("config", ""), nil }
		h.stdin = strings.NewReader(controlPlaneToken)
		p := h.run("auth", "login", "--with-token", "--workspace", "ws_1").failure(t, exitNotKept, "TOKEN_NOT_KEPT")
		wantRevoked := answered != http.StatusInternalServerError
		if p.Revoked == nil || *p.Revoked != wantRevoked || !strings.Contains(p.Hint, map[bool]string{true: "was revoked", false: "could not be revoked"}[wantRevoked]) {
			t.Fatalf("error %+v", p)
		}
		if r := s.only(); r.Method != http.MethodDelete || r.Auth != "Bearer "+controlPlaneToken {
			t.Fatalf("revoke %+v", r)
		}
		if len(chain.secrets) != 0 {
			t.Fatalf("the keychain keeps %v", chain.secrets)
		}
	}
	// The file fallback too, and a control plane that cannot be reached.
	h := newHarness(t, nil)
	h.vars["SNAPHOP_MCP_URL"], h.vars["SNAPHOP_API_URL"] = "http://127.0.0.1:1", "http://127.0.0.1:1"
	h.config = func() (string, error) { return "", errors.New("no configuration directory") }
	h.stdin = strings.NewReader(controlPlaneToken)
	if p := h.run("auth", "login", "--with-token", "--workspace", "ws_1").failure(t, exitNotKept, "TOKEN_NOT_KEPT"); *p.Revoked {
		t.Fatalf("error %+v", p)
	}
}

func TestLogoutThatCannotRevoke(t *testing.T) {
	t.Parallel()
	s := controlPlane(t, func(request) answer { return answer{status: http.StatusBadGateway} })
	h := newHarness(t, nil).plane(s)
	keep(t, h, credentials.Token{Workspace: "ws_1", MCPURL: s.server.URL, APIURL: s.server.URL, Secret: controlPlaneToken}, true)
	p := h.run("auth", "logout").failure(t, exitTransport, "TOKEN_NOT_REVOKED")
	if !strings.Contains(p.Message, "502") || !strings.Contains(p.Hint, DashboardURL) {
		t.Fatalf("error %+v", p)
	}
	// Forgotten anyway.
	h.run("auth", "logout").failure(t, exitUsage, "NOT_SIGNED_IN")
	// A token kept for a plane whose API is not named now is forgotten unrevoked, and nothing goes to the
	// default API.
	h.vars["SNAPHOP_API_URL"] = ""
	path, _ := credentials.DefaultPath(h.config)
	store := credentials.Store{Path: path}
	_ = store.Update(func(state *credentials.State) error {
		state.Tokens = []credentials.Token{{Workspace: "ws_1", MCPURL: s.server.URL, APIURL: "", Storage: "file", Secret: controlPlaneToken}}
		state.Active = "ws_1"
		return nil
	})
	o := h.run("auth", "logout")
	o.failure(t, exitUsage, "TOKEN_NOT_REVOKED")
	if strings.Join(o.warnings(t), " ") != "API_URL_NOT_SET" {
		t.Fatalf("stderr %s", o.stderr)
	}
	// A file that cannot be written after revoking says so.
	keep(t, h, credentials.Token{Workspace: "ws_1", MCPURL: s.server.URL, APIURL: "", Secret: controlPlaneToken}, true)
	unlockable(t, path)
	h.run("auth", "logout").failure(t, exitFailure, "CREDENTIALS_UNWRITABLE")
}

// unlockable makes the credentials file's lock a directory, on every system: the file can still be
// read, without the lock, but no longer written.
func unlockable(t *testing.T, path string) {
	t.Helper()
	_ = os.Remove(path + ".lock")
	if err := os.Mkdir(path+".lock", 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path + ".lock") })
}

// TestAuthStatusNeverShowsTheToken, and says where it would come from.
func TestAuthStatusNeverShowsTheToken(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	out := h.run("auth", "status").success(t)
	if out["source"] != "none" || out["mcpUrl"] != DefaultMCPURL || out["apiUrl"] != DefaultAPIURL || out["introspection"] != false {
		t.Fatalf("status %v", out)
	}
	h.vars["SNAPHOP_MCP_URL"] = "http://localhost:8080"
	o := h.run("auth", "status")
	if out := o.success(t); out["apiUrl"] != nil || strings.Join(o.warnings(t), " ") != "API_URL_NOT_SET" {
		t.Fatalf("status %s %s", o.stdout, o.stderr)
	}
	h.vars["SNAPHOP_TOKEN_COMMAND"] = `["never-run"]`
	if out := h.run("auth", "status").success(t); out["source"] != "tokenCommand" {
		t.Fatalf("status %v", out)
	}
}

func TestWorkspaces(t *testing.T) {
	t.Parallel()
	s := controlPlane(t, revoked)
	h := newHarness(t, nil).plane(s)
	if out := h.run("workspace", "list").success(t); out["active"] != nil || len(out["workspaces"].([]any)) != 0 {
		t.Fatalf("list %v", out)
	}
	for _, workspace := range []string{"ws_1", "ws_2"} {
		h.stdin = strings.NewReader(controlPlaneToken)
		h.run("auth", "login", "--with-token", "--workspace", workspace).success(t)
	}
	// Logging in again replaces the token, not adds one.
	h.stdin = strings.NewReader(otherToken)
	h.run("auth", "login", "--with-token", "--workspace", "ws_1").success(t)
	out := h.run("workspace", "list").success(t)
	if out["active"] != "ws_1" || len(out["workspaces"].([]any)) != 2 || strings.Contains(h.run("workspace", "list").stdout, "sh_") {
		t.Fatalf("list %v", out)
	}
	h.maps("list-maps").success(t)
	last := func() request { r := s.received(); return r[len(r)-1] }
	if r := last(); r.Auth != "Bearer "+otherToken {
		t.Fatalf("sent %q", r.Auth)
	}
	if out := h.run("workspace", "use", "ws_2").success(t); out["active"] != "ws_2" {
		t.Fatalf("use %v", out)
	}
	h.maps("list-maps").success(t)
	if r := last(); r.Auth != "Bearer "+controlPlaneToken {
		t.Fatalf("sent %q", r.Auth)
	}
	h.run("workspace", "use", "ws_3").failure(t, exitUsage, "NOT_SIGNED_IN")
	h.run("workspace").failure(t, exitUsage, "UNKNOWN_ACTION")
	h.run("workspace", "use").failure(t, exitUsage, "UNEXPECTED_ARGUMENT")
	h.run("workspace", "list", "ws_1").failure(t, exitUsage, "UNEXPECTED_ARGUMENT")
	h.run("workspace", "use", "ws_1", "ws_2").failure(t, exitUsage, "UNEXPECTED_ARGUMENT")
	// A file that cannot be read, or written, says so.
	path, _ := credentials.DefaultPath(h.config)
	unlockable(t, path)
	h.run("workspace", "use", "ws_1").failure(t, exitFailure, "CREDENTIALS_UNWRITABLE")
	_ = os.Remove(path + ".lock")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.run("workspace", "list").failure(t, exitFailure, "CREDENTIALS_UNREADABLE")
	h.maps("list-maps").failure(t, exitFailure, "CREDENTIALS_UNREADABLE")
}

// TestAnExposedFileIsMadePrivate, and the run says so.
func TestAnExposedFileIsMadePrivate(t *testing.T) {
	t.Parallel()
	h := newHarness(t, nil)
	// Windows keeps who may read a file in its ACL, and never calls a file exposed by its mode, so the
	// rule is given here: the run's own warning is the same on every system.
	h.exposed = func(mode fs.FileMode) bool { return mode.Perm()&0o077 != 0 }
	keep(t, h, credentials.Token{Workspace: "ws_1", MCPURL: DefaultMCPURL, APIURL: DefaultAPIURL, Secret: controlPlaneToken}, true)
	path, _ := credentials.DefaultPath(h.config)
	_ = os.Chmod(path, 0o644)
	o := h.run("workspace", "list")
	if o.success(t); strings.Join(o.warnings(t), " ") != "CREDENTIALS_FILE_EXPOSED" {
		t.Fatalf("stderr %s", o.stderr)
	}
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
}

// TestTheTokenCommand is Stack ADR 0022, decision 5: a JSON array, run with no shell, with a timeout and a
// cap on what it prints, which must print one token, and whose standard error is never echoed.
func TestTheTokenCommand(t *testing.T) {
	t.Parallel()
	exited := func() error {
		return exec.Command(os.Args[0], helperProgram, "exit3").Run()
	}
	cases := []struct {
		name    string
		raw     string
		printed string
		err     func() error
		slow    bool
		exit    int
		code    string
		says    string
	}{
		{"one token", `["printer", "token", "--grant", "agr_1"]`, controlPlaneToken + "\n", nil, false, exitOK, "", ""},
		{"not an array", `printer token`, "", nil, false, exitUsage, "INVALID_TOKEN_COMMAND", "JSON array"},
		{"an empty array", `[]`, "", nil, false, exitUsage, "INVALID_TOKEN_COMMAND", "JSON array"},
		{"an empty program", `[""]`, "", nil, false, exitUsage, "INVALID_TOKEN_COMMAND", "JSON array"},
		{"a string", `"printer"`, "", nil, false, exitUsage, "INVALID_TOKEN_COMMAND", "JSON array"},
		{"not a token", `["printer"]`, "hello there", nil, false, exitFailure, "TOKEN_COMMAND_FAILED", "other than one SnapHop API token"},
		{"two tokens", `["printer"]`, controlPlaneToken + "\n" + otherToken + "\n", nil, false, exitFailure, "TOKEN_COMMAND_FAILED", "other than one"},
		{"too much", `["printer"]`, "", func() error { return errOutputTooLarge }, false, exitFailure, "TOKEN_COMMAND_FAILED", "more than 4 KiB"},
		{"an exit status", `["printer"]`, "", exited, false, exitFailure, "TOKEN_COMMAND_FAILED", "status 3"},
		{"not found", `["printer"]`, "", func() error { return exec.ErrNotFound }, false, exitFailure, "TOKEN_COMMAND_FAILED", "could not be run"},
		{"too slow", `["printer"]`, "", nil, true, exitFailure, "TOKEN_COMMAND_FAILED", "did not finish within 50ms"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, h := mapsHarness(t, func(request) answer { return tool(map[string]any{"ok": true}) })
			delete(h.vars, "SNAPHOP_TOKEN")
			h.vars["SNAPHOP_TOKEN_COMMAND"] = tc.raw
			h.timeout = 50 * time.Millisecond
			var given [][]string
			h.program = func(ctx context.Context, argv []string, stdin []byte, limit int) ([]byte, error) {
				given = append(given, argv)
				if limit != 4<<10 || len(stdin) != 0 {
					t.Errorf("limit %d, stdin %q", limit, stdin)
				}
				if tc.slow {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				if tc.err != nil {
					return nil, tc.err()
				}
				return []byte(tc.printed), nil
			}
			o := h.maps("list-maps")
			if tc.exit == exitOK {
				o.success(t)
				if r := s.only(); r.Auth != "Bearer "+controlPlaneToken || !slices.Equal(given[0], []string{"printer", "token", "--grant", "agr_1"}) {
					t.Fatalf("sent %q after running %q", r.Auth, given)
				}
				return
			}
			p := o.failure(t, tc.exit, tc.code)
			if !strings.Contains(p.Message, tc.says) || strings.Contains(o.stderr, "hello there") || strings.Contains(o.stderr, controlPlaneToken) {
				t.Fatalf("error %+v, stderr %s", p, o.stderr)
			}
			if tc.name == "an exit status" && (p.ExitStatus == nil || *p.ExitStatus != 3) {
				t.Fatalf("exitStatus %v", p.ExitStatus)
			}
			if len(s.received()) != 0 {
				t.Fatalf("sent %+v", s.received())
			}
		})
	}
	// It is run only for its own address: --url elsewhere runs nothing.
	_, h := mapsHarness(t, never(t))
	delete(h.vars, "SNAPHOP_TOKEN")
	h.vars["SNAPHOP_TOKEN_COMMAND"] = `["printer"]`
	h.maps("list-maps", "--url", "http://localhost:1").failure(t, exitUsage, "TOKEN_NOT_FOR_ADDRESS")
}

// TestAWorkspaceIsAnID: --workspace for a tool call is checked before anything is read.
func TestAWorkspaceIsAnID(t *testing.T) {
	t.Parallel()
	if !workspaceShape.MatchString("ws_01JQ") || workspaceShape.MatchString("ws_") || workspaceShape.MatchString("ws_a-b") {
		t.Fatal("workspaceShape")
	}
}
