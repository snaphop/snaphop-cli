package cli

import (
	"context"
	"errors"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// The Windows Credential Manager, called directly through advapi32.dll, a known DLL that is always
// loaded from the system directory: no cgo, and no program runs with the token. It answers any
// program of the same user.
var (
	advapi32        = syscall.NewLazyDLL("advapi32.dll")
	procCredWriteW  = advapi32.NewProc("CredWriteW")
	procCredReadW   = advapi32.NewProc("CredReadW")
	procCredDeleteW = advapi32.NewProc("CredDeleteW")
	procCredFree    = advapi32.NewProc("CredFree")
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
	// credMaxGenericTargetName is CRED_MAX_GENERIC_TARGET_NAME_LENGTH, in UTF-16 units.
	credMaxGenericTargetName = 32767
)

// credentialW is CREDENTIALW.
type credentialW struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        syscall.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

type credentialManager struct{}

func windowsCredentials() (keychain, string) { return credentialManager{}, "" }

func (credentialManager) name() string { return "windows-credential-manager" }

// target is the item's name: the service and the account, which holds no NUL.
func target(account string) *uint16 {
	name, _ := syscall.UTF16PtrFromString(keychainService + ":" + account)
	return name
}

// store keeps the secret under the item's name alone: UserName, which Windows caps at 513 characters,
// is left out, so that a long address cannot make it fail.
func (credentialManager) store(_ context.Context, account, secret string) error {
	if name := keychainService + ":" + account; len(utf16.Encode([]rune(name))) > credMaxGenericTargetName {
		return errors.New("its item's name is longer than the Credential Manager's 32767 characters")
	}
	blob := []byte(secret)
	item := credentialW{Type: credTypeGeneric, TargetName: target(account), Persist: credPersistLocalMachine,
		CredentialBlobSize: uint32(len(blob)), CredentialBlob: unsafe.SliceData(blob)}
	if ok, _, err := procCredWriteW.Call(uintptr(unsafe.Pointer(&item)), 0); ok == 0 {
		return err
	}
	return nil
}

func (credentialManager) load(_ context.Context, account string) (string, error) {
	var item *credentialW
	if ok, _, err := procCredReadW.Call(uintptr(unsafe.Pointer(target(account))), credTypeGeneric, 0, uintptr(unsafe.Pointer(&item))); ok == 0 {
		return "", err
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(item)))
	return string(unsafe.Slice(item.CredentialBlob, item.CredentialBlobSize)), nil
}

func (credentialManager) remove(_ context.Context, account string) error {
	if ok, _, err := procCredDeleteW.Call(uintptr(unsafe.Pointer(target(account))), credTypeGeneric, 0); ok == 0 {
		return err
	}
	return nil
}
