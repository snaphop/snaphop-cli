//go:build windows

package cli

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestTheWindowsCredentialManager keeps, reads and removes a throwaway item in this user's Credential
// Manager, as auth login and logout do, and checks each refusal. It runs on Windows alone, in CI.
func TestTheWindowsCredentialManager(t *testing.T) {
	chain, why := windowsCredentials()
	if chain == nil || why != "" || chain.name() != "windows-credential-manager" {
		t.Fatalf("keychain %v, %q", chain, why)
	}
	ctx := context.Background()
	account := "ws_test" + strconv.FormatInt(time.Now().UnixNano(), 36) + "@http://localhost:1"
	t.Cleanup(func() { _ = chain.remove(ctx, account) })
	if err := chain.store(ctx, account, controlPlaneToken); err != nil {
		t.Fatal(err)
	}
	if got, err := chain.load(ctx, account); err != nil || got != controlPlaneToken {
		t.Fatalf("load %q, %v", got, err)
	}
	if err := chain.remove(ctx, account); err != nil {
		t.Fatal(err)
	}
	if _, err := chain.load(ctx, account); err == nil {
		t.Fatal("a removed item was read")
	}
	if err := chain.remove(ctx, account); err == nil {
		t.Fatal("a removed item was removed again")
	}
	// A name past UserName's 513 characters is kept, since UserName is not set; one past TargetName's
	// 32767 is refused before Windows sees it.
	long := account + "/" + strings.Repeat("p", 1000)
	t.Cleanup(func() { _ = chain.remove(ctx, long) })
	if err := chain.store(ctx, long, controlPlaneToken); err != nil {
		t.Fatalf("a long name: %v", err)
	}
	if got, err := chain.load(ctx, long); err != nil || got != controlPlaneToken {
		t.Fatalf("load %q, %v", got, err)
	}
	if err := chain.store(ctx, account+"/"+strings.Repeat("p", credMaxGenericTargetName), controlPlaneToken); err == nil || !strings.Contains(err.Error(), "32767") {
		t.Fatalf("a name too long: %v", err)
	}
	// The Credential Manager keeps at most 2560 bytes.
	if err := chain.store(ctx, account, strings.Repeat("x", 4000)); err == nil {
		t.Fatal("an item too large was kept")
	}
}
