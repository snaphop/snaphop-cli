package credentials

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	mcp = "https://mcp.snaphop.ai"
	api = "https://api.snaphop.ai"
)

// keep is a change that keeps one token in the file, and makes its workspace the active one.
func keep(token Token) func(*State) error {
	return func(s *State) error {
		if i := s.Find(token.Workspace, token.MCPURL, token.APIURL); i >= 0 {
			s.Tokens[i] = token
		} else {
			s.Tokens = append(s.Tokens, token)
		}
		s.Active = token.Workspace
		return nil
	}
}

func token(workspace, secret string) Token {
	return Token{Workspace: workspace, MCPURL: mcp, APIURL: api, Storage: StorageFile, Secret: secret, KeptAt: "2026-12-23T00:00:00Z"}
}

// secret is the secret kept for a workspace, or none.
func secret(t *testing.T, store Store, workspace string) string {
	t.Helper()
	state, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if i := state.Find(workspace, mcp, api); i >= 0 {
		return state.Tokens[i].Secret
	}
	return ""
}

func TestDefaultPath(t *testing.T) {
	t.Parallel()
	path, err := DefaultPath(func() (string, error) { return "/home/agent/.config", nil })
	if err != nil || path != filepath.Join("/home/agent/.config", "snaphop", "credentials.json") {
		t.Fatalf("DefaultPath = %q, %v", path, err)
	}
	if _, err := DefaultPath(func() (string, error) { return "", errors.New("no home") }); err == nil ||
		!strings.Contains(err.Error(), "no home") {
		t.Fatalf("DefaultPath error = %v", err)
	}
}

func TestLoadFromAMissingFile(t *testing.T) {
	t.Parallel()
	for _, path := range []string{filepath.Join(t.TempDir(), "absent", "credentials.json"), filepath.Join(t.TempDir(), "credentials.json")} {
		state, err := Store{Path: path}.Load()
		if err != nil || state.Active != "" || len(state.Tokens) != 0 {
			t.Fatalf("Load = %+v, %v", state, err)
		}
	}
}

func TestUpdateKeepsEveryWorkspaceAndPlaneApartAndPrivate(t *testing.T) {
	t.Parallel()
	store := Store{Path: filepath.Join(t.TempDir(), "nested", "snaphop", "credentials.json")}
	local := Token{Workspace: "ws_a", MCPURL: "http://localhost:8080", APIURL: "http://localhost:8081", Storage: "secret-service"}
	for _, change := range []func(*State) error{keep(token("ws_a", "sh_a")), keep(token("ws_b", "sh_b")), keep(local), keep(token("ws_a", "sh_a2"))} {
		if err := store.Update(change); err != nil {
			t.Fatal(err)
		}
	}
	state, err := store.Load()
	if err != nil || len(state.Tokens) != 3 || state.Active != "ws_a" {
		t.Fatalf("Load = %+v, %v", state, err)
	}
	if secret(t, store, "ws_a") != "sh_a2" || secret(t, store, "ws_b") != "sh_b" || state.Find("ws_a", local.MCPURL, local.APIURL) != 2 ||
		state.Find("ws_c", mcp, api) != -1 {
		t.Fatalf("kept %+v", state)
	}
	info, err := os.Stat(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	data, _ := os.ReadFile(store.Path)
	if !strings.HasPrefix(string(data), "{\n  \"version\": 1,\n  \"active\": \"ws_a\",\n  \"tokens\": [") {
		t.Fatalf("the file is %s", data)
	}
	entries, _ := os.ReadDir(filepath.Dir(store.Path))
	if len(entries) != 2 || entries[0].Name() != "credentials.json" || entries[1].Name() != "credentials.json.lock" {
		t.Fatalf("the directory holds %v, want the file and its lock", entries)
	}
	// Forgetting every token leaves an empty list, not null.
	if err := store.Update(func(s *State) error { s.Tokens, s.Active = nil, ""; return nil }); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(store.Path); string(data) != "{\n  \"version\": 1,\n  \"tokens\": []\n}\n" {
		t.Fatalf("the file is %s", data)
	}
}

func TestLoadRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	directory := filepath.Join(dir, "directory")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	cases := map[string]struct {
		path string
		want string
	}{
		"directory":       {directory, "cannot read"},
		"too large":       {write("huge.json", strings.Repeat(" ", MaxFileBytes+1)), "larger than 1 MiB"},
		"not json":        {write("garbage.json", "not json"), "is not a credentials file"},
		"tokens by name":  {write("map.json", `{"version": 1, "tokens": {}}`), "is not a credentials file"},
		"no version":      {write("v0.json", `{"tokens": []}`), "format version 0"},
		"a newer version": {write("v2.json", `{"version": 2, "tokens": []}`), "format version 2"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := Store{Path: tc.path}
			if _, err := store.Load(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want %q", err, tc.want)
			}
			if err := store.Update(keep(token("ws_a", "sh_a"))); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Update error = %v, want %q", err, tc.want)
			}
		})
	}
	// A directory that cannot be opened is not a missing one.
	if _, err := (Store{Path: filepath.Join(write("plain", ""), "credentials.json")}).Load(); err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Fatalf("Load under a file = %v", err)
	}
}

func TestUpdateReportsEachFailedStep(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	failing := errors.New("disk full")
	cases := map[string]struct {
		store Store
		want  string
	}{
		"directory": {Store{Path: filepath.Join(dir, "d", "credentials.json"),
			mkdirAll: func(string, os.FileMode) error { return failing }}, "cannot create"},
		"directory is a file": {Store{Path: filepath.Join(dir, "f", "credentials.json"),
			mkdirAll: func(string, os.FileMode) error { return nil }}, "cannot lock"},
		"lock": {Store{Path: filepath.Join(dir, "l", "credentials.json"),
			tryLock: func(*os.File, bool) (bool, error) { return false, failing }}, "cannot lock"},
		// A name the file system takes, but not with the lock's suffix added.
		"lock file": {Store{Path: filepath.Join(dir, "n", strings.Repeat("c", 252))}, "cannot lock"},
		"write": {Store{Path: filepath.Join(dir, "w", "credentials.json"),
			write: func(*os.Root, string, []byte, os.FileMode) error { return failing }}, "cannot write"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := tc.store.Update(keep(token("ws_a", "sh_a"))); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Update error = %v, want %q", err, tc.want)
			}
			if _, err := os.Stat(tc.store.Path); err == nil {
				t.Fatal("a credentials file was written")
			}
		})
	}
}

func TestARefusedChangeLeavesTheFileAsItWas(t *testing.T) {
	t.Parallel()
	store := Store{Path: filepath.Join(t.TempDir(), "credentials.json")}
	if err := store.Update(keep(token("ws_a", "sh_first"))); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("no")
	err := store.Update(func(s *State) error {
		s.Tokens[0].Secret = "sh_second"
		return refused
	})
	if !errors.Is(err, refused) || secret(t, store, "ws_a") != "sh_first" {
		t.Fatalf("a refused change kept %q, %v", secret(t, store, "ws_a"), err)
	}
}

// TestALockLinkIsNotFollowed is a lock file that is a link, inside or outside the credentials file's
// directory, or a credentials file that links outside it: neither is followed.
func TestALockLinkIsNotFollowed(t *testing.T) {
	t.Parallel()
	dir, outside := t.TempDir(), t.TempDir()
	store := Store{Path: filepath.Join(dir, "credentials.json")}
	if err := store.Update(keep(token("ws_a", "sh_kept"))); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{filepath.Join(outside, "victim"), filepath.Join(dir, "inside")} {
		_ = os.Remove(store.Path + ".lock")
		if err := os.Symlink(target, store.Path+".lock"); err != nil {
			t.Skipf("cannot make a link here: %v", err)
		}
		if err := store.Update(keep(token("ws_a", "sh_new"))); err == nil || !strings.Contains(err.Error(), "cannot lock") {
			t.Fatalf("Update error = %v", err)
		}
		if _, err := os.Lstat(target); err == nil {
			t.Fatal("the link's target was created")
		}
		// A reader that cannot open the lock reads the file as it is: no writer can replace it either.
		if got := secret(t, store, "ws_a"); got != "sh_kept" {
			t.Fatalf("kept %q", got)
		}
	}
	escaped := Store{Path: filepath.Join(dir, "escaped.json")}
	if err := os.Symlink(filepath.Join(outside, "victim"), escaped.Path); err == nil {
		if _, err := escaped.Load(); err == nil || !strings.Contains(err.Error(), "cannot read") {
			t.Fatalf("Load through an escaping link = %v", err)
		}
	}
}

// TestAHeldLockIsWaitedForAWhile holds the lock as a stuck command would.
func TestAHeldLockIsWaitedForAWhile(t *testing.T) {
	t.Parallel()
	store := Store{Path: filepath.Join(t.TempDir(), "credentials.json"), Wait: 50 * time.Millisecond}
	if err := store.Update(keep(token("ws_a", "sh_kept"))); err != nil {
		t.Fatal(err)
	}
	holder, err := os.OpenFile(store.Path+".lock", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if locked, err := tryLockFile(holder, true); !locked || err != nil {
		t.Skipf("this system cannot lock: %v, %v", locked, err)
	}
	for name, call := range map[string]func() error{
		"Update": func() error { return store.Update(keep(token("ws_a", "sh_new"))) },
		"Load":   func() error { _, err := store.Load(); return err },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "held its lock for over 50ms") {
			t.Fatalf("%s error = %v", name, err)
		}
	}
	patient := Store{Path: store.Path}
	done := make(chan error)
	go func() { done <- patient.Update(keep(token("ws_a", "sh_new"))) }()
	time.Sleep(100 * time.Millisecond)
	unlockFile(holder)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := secret(t, patient, "ws_a"); got != "sh_new" {
		t.Fatalf("kept %q", got)
	}
}

func TestTryLockReportsAFileItCannotLock(t *testing.T) {
	t.Parallel()
	file, err := os.Create(filepath.Join(t.TempDir(), "lock"))
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	if locked, err := tryLockFile(file, true); locked || err == nil {
		t.Fatalf("tryLockFile on a closed file = %v, %v", locked, err)
	}
}

// TestCommandsKeepingTokensAtOnceLoseNone: every writer reads the file, adds its token and replaces the
// file. Without the lock, the last to replace it drops the tokens the others added.
func TestCommandsKeepingTokensAtOnceLoseNone(t *testing.T) {
	t.Parallel()
	store := Store{Path: filepath.Join(t.TempDir(), "credentials.json")}
	const writers = 16
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			if err := store.Update(keep(token(fmt.Sprintf("ws_%d", i), fmt.Sprintf("sh_%d", i)))); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for i := range writers {
		if got := secret(t, store, fmt.Sprintf("ws_%d", i)); got != fmt.Sprintf("sh_%d", i) {
			t.Errorf("workspace %d kept %q", i, got)
		}
	}
}

// TestALockFileSaidToBeMissingIsOpenedAgain is macOS answering that a lock file it was asked to create
// does not exist, as it can while other commands create it at once: the open is tried again, and only
// an answer that lasts past the wait refuses the command.
func TestALockFileSaidToBeMissingIsOpenedAgain(t *testing.T) {
	t.Parallel()
	missing := &fs.PathError{Op: "openat", Path: "credentials.json.lock", Err: fs.ErrNotExist}
	opens := 0
	store := Store{Path: filepath.Join(t.TempDir(), "credentials.json"),
		openLock: func(root *os.Root, name string) (*os.File, error) {
			if opens++; opens < 3 {
				return nil, missing
			}
			return openLockFile(root, name)
		}}
	if err := store.Update(keep(token("ws_a", "sh_kept"))); err != nil || opens != 3 {
		t.Fatalf("Update error = %v after %d opens", err, opens)
	}
	gone := Store{Path: store.Path, Wait: 50 * time.Millisecond,
		openLock: func(*os.Root, string) (*os.File, error) { return nil, missing }}
	if err := gone.Update(keep(token("ws_a", "sh_new"))); !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "cannot lock") {
		t.Fatalf("Update error = %v", err)
	}
}

// TestAFileSystemThatCannotLockIsStillRead is a credentials file on a file system without locks, such
// as some network ones: no writer can take the lock to replace the file, so a reader reads it as it is.
func TestAFileSystemThatCannotLockIsStillRead(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "credentials.json")
	if err := (Store{Path: path}).Update(keep(token("ws_a", "sh_kept"))); err != nil {
		t.Fatal(err)
	}
	unsupported := Store{Path: path, tryLock: func(*os.File, bool) (bool, error) { return false, errors.New("no locks available") }}
	if got := secret(t, unsupported, "ws_a"); got != "sh_kept" {
		t.Fatalf("kept %q", got)
	}
	if err := unsupported.Update(keep(token("ws_a", "sh_new"))); err == nil || !strings.Contains(err.Error(), "no locks available") {
		t.Fatalf("Update error = %v", err)
	}
}

// TestReadersShareTheLock holds the lock as a reader would: other readers read meanwhile, and a writer
// waits for it.
func TestReadersShareTheLock(t *testing.T) {
	t.Parallel()
	store := Store{Path: filepath.Join(t.TempDir(), "credentials.json"), Wait: 50 * time.Millisecond}
	if err := store.Update(keep(token("ws_a", "sh_kept"))); err != nil {
		t.Fatal(err)
	}
	reader, err := os.OpenFile(store.Path+".lock", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if locked, err := tryLockFile(reader, false); !locked || err != nil {
		t.Skipf("this system cannot lock: %v, %v", locked, err)
	}
	if got := secret(t, store, "ws_a"); got != "sh_kept" {
		t.Fatalf("kept %q", got)
	}
	if err := store.Update(keep(token("ws_a", "sh_new"))); err == nil || !strings.Contains(err.Error(), "held its lock") {
		t.Fatalf("Update error = %v", err)
	}
}

// TestSecureMakesAnExposedFilePrivate: a file others may read, as a copy made by hand may be, is made
// its owner's alone, and said to have been; a private file, or none, is left as it is, in silence.
func TestSecureMakesAnExposedFilePrivate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "credentials.json")
	if err := os.WriteFile(path, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	found := Store{Path: path}.Secure()
	info, _ := os.Stat(path)
	switch {
	case runtime.GOOS == "windows":
		// Windows keeps who may read a file in its access control list.
		if found != "" {
			t.Fatalf("Secure = %q", found)
		}
	case !strings.Contains(found, "(mode 0644), so it was made readable only by its owner") || info.Mode().Perm() != 0o600:
		t.Fatalf("Secure = %q, mode %v", found, info.Mode().Perm())
	}
	if found := (Store{Path: path}).Secure(); found != "" {
		t.Fatalf("Secure of a private file = %q", found)
	}
	for _, missing := range []string{filepath.Join(dir, "absent.json"), filepath.Join(dir, "absent", "credentials.json"), dir} {
		if found := (Store{Path: missing, Exposed: func(fs.FileMode) bool { return true }}).Secure(); found != "" {
			t.Fatalf("Secure of %s = %q", missing, found)
		}
	}
	always := Store{Path: path, Exposed: func(fs.FileMode) bool { return true }}
	if found := always.Secure(); !strings.Contains(found, "made readable only by its owner") {
		t.Fatalf("Secure = %q", found)
	}
	always.chmod = func(*os.Root, string, fs.FileMode) error { return errors.New("read-only file system") }
	if found := always.Secure(); !strings.Contains(found, "could not be made readable only by its owner: read-only file system") {
		t.Fatalf("Secure = %q", found)
	}
}
