// Package credentials keeps what `snaphop auth login` kept: for each workspace, the control plane its
// token was minted for and where the token is, in the system keychain or, where none can be reached,
// in this file itself (Stack ADR 0022, decision 5; ADR 0016 here). The file is its owner's alone,
// written whole and renamed into place under a lock, so that commands keeping tokens at once never
// lose one, and a reader never sees half a file.
package credentials

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/snaphop/snaphop-cli/internal/atomicfile"
)

// FileVersion is the file's format.
const FileVersion = 1

// DefaultWait is how long a command waits for another to release the file's lock. Each holds it
// for a moment only, so a longer wait means one is stuck.
const DefaultWait = 10 * time.Second

// lockPoll is how often a command waiting for the lock tries it again.
const lockPoll = 20 * time.Millisecond

// MaxFileBytes bounds how large a credentials file is read.
const MaxFileBytes = 1 << 20

// StorageFile is the Storage of a token kept in this file, for want of a keychain.
const StorageFile = "file"

// Token is one kept token: whose it is, where it may go, and where it is.
type Token struct {
	Workspace string `json:"workspace"`
	// MCPURL and APIURL are the control plane the token was minted for. It is sent nowhere else.
	MCPURL string `json:"mcpUrl"`
	APIURL string `json:"apiUrl"`
	// Storage is where the token is: a keychain's name, or StorageFile.
	Storage string `json:"storage"`
	// Secret is the token itself, only when Storage is StorageFile.
	Secret string `json:"secret,omitempty"`
	KeptAt string `json:"keptAt"`
}

// State is everything the file keeps.
type State struct {
	// Active is the workspace whose kept token a command sends unless told otherwise.
	Active string  `json:"active,omitempty"`
	Tokens []Token `json:"tokens"`
}

// Find is the index of the token kept for a workspace on a control plane, or -1.
func (s State) Find(workspace, mcpURL, apiURL string) int {
	for i, token := range s.Tokens {
		if token.Workspace == workspace && token.MCPURL == mcpURL && token.APIURL == apiURL {
			return i
		}
	}
	return -1
}

// document is the file as it is written.
type document struct {
	Version int `json:"version"`
	State
}

// Store is the credentials file at Path.
type Store struct {
	Path string
	// Wait is how long to wait for another command to release the file's lock; zero is DefaultWait.
	Wait time.Duration
	// Exposed says whether others than the file's owner may read a file with these permissions; nil is
	// this system's own rule.
	Exposed func(fs.FileMode) bool

	// mkdirAll, write, openLock, tryLock and chmod default to os.MkdirAll, atomicfile.WriteIn,
	// openLockFile, tryLockFile and os.Root's Chmod; tests make them fail.
	mkdirAll func(string, os.FileMode) error
	write    func(*os.Root, string, []byte, os.FileMode) error
	openLock func(root *os.Root, name string) (*os.File, error)
	tryLock  func(file *os.File, exclusive bool) (bool, error)
	chmod    func(root *os.Root, name string, mode os.FileMode) error
}

// DefaultPath is the file's path under the user's configuration directory.
func DefaultPath(configDir func() (string, error)) (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", fmt.Errorf("no configuration directory: %w", err)
	}
	return filepath.Join(dir, "snaphop", "credentials.json"), nil
}

// Load reads what is kept. A file that is not there keeps nothing. It reads under a shared lock when
// it can take it, so that no writer replaces the file while it is open here, which Windows refuses,
// while other readers read too. Where the lock cannot be opened, such as in a directory it may not
// write to, or cannot be taken, such as on a file system that cannot lock, no writer can replace the
// file either, and it is read as it is.
func (s Store) Load() (State, error) {
	root, err := os.OpenRoot(filepath.Dir(s.Path))
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, fmt.Errorf("cannot read %s: %w", s.Path, err)
	}
	defer root.Close()
	unlock, err := s.acquire(root, false)
	if errors.Is(err, errUnlockable) {
		unlock, err = func() {}, nil
	}
	if err != nil {
		return State{}, err
	}
	defer unlock()
	return s.load(root)
}

// Secure makes the file readable by its owner alone when others may read it, as they may a copy made
// by hand, and says so: what it found, and whether it could change it. It says nothing when the file
// is its owner's alone or is not there. Every write leaves the file so; this is for a file only read.
// The file is changed inside its directory, never through a link that leads out of it.
func (s Store) Secure() string {
	isExposed, chmod := exposed, (*os.Root).Chmod
	if s.Exposed != nil {
		isExposed = s.Exposed
	}
	if s.chmod != nil {
		chmod = s.chmod
	}
	root, err := os.OpenRoot(filepath.Dir(s.Path))
	if err != nil {
		return ""
	}
	defer root.Close()
	name := filepath.Base(s.Path)
	info, err := root.Stat(name)
	if err != nil || !info.Mode().IsRegular() || !isExposed(info.Mode()) {
		return ""
	}
	found := fmt.Sprintf("%s could be read by others than its owner (mode %04o)", s.Path, uint32(info.Mode().Perm()))
	if err := chmod(root, name, 0o600); err != nil {
		return found + ", and could not be made readable only by its owner: " + err.Error()
	}
	return found + ", so it was made readable only by its owner"
}

// Update changes what is kept. change is given what is kept now, and returns an error that leaves the
// file as it was. The lock is held from reading the file to replacing it, so that commands keeping
// tokens at the same time never lose one, and change decides on what is kept now.
func (s Store) Update(change func(*State) error) error {
	mkdirAll, write := os.MkdirAll, atomicfile.WriteIn
	if s.mkdirAll != nil {
		mkdirAll = s.mkdirAll
	}
	if s.write != nil {
		write = s.write
	}
	dir := filepath.Dir(s.Path)
	if err := mkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cannot create %s: %w", dir, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("cannot lock %s: %w", s.Path, err)
	}
	defer root.Close()
	unlock, err := s.acquire(root, true)
	if err != nil {
		return err
	}
	defer unlock()
	state, err := s.load(root)
	if err != nil {
		return err
	}
	if err := change(&state); err != nil {
		return err
	}
	if state.Tokens == nil {
		state.Tokens = []Token{}
	}
	// A struct of strings always encodes.
	data, _ := json.MarshalIndent(document{Version: FileVersion, State: state}, "", "  ")
	if err := write(root, filepath.Base(s.Path), append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("cannot write %s: %w", s.Path, err)
	}
	return nil
}

// errUnlockable is a lock that cannot be had here at all, as opposed to one another command holds.
var errUnlockable = errors.New("the lock cannot be had here")

// acquire waits for the lock on a file beside the credentials file, exclusive for a writer and shared
// for a reader: the credentials file itself is replaced, not changed in place, so it cannot hold a
// lock. The lock file is opened inside the credentials file's directory, and a link that leads out of
// it is refused.
func (s Store) acquire(root *os.Root, exclusive bool) (func(), error) {
	wait := DefaultWait
	if s.Wait > 0 {
		wait = s.Wait
	}
	deadline := time.Now().Add(wait)
	file, err := s.open(root, deadline)
	if err != nil {
		return nil, fmt.Errorf("cannot lock %s: %w: %w", s.Path, errUnlockable, err)
	}
	if err := s.wait(file, exclusive, wait, deadline); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("cannot lock %s: %w", s.Path, err)
	}
	return func() {
		unlockFile(file)
		_ = file.Close()
	}, nil
}

// open opens the lock file, creating it if it is missing. macOS can answer that a file it was asked to
// create does not exist while other commands create it and rename the credentials file beside it, so
// that answer is tried again until the deadline: past it, the directory itself is gone.
func (s Store) open(root *os.Root, deadline time.Time) (*os.File, error) {
	openLock := openLockFile
	if s.openLock != nil {
		openLock = s.openLock
	}
	for {
		file, err := openLock(root, filepath.Base(s.Path)+".lock")
		if !errors.Is(err, fs.ErrNotExist) || time.Now().After(deadline) {
			return file, err
		}
		time.Sleep(lockPoll)
	}
}

func openLockFile(root *os.Root, name string) (*os.File, error) {
	if info, err := root.Lstat(name); err == nil && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	return root.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
}

// wait tries the lock until it is had, or until the deadline has passed: a command that holds it
// longer than wait is stuck, and waiting on would only hang this one.
func (s Store) wait(file *os.File, exclusive bool, wait time.Duration, deadline time.Time) error {
	tryLock := tryLockFile
	if s.tryLock != nil {
		tryLock = s.tryLock
	}
	for {
		locked, err := tryLock(file, exclusive)
		switch {
		case err != nil:
			return fmt.Errorf("%w: %w", errUnlockable, err)
		case locked:
			return nil
		case time.Now().After(deadline):
			return fmt.Errorf("another command has held its lock for over %s", wait)
		}
		time.Sleep(lockPoll)
	}
}

func (s Store) load(root *os.Root) (State, error) {
	opened, err := root.Open(filepath.Base(s.Path))
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, nil
	}
	var data []byte
	if err == nil {
		data, err = io.ReadAll(io.LimitReader(opened, MaxFileBytes+1))
		_ = opened.Close()
	}
	if err == nil && len(data) > MaxFileBytes {
		err = errors.New("larger than 1 MiB")
	}
	if err != nil {
		return State{}, fmt.Errorf("cannot read %s: %w", s.Path, err)
	}
	var doc document
	if err := json.Unmarshal(data, &doc); err != nil {
		return State{}, fmt.Errorf("%s is not a credentials file: %w", s.Path, err)
	}
	if doc.Version != FileVersion {
		return State{}, fmt.Errorf("%s has format version %d; this build reads version %d", s.Path, doc.Version, FileVersion)
	}
	return doc.State, nil
}
