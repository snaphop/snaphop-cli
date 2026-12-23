package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// The system keychains a kept token goes in (Stack ADR 0022, decision 5; ADR 0016 here). Each is
// reached within the standard library, without cgo, and no secret is ever a program's argument: on
// macOS `security -i` reads its command from standard input, on Linux and the BSDs `secret-tool store`
// reads the secret from standard input, and on Windows the Credential Manager is called directly.

// keychain is a system keychain.
type keychain interface {
	name() string
	store(ctx context.Context, account, secret string) error
	load(ctx context.Context, account string) (string, error)
	remove(ctx context.Context, account string) error
}

const (
	// keychainService and keychainLabel name a kept token's item; its account is its workspace, MCP
	// host and API.
	keychainService = "snaphop-cli"
	keychainLabel   = "SnapHop CLI token"
	// maxSecurityLine bounds a line given to security -i. Its interactive mode reads each line into a
	// static buffer of MAX_LINE_LEN, 4096 bytes in Apple's source (SecurityTool/macOS/security.c and
	// readline.c), stopping at 4095 without an error, and reads the rest as the next command. A line
	// longer than this is refused here, well short of that.
	maxSecurityLine = 4000
	// macSecurity is macOS's keychain command line, at its fixed path, never one PATH finds.
	macSecurity = "/usr/bin/security"
	// maxKeychainOutput bounds what a keychain's command line may print.
	maxKeychainOutput = 64 << 10
)

// keychain is this system's keychain, or none and why not.
func (inv *invocation) keychain() (keychain, string) {
	run := func(ctx context.Context, argv []string, stdin []byte) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, inv.env.programTimeout)
		defer cancel()
		return inv.env.program(ctx, argv, stdin, maxKeychainOutput)
	}
	switch inv.env.goos {
	case "darwin":
		if _, err := inv.env.lookPath(macSecurity); err != nil {
			return nil, macSecurity + " is not there"
		}
		return macKeychain{run: run}, ""
	case "windows":
		return windowsCredentials()
	}
	path, err := inv.env.lookPath("secret-tool")
	if err != nil {
		return nil, "secret-tool, the Secret Service's command line, is not installed"
	}
	return secretService{run: run, path: path}, ""
}

// macKeychain is the macOS keychain, through /usr/bin/security. An item it creates trusts security,
// so any program of the same user can read it through that tool: it is no stronger than the file
// against them, and keeps the token encrypted at rest and locked with the session.
type macKeychain struct {
	run func(ctx context.Context, argv []string, stdin []byte) ([]byte, error)
}

func (macKeychain) name() string { return "macos-keychain" }

func (k macKeychain) store(ctx context.Context, account, secret string) error {
	line, err := securityLine("add-generic-password", "-U", "-a", account, "-s", keychainService, "-l", keychainLabel, "-w", secret)
	if err == nil {
		_, err = k.run(ctx, []string{macSecurity, "-i"}, []byte(line))
	}
	return err
}

func (k macKeychain) load(ctx context.Context, account string) (string, error) {
	out, err := k.run(ctx, []string{macSecurity, "find-generic-password", "-a", account, "-s", keychainService, "-w"}, nil)
	return strings.TrimSuffix(string(out), "\n"), err
}

func (k macKeychain) remove(ctx context.Context, account string) error {
	_, err := k.run(ctx, []string{macSecurity, "delete-generic-password", "-a", account, "-s", keychainService}, nil)
	return err
}

// securityLine is one command for `security -i`, each word in double quotes. No word may hold a
// quote, a backslash or a line break, which would end or change it.
func securityLine(words ...string) (string, error) {
	quoted := make([]string, len(words))
	for i, word := range words {
		if strings.ContainsAny(word, "\"\\\r\n") {
			return "", errors.New("a word for security holds a quote, a backslash or a line break")
		}
		quoted[i] = `"` + word + `"`
	}
	line := strings.Join(quoted, " ") + "\n"
	if len(line) > maxSecurityLine {
		return "", fmt.Errorf("its command for security -i is longer than the %d bytes security reads as one line", maxSecurityLine)
	}
	return line, nil
}

// secretService is the freedesktop Secret Service, as GNOME Keyring and KWallet serve it, through
// secret-tool. It answers any program of the same user's session.
type secretService struct {
	run  func(ctx context.Context, argv []string, stdin []byte) ([]byte, error)
	path string
}

func (secretService) name() string { return "secret-service" }

func (k secretService) store(ctx context.Context, account, secret string) error {
	_, err := k.run(ctx, []string{k.path, "store", "--label=" + keychainLabel, "service", keychainService, "account", account}, []byte(secret))
	return err
}

func (k secretService) load(ctx context.Context, account string) (string, error) {
	out, err := k.run(ctx, []string{k.path, "lookup", "service", keychainService, "account", account}, nil)
	return strings.TrimSuffix(string(out), "\n"), err
}

func (k secretService) remove(ctx context.Context, account string) error {
	_, err := k.run(ctx, []string{k.path, "clear", "service", keychainService, "account", account}, nil)
	return err
}
