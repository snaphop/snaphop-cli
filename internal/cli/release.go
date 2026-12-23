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
// the first is retired. None exists yet: the owner makes the first before 0.10.0 is released.
var releaseKeys = []string{}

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
