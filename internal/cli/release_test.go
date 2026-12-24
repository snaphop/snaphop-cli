package cli

import (
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// releaseSigner is a throwaway ML-DSA key, made for one test and never written anywhere: no real
// release key exists in this repository.
type releaseSigner struct {
	key *mldsa.PrivateKey
	pem string
	sha string
}

func newReleaseSigner(t *testing.T, params mldsa.Parameters) releaseSigner {
	t.Helper()
	key, err := mldsa.GenerateKey(params)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	return releaseSigner{key: key, pem: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), sha: hex.EncodeToString(sum[:])}
}

// release writes a release into a new directory: its files, SHA256SUMS, and a manifest signed for tag
// under context, and returns the directory.
func (s releaseSigner) release(t *testing.T, tag, context string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	var sums strings.Builder
	for _, name := range []string{"snaphop-linux-arm64", "snaphop-linux-amd64", "snaphop-skill.zip"} {
		content, ok := files[name]
		if !ok {
			continue
		}
		digest := sha256.Sum256([]byte(content))
		fmt.Fprintf(&sums, "%x  %s\n", digest, name)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(t, dir, "SHA256SUMS", sums.String())
	sumsDigest := sha256.Sum256([]byte(sums.String()))
	manifest := fmt.Sprintf("snaphop-cli release 1\ntag: %s\ncommit: %s\nsha256sums: %x\nalgorithm: ML-DSA-65\nkey-sha256: %s\n",
		tag, strings.Repeat("a", 40), sumsDigest, s.sha)
	write(t, dir, "release-manifest.txt", manifest)
	s.sign(t, dir, context)
	return dir
}

// sign signs the directory's manifest as it now is.
func (s releaseSigner) sign(t *testing.T, dir, context string) {
	t.Helper()
	manifest, _ := os.ReadFile(filepath.Join(dir, "release-manifest.txt"))
	signature, err := s.key.Sign(rand.Reader, manifest, &mldsa.Options{Context: context})
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, "release-manifest.sig", string(signature))
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

var releaseFiles = map[string]string{"snaphop-linux-arm64": "arm64 binary", "snaphop-linux-amd64": "amd64 binary", "snaphop-skill.zip": "zip"}

// TestVerifyRelease is Stack ADR 0022, decision 11: the signature over release-manifest.txt, with the
// context snaphop-cli-release and a key this build trusts, then the tag and SHA256SUMS, then the files.
func TestVerifyRelease(t *testing.T) {
	t.Parallel()
	signer := newReleaseSigner(t, mldsa.MLDSA65())
	other := newReleaseSigner(t, mldsa.MLDSA65())
	harness := func(keys ...string) *harness {
		h := newHarness(t, nil)
		h.keys, h.version = keys, "v0.10.0"
		return h
	}
	dir := signer.release(t, "v0.10.0", releaseContext, releaseFiles)
	out := harness(other.pem, signer.pem).run("verify-release", dir, "--tag", "v0.10.0").success(t)
	if out["verified"] != true || out["tag"] != "v0.10.0" || out["keySha256"] != signer.sha || len(out["checked"].([]any)) != 3 || len(out["missing"].([]any)) != 0 ||
		out["olderChecked"] != true {
		t.Fatalf("verified %v", out)
	}
	// Only the files downloaded are checked, and the rest named.
	only := signer.release(t, "v0.10.0", releaseContext, releaseFiles)
	_ = os.Remove(filepath.Join(only, "snaphop-linux-amd64"))
	out = harness(signer.pem).run("verify-release", only).success(t)
	if strings.Join(toStrings(out["missing"]), " ") != "snaphop-linux-amd64" || len(out["checked"].([]any)) != 2 {
		t.Fatalf("verified %v", out)
	}
	// A newer release, and an older one allowed.
	newer := signer.release(t, "v0.11.0", releaseContext, releaseFiles)
	harness(signer.pem).run("verify-release", newer).success(t)
	older := signer.release(t, "v0.9.9", releaseContext, releaseFiles)
	if out := harness(signer.pem).run("verify-release", older, "--allow-older").success(t); out["olderChecked"] != false {
		t.Fatalf("verified %v", out)
	}
	// A build that is no tagged release cannot tell an older release, and says so, unless --tag names
	// the release or the release is refused anyway.
	for _, version := range []string{"dev", "v0.10.1-0.20261223090000-0123456789ab", "v0.10.0-3-g54e1e6f"} {
		dev := harness(signer.pem)
		dev.version = version
		o := dev.run("verify-release", older)
		if out := o.success(t); out["olderChecked"] != false || strings.Join(o.warnings(t), " ") != "OLDER_NOT_CHECKED" || !strings.Contains(o.stderr, version) ||
			!strings.Contains(o.stderr, "--tag v0.9.9") {
			t.Fatalf("%s: %s %s", version, o.stdout, o.stderr)
		}
		if o := dev.run("verify-release", older, "--tag", "v0.9.9"); o.success(t)["olderChecked"] != false || len(o.warnings(t)) != 0 {
			t.Fatalf("%s with --tag: %s", version, o.stderr)
		}
		write(t, older, "stray", "x")
		if o := dev.run("verify-release", older); o.code != exitFailure || strings.Contains(o.stderr, "OLDER_NOT_CHECKED") {
			t.Fatalf("%s refused: %s", version, o.stderr)
		}
		_ = os.Remove(filepath.Join(older, "stray"))
	}
}

func toStrings(value any) []string {
	var list []string
	for _, item := range value.([]any) {
		list = append(list, item.(string))
	}
	return list
}

func TestVerifyReleaseRefusals(t *testing.T) {
	t.Parallel()
	signer := newReleaseSigner(t, mldsa.MLDSA65())
	other := newReleaseSigner(t, mldsa.MLDSA65())
	small := newReleaseSigner(t, mldsa.MLDSA44())
	cases := []struct {
		name  string
		setup func(t *testing.T) string
		keys  []string
		args  []string
		exit  int
		code  string
	}{
		{"no key built in", func(t *testing.T) string { return signer.release(t, "v0.10.0", releaseContext, releaseFiles) }, []string{}, nil, exitFailure, "NO_RELEASE_KEY"},
		{"a key not trusted", func(t *testing.T) string { return other.release(t, "v0.10.0", releaseContext, releaseFiles) }, []string{signer.pem}, nil, exitFailure, "UNKNOWN_RELEASE_KEY"},
		{"a key that is no PEM", func(t *testing.T) string { return signer.release(t, "v0.10.0", releaseContext, releaseFiles) }, []string{"garbage"}, nil, exitFailure, "UNKNOWN_RELEASE_KEY"},
		{"a key that is not ML-DSA-65", func(t *testing.T) string { return small.release(t, "v0.10.0", releaseContext, releaseFiles) }, []string{small.pem}, nil, exitFailure, "UNKNOWN_RELEASE_KEY"},
		{"a key whose DER is not a key", func(t *testing.T) string { return signer.release(t, "v0.10.0", releaseContext, releaseFiles) },
			[]string{string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: []byte("x")}))}, nil, exitFailure, "UNKNOWN_RELEASE_KEY"},
		{"another key's name", func(t *testing.T) string {
			dir := other.release(t, "v0.10.0", releaseContext, releaseFiles)
			rewrite(t, dir, "key-sha256: "+other.sha, "key-sha256: "+signer.sha)
			other.sign(t, dir, releaseContext)
			return dir
		}, []string{signer.pem}, nil, exitFailure, "SIGNATURE_INVALID"},
		{"another context", func(t *testing.T) string {
			return signer.release(t, "v0.10.0", "snaphop-cluster-release", releaseFiles)
		}, nil, nil, exitFailure, "SIGNATURE_INVALID"},
		{"no context", func(t *testing.T) string { return signer.release(t, "v0.10.0", "", releaseFiles) }, nil, nil, exitFailure, "SIGNATURE_INVALID"},
		{"a manifest changed after signing", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.0", releaseContext, releaseFiles)
			rewrite(t, dir, "tag: v0.10.0", "tag: v0.10.1")
			return dir
		}, nil, nil, exitFailure, "SIGNATURE_INVALID"},
		{"another release", func(t *testing.T) string { return signer.release(t, "v0.10.0", releaseContext, releaseFiles) }, nil, []string{"--tag", "v0.10.1"}, exitFailure, "WRONG_RELEASE"},
		{"an older release", func(t *testing.T) string { return signer.release(t, "v0.9.0", releaseContext, releaseFiles) }, nil, nil, exitFailure, "OLDER_RELEASE"},
		{"an older patch", func(t *testing.T) string { return signer.release(t, "v0.10.0", releaseContext, releaseFiles) }, nil, nil, exitFailure, "OLDER_RELEASE"},
		{"sums replaced", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			write(t, dir, "SHA256SUMS", "")
			return dir
		}, nil, nil, exitFailure, "SUMS_MISMATCH"},
		{"a file replaced", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			write(t, dir, "snaphop-linux-arm64", "something else")
			return dir
		}, nil, nil, exitFailure, "FILE_MISMATCH"},
		{"a file that is a directory", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			_ = os.Remove(filepath.Join(dir, "snaphop-skill.zip"))
			_ = os.Mkdir(filepath.Join(dir, "snaphop-skill.zip"), 0o700)
			return dir
		}, nil, nil, exitFailure, "FILE_MISMATCH"},
		{"a file not listed", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			write(t, dir, "snaphop-linux-arm64.patched", "extra")
			return dir
		}, nil, nil, exitFailure, "UNLISTED_FILE"},
		{"a directory not listed", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			_ = os.Mkdir(filepath.Join(dir, "extra"), 0o700)
			return dir
		}, nil, nil, exitFailure, "UNLISTED_FILE"},
		{"nothing downloaded", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			for name := range releaseFiles {
				_ = os.Remove(filepath.Join(dir, name))
			}
			return dir
		}, nil, nil, exitFailure, "NOTHING_CHECKED"},
		{"a line that is no sum", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, map[string]string{})
			write(t, dir, "SHA256SUMS", strings.Repeat("0", 64)+"  ..\n")
			resum(t, dir)
			signer.sign(t, dir, releaseContext)
			return dir
		}, nil, nil, exitFailure, "SUMS_INVALID"},
		{"a manifest of another shape", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			rewrite(t, dir, "algorithm: ML-DSA-65", "algorithm: ML-DSA-44")
			return dir
		}, nil, nil, exitFailure, "MANIFEST_INVALID"},
		{"a manifest with a field missing", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			rewrite(t, dir, "commit: "+strings.Repeat("a", 40)+"\n", "")
			return dir
		}, nil, nil, exitFailure, "MANIFEST_INVALID"},
		{"a manifest with a field renamed", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			rewrite(t, dir, "commit: ", "revision: ")
			return dir
		}, nil, nil, exitFailure, "MANIFEST_INVALID"},
		{"a manifest without its last newline", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			data, _ := os.ReadFile(filepath.Join(dir, "release-manifest.txt"))
			write(t, dir, "release-manifest.txt", strings.TrimSuffix(string(data), "\n"))
			return dir
		}, nil, nil, exitFailure, "MANIFEST_INVALID"},
		{"a manifest too large", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			write(t, dir, "release-manifest.txt", strings.Repeat("x", maxManifestBytes+1))
			return dir
		}, nil, nil, exitFailure, "RELEASE_FILE_TOO_LARGE"},
		{"no manifest", func(t *testing.T) string { return t.TempDir() }, nil, nil, exitFailure, "RELEASE_UNREADABLE"},
		{"no signature", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			_ = os.Remove(filepath.Join(dir, "release-manifest.sig"))
			return dir
		}, nil, nil, exitFailure, "RELEASE_UNREADABLE"},
		{"no sums", func(t *testing.T) string {
			dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
			_ = os.Remove(filepath.Join(dir, "SHA256SUMS"))
			return dir
		}, nil, nil, exitFailure, "RELEASE_UNREADABLE"},
		{"no directory", func(t *testing.T) string { return filepath.Join(t.TempDir(), "none") }, nil, nil, exitFailure, "RELEASE_UNREADABLE"},
		{"a bad tag", func(t *testing.T) string { return t.TempDir() }, nil, []string{"--tag", "0.10.0"}, exitUsage, "INVALID_FLAG"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, nil)
			h.keys, h.version = tc.keys, "v0.10.1"
			if tc.keys == nil {
				h.keys = []string{signer.pem}
			}
			p := h.run(append([]string{"verify-release", tc.setup(t)}, tc.args...)...).failure(t, tc.exit, tc.code)
			if p.Hint == "" {
				t.Fatalf("error %+v", p)
			}
		})
	}
	newHarness(t, nil).run("verify-release").failure(t, exitUsage, "MISSING_ARGUMENT")
}

// TestALinkOutOfTheReleaseIsNotFollowed: a file SHA256SUMS lists that is a link out of the directory is
// not read through it.
func TestALinkOutOfTheReleaseIsNotFollowed(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	signer := newReleaseSigner(t, mldsa.MLDSA65())
	outside := filepath.Join(t.TempDir(), "outside")
	write(t, filepath.Dir(outside), "outside", releaseFiles["snaphop-skill.zip"])
	dir := signer.release(t, "v0.10.1", releaseContext, releaseFiles)
	_ = os.Remove(filepath.Join(dir, "snaphop-skill.zip"))
	if err := os.Symlink(outside, filepath.Join(dir, "snaphop-skill.zip")); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, nil)
	h.keys, h.version = []string{signer.pem}, "v0.10.1"
	h.run("verify-release", dir).failure(t, exitFailure, "RELEASE_UNREADABLE")
}

// TestAnOpenSSLSignatureVerifies: a manifest signed as CONTRIBUTING.md says a maintainer signs one, with
// OpenSSL 3.5 or later and a throwaway ML-DSA-65 key made in the test's own directory, verifies, and one
// signed under another context does not. It runs only where such an openssl is on PATH.
func TestAnOpenSSLSignatureVerifies(t *testing.T) {
	t.Parallel()
	// $SNAPHOP_REQUIRE_OPENSSL_TEST=1, as CI sets where its OpenSSL is 3.5 or later, makes a skip a failure.
	skip := t.Skipf
	if os.Getenv("SNAPHOP_REQUIRE_OPENSSL_TEST") == "1" {
		skip = t.Fatalf
	}
	openssl, err := exec.LookPath("openssl")
	if err != nil {
		skip("openssl is not on PATH")
		return
	}
	version, _ := exec.Command(openssl, "version").Output()
	match := regexp.MustCompile(`^OpenSSL (\d+)\.(\d+)`).FindSubmatch(version)
	if match == nil {
		skip("openssl is not OpenSSL: %q", version)
		return
	}
	major, _ := strconv.Atoi(string(match[1]))
	minor, _ := strconv.Atoi(string(match[2]))
	if major < 3 || major == 3 && minor < 5 {
		skip("openssl is %s, before 3.5, which first signs with ML-DSA", match[0])
		return
	}
	keys := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(openssl, args...).CombinedOutput(); err != nil {
			t.Fatalf("openssl %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	key, public := filepath.Join(keys, "release.key"), filepath.Join(keys, "release.pub")
	run("genpkey", "-algorithm", "ML-DSA-65", "-out", key)
	run("pkey", "-in", key, "-pubout", "-out", public)
	encoded, _ := os.ReadFile(public)
	block, _ := pem.Decode(encoded)
	if block == nil {
		t.Fatalf("openssl wrote %q", encoded)
	}
	stand := newReleaseSigner(t, mldsa.MLDSA65())
	signed := func(context string) string {
		dir := stand.release(t, "v0.10.1", releaseContext, releaseFiles)
		rewrite(t, dir, "key-sha256: "+stand.sha, "key-sha256: "+keySHA256(block.Bytes))
		manifest, signature := filepath.Join(dir, "release-manifest.txt"), filepath.Join(dir, "release-manifest.sig")
		run("pkeyutl", "-sign", "-rawin", "-inkey", key, "-in", manifest, "-out", signature, "-pkeyopt", "context-string:"+context)
		return dir
	}
	h := newHarness(t, nil)
	h.keys, h.version = []string{string(encoded)}, "v0.10.1"
	if out := h.run("verify-release", signed(releaseContext), "--tag", "v0.10.1").success(t); out["keySha256"] != keySHA256(block.Bytes) {
		t.Fatalf("verified %v", out)
	}
	h.run("verify-release", signed("snaphop-cluster-release")).failure(t, exitFailure, "SIGNATURE_INVALID")
}

func TestOlder(t *testing.T) {
	t.Parallel()
	cases := map[[2]string]bool{
		{"v0.9.0", "v0.10.0"}: true, {"v0.10.0", "v0.10.0"}: false, {"v1.0.0", "v0.10.0"}: false,
		{"v0.10.0", "v0.10.1"}: true, {"v0.10.0", "dev"}: false, {"v0.10.0", "v0.10.0-dirty"}: false,
	}
	for pair, want := range cases {
		if older(pair[0], pair[1]) != want {
			t.Errorf("older(%s, %s) = %v", pair[0], pair[1], !want)
		}
	}
	if (verificationFailed{"X", "message"}).Error() != "message" {
		t.Fatal("Error")
	}
}

// rewrite replaces text in the directory's manifest, leaving its signature as it was.
func rewrite(t *testing.T, dir, old, replacement string) {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(dir, "release-manifest.txt"))
	if !strings.Contains(string(data), old) {
		t.Fatalf("the manifest has no %q", old)
	}
	write(t, dir, "release-manifest.txt", strings.Replace(string(data), old, replacement, 1))
}

// resum makes the manifest name SHA256SUMS as it now is.
func resum(t *testing.T, dir string) {
	t.Helper()
	sums, _ := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	digest := sha256.Sum256(sums)
	data, _ := os.ReadFile(filepath.Join(dir, "release-manifest.txt"))
	lines := strings.Split(string(data), "\n")
	lines[3] = "sha256sums: " + hex.EncodeToString(digest[:])
	write(t, dir, "release-manifest.txt", strings.Join(lines, "\n"))
}

// TestBuiltInReleaseKey pins the key this build trusts to the published snaphop-cli-release.pem and to the
// key-sha256 the README names, so neither can change without the other.
func TestBuiltInReleaseKey(t *testing.T) {
	const want = "25663fbfeb63d496e421a888158a9e8a8113f6bcb2e2975a9546e37c6fa5a1af"
	if len(releaseKeys) != 1 {
		t.Fatalf("releaseKeys holds %d keys, want 1", len(releaseKeys))
	}
	published, err := os.ReadFile(filepath.Join("..", "..", "snaphop-cli-release.pem"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(published)) != strings.TrimSpace(releaseKeys[0]) {
		t.Fatal("releaseKeys[0] differs from snaphop-cli-release.pem")
	}
	block, rest := pem.Decode([]byte(releaseKeys[0]))
	if block == nil || block.Type != "PUBLIC KEY" || len(strings.TrimSpace(string(rest))) != 0 {
		t.Fatal("releaseKeys[0] is not one PEM public key")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	key, ok := parsed.(*mldsa.PublicKey)
	if !ok || key.Parameters() != mldsa.MLDSA65() {
		t.Fatalf("releaseKeys[0] is %T, not an ML-DSA-65 key", parsed)
	}
	if got := keySHA256(block.Bytes); got != want {
		t.Fatalf("key-sha256 %s, want %s", got, want)
	}
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), want) {
		t.Fatal("README.md does not name the key's key-sha256")
	}
}
