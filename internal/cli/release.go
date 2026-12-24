package cli

import (
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Release signing (Stack ADR 0022, decision 11; ADR 0020 here). A maintainer signs release-manifest.txt
// with ML-DSA-65, under the context string releaseContext, on their own machine after a matching
// rebuild. verify-release checks that signature with a key built into this program, then the
// manifest's tag and the SHA-256 of SHA256SUMS, and only then the files.

// releaseContext is the FIPS 204 context string of a snaphop-cli release signature, so that a signature
// made for another purpose, such as the cluster's releases, never verifies as one.
const releaseContext = "snaphop-cli-release"

// releaseKeys are the public keys, as PEM, whose signatures this build trusts: a second is added before
// the first is retired. The first is the owner's, made on 2026-12-24 and published as snaphop-cli-release.pem;
// its key-sha256 is 25663fbfeb63d496e421a888158a9e8a8113f6bcb2e2975a9546e37c6fa5a1af.
var releaseKeys = []string{`-----BEGIN PUBLIC KEY-----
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
A9zxKQbZ
-----END PUBLIC KEY-----
`}

// manifestHeader is release-manifest.txt's first line.
const manifestHeader = "snaphop-cli release 1"

// manifestFields are the manifest's lines after its header, in order.
var manifestFields = []string{"tag", "commit", "sha256sums", "algorithm", "key-sha256"}

var (
	tagShape    = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	hexShape    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	commitShape = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// sumShape is one line of SHA256SUMS: a digest, two spaces, or a space and *, and a file's name.
	sumShape = regexp.MustCompile(`^([0-9a-f]{64}) [ *]([A-Za-z0-9._-]+)$`)
)

// Bounds on what verify-release reads.
const (
	maxManifestBytes  = 4 << 10
	maxSignatureBytes = 8 << 10
	maxSumsBytes      = 64 << 10
)

// verificationFailed is a release that verify-release does not accept.
type verificationFailed struct{ code, message string }

func (v verificationFailed) Error() string { return v.message }

func runVerifyRelease(inv *invocation) int {
	if len(inv.positional) != 1 {
		return inv.usage("MISSING_ARGUMENT", "verify-release needs the directory the release was downloaded into.", "Run `snaphop help verify-release`.")
	}
	want := *inv.strings["tag"]
	if want != "" && !tagShape.MatchString(want) {
		return inv.usage("INVALID_FLAG", fmt.Sprintf("--tag %q is not vMAJOR.MINOR.PATCH.", want), "Give it as v0.10.0.")
	}
	verified, err := inv.verifyRelease(inv.path(inv.positional[0]), want)
	var failed verificationFailed
	if errors.As(err, &failed) {
		return inv.fail(failed.code, failed.message, "Do not run what was downloaded. Download the release again from https://github.com/snaphop/snaphop-cli/releases, and report it to security@snaphop.com if this repeats.")
	}
	if err != nil {
		return inv.fail("RELEASE_UNREADABLE", "Cannot read the release: "+err.Error()+".", "Give the directory that holds release-manifest.txt, release-manifest.sig, SHA256SUMS and the files.")
	}
	return inv.answerJSON(verified)
}

// verifyRelease checks the release in dir, in the order Stack ADR 0022 sets: the signature, then the
// manifest's tag and SHA256SUMS, and only then the files.
func (inv *invocation) verifyRelease(dir, want string) (map[string]any, error) {
	// The directory is listed first, so that a file SHA256SUMS does not list is found.
	entries, err := os.ReadDir(dir)
	var root *os.Root
	if err == nil {
		root, err = os.OpenRoot(dir)
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	manifest, err := readIn(root, "release-manifest.txt", maxManifestBytes)
	if err != nil {
		return nil, err
	}
	signature, err := readIn(root, "release-manifest.sig", maxSignatureBytes)
	if err != nil {
		return nil, err
	}
	fields, err := parseManifest(manifest)
	if err != nil {
		return nil, err
	}
	key, err := inv.releaseKey(fields["key-sha256"])
	if err != nil {
		return nil, err
	}
	if mldsa.Verify(key, manifest, signature, &mldsa.Options{Context: releaseContext}) != nil {
		return nil, verificationFailed{"SIGNATURE_INVALID", "release-manifest.sig is not a signature of release-manifest.txt by the key it names."}
	}
	tag := fields["tag"]
	// Only a build of a tagged release knows which releases are older than itself.
	olderChecked := tagShape.MatchString(inv.env.Version) && !inv.on("allow-older")
	switch {
	case want != "" && tag != want:
		return nil, verificationFailed{"WRONG_RELEASE", "The manifest is signed for " + tag + ", not " + want + "."}
	case !inv.on("allow-older") && older(tag, inv.env.Version):
		return nil, verificationFailed{"OLDER_RELEASE", "The manifest is signed for " + tag + ", older than this program, " + inv.env.Version + ". Give --allow-older to accept it."}
	}
	sums, err := readIn(root, "SHA256SUMS", maxSumsBytes)
	if err != nil {
		return nil, err
	}
	if digest := sha256.Sum256(sums); hex.EncodeToString(digest[:]) != fields["sha256sums"] {
		return nil, verificationFailed{"SUMS_MISMATCH", "SHA256SUMS is not the one the manifest signs."}
	}
	checked, missing := []map[string]string{}, []string{}
	listed := map[string]bool{"release-manifest.txt": true, "release-manifest.sig": true, "SHA256SUMS": true}
	for line := range strings.Lines(string(sums)) {
		match := sumShape.FindStringSubmatch(strings.TrimSuffix(line, "\n"))
		if match == nil || match[2] == "." || match[2] == ".." {
			return nil, verificationFailed{"SUMS_INVALID", "SHA256SUMS holds a line that is not a digest and a file's name."}
		}
		listed[match[2]] = true
		digest, err := hashIn(root, match[2])
		switch {
		case errors.Is(err, os.ErrNotExist):
			missing = append(missing, match[2])
			continue
		case err != nil:
			return nil, err
		case digest != match[1]:
			return nil, verificationFailed{"FILE_MISMATCH", match[2] + " is not the file SHA256SUMS lists."}
		}
		checked = append(checked, map[string]string{"name": match[2], "sha256": digest})
	}
	// Anything else in the directory came from somewhere the release does not vouch for.
	var unlisted []string
	for _, entry := range entries {
		if !listed[entry.Name()] {
			unlisted = append(unlisted, fmt.Sprintf("%q", entry.Name()))
		}
	}
	if len(unlisted) > 0 {
		return nil, verificationFailed{"UNLISTED_FILE", "The directory holds what SHA256SUMS does not list: " + strings.Join(unlisted, ", ") + "."}
	}
	if len(checked) == 0 {
		return nil, verificationFailed{"NOTHING_CHECKED", "No file SHA256SUMS lists is in the directory, so nothing downloaded was checked."}
	}
	// A release that verified, from a build that cannot tell an older one, asked for by no --tag, may
	// be an older release than meant: that is said. --tag names the release, and --allow-older accepts
	// any.
	if !tagShape.MatchString(inv.env.Version) && want == "" && !inv.on("allow-older") {
		inv.warn(Problem{Code: "OLDER_NOT_CHECKED", Message: "This build, " + inv.env.Version + ", is not a tagged release, so it could not check that " + tag + " is not older than the one you meant.",
			Hint: "Run it again with --tag and the release you meant, such as --tag " + tag + " if that is the one."})
	}
	return map[string]any{"verified": true, "tag": tag, "commit": fields["commit"], "algorithm": fields["algorithm"],
		"keySha256": fields["key-sha256"], "checked": checked, "missing": missing, "olderChecked": olderChecked}, nil
}

// parseManifest reads release-manifest.txt strictly: its header, then each field once, in order, as
// `name: value`, each line ending in a newline, and nothing else.
func parseManifest(manifest []byte) (map[string]string, error) {
	invalid := verificationFailed{"MANIFEST_INVALID", "release-manifest.txt is not a snaphop-cli release manifest."}
	text, complete := strings.CutSuffix(string(manifest), "\n")
	lines := strings.Split(text, "\n")
	if !complete || len(lines) != len(manifestFields)+1 || lines[0] != manifestHeader {
		return nil, invalid
	}
	fields := map[string]string{}
	for i, name := range manifestFields {
		value, ok := strings.CutPrefix(lines[i+1], name+": ")
		if !ok {
			return nil, invalid
		}
		fields[name] = value
	}
	if !tagShape.MatchString(fields["tag"]) || !commitShape.MatchString(fields["commit"]) || !hexShape.MatchString(fields["sha256sums"]) ||
		fields["algorithm"] != "ML-DSA-65" || !hexShape.MatchString(fields["key-sha256"]) {
		return nil, invalid
	}
	return fields, nil
}

// releaseKey is the trusted key whose public key's DER has this SHA-256.
func (inv *invocation) releaseKey(digest string) (*mldsa.PublicKey, error) {
	for _, encoded := range inv.env.releaseKeys {
		block, _ := pem.Decode([]byte(encoded))
		if block == nil {
			continue
		}
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		key, isMLDSA := parsed.(*mldsa.PublicKey)
		if err == nil && isMLDSA && key.Parameters() == mldsa.MLDSA65() && keySHA256(block.Bytes) == digest {
			return key, nil
		}
	}
	if len(inv.env.releaseKeys) == 0 {
		return nil, verificationFailed{"NO_RELEASE_KEY", "This build trusts no release key: it was built before the first release was signed."}
	}
	return nil, verificationFailed{"UNKNOWN_RELEASE_KEY", "The manifest names a key this build does not trust, SHA-256 " + digest + "."}
}

// older says whether tag is an older release than version. A version that is no release, such as dev,
// is older than none.
func older(tag, version string) bool {
	a, b := tagShape.FindStringSubmatch(tag), tagShape.FindStringSubmatch(version)
	if b == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x < y
		}
	}
	return false
}

// readIn reads a file in the release's directory, up to limit bytes, through no link that leaves it.
func readIn(root *os.Root, name string, limit int) ([]byte, error) {
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := readLimited(file, limit)
	if errors.Is(err, errInputTooLarge) {
		err = verificationFailed{"RELEASE_FILE_TOO_LARGE", name + " is larger than a release's is."}
	}
	return data, err
}

// hashIn is the SHA-256 of a file in the release's directory, which must be a regular file.
func hashIn(root *os.Root, name string) (string, error) {
	file, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", verificationFailed{"FILE_MISMATCH", name + " is not a regular file."}
	}
	// A regular file that cannot be read to its end hashes as part of itself, which SHA256SUMS never
	// lists, so it fails as a mismatch: nothing unchecked is accepted.
	hash := sha256.New()
	_, _ = io.Copy(hash, file)
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// keySHA256 is the SHA-256, in hex, of a public key's DER, as a manifest's key-sha256 names it.
func keySHA256(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}
