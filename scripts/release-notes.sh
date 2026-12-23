#!/usr/bin/env bash
# Prints a version's CHANGELOG section as release notes, opening with whether it fixes a vulnerability,
# and closing with how to install the release and verify what was downloaded.
# Usage: scripts/release-notes.sh vMAJOR.MINOR.PATCH
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:?usage: scripts/release-notes.sh vMAJOR.MINOR.PATCH}
version=${version#v}
section=$(awk -v heading="## $version " 'index($0, heading) == 1 {found = 1; next} found && /^## / {exit} found {print}' "${CHANGELOG:-CHANGELOG.md}")
[[ -n ${section//[[:space:]]/} ]] || { echo "CHANGELOG.md has no section for $version" >&2; exit 1; }
if grep -q '^### Security' <<<"$section"; then
    echo "**Security release: update now.**"
else
    echo "No security fixes."
fi
echo
echo "$section" | sed '/./,$!d'
cat <<NOTES

### Install

\`\`\`sh
go install github.com/snaphop/snaphop-cli/cmd/snaphop@v$version
\`\`\`

Or download the binary for your platform below. Each was built from the tagged commit, rebuilt by a maintainer
to the same bytes, and signed: \`release-manifest.txt\` names the tag, the commit and the SHA-256 of
\`SHA256SUMS\`, and \`release-manifest.sig\` is its ML-DSA-65 signature. Check the download before running it,
with a copy of snaphop you already trust:

\`\`\`sh
snaphop verify-release DIRECTORY --tag v$version
\`\`\`

or with OpenSSL 3.5 or newer and the public key in the README, then the manifest's \`tag\` and \`sha256sums\` by
eye, then the files:

\`\`\`sh
openssl pkeyutl -verify -pubin -inkey snaphop-cli-release.pem -rawin -in release-manifest.txt \\
  -sigfile release-manifest.sig -pkeyopt context-string:snaphop-cli-release
sha256sum release-manifest.txt SHA256SUMS
sha256sum -c SHA256SUMS --ignore-missing
\`\`\`

\`snaphop-maps-<os>-<arch>\` is the old command's alias, which runs \`snaphop maps\` until 2027-06-30.
\`snaphop-skill.zip\` is the Agent Skill that teaches an AI assistant to use the CLI. Upload it to claude.ai,
ChatGPT or a model API. With the CLI installed, \`snaphop skill install --client claude|codex|gemini|grok|cursor\`
puts it where a local assistant looks.
NOTES
