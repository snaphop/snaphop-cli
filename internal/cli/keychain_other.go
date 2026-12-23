//go:build !windows

package cli

// windowsCredentials is the Windows Credential Manager, which only a build for Windows reaches.
func windowsCredentials() (keychain, string) {
	return nil, "this build is not for Windows, so it cannot reach the Windows Credential Manager"
}
