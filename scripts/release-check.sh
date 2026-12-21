#!/usr/bin/env bash
set -euo pipefail

usage() {
	echo "usage: scripts/release-check.sh VERSION [COMMIT]" >&2
	echo "  VERSION is the number only, for example 0.1.0 (the tag will be v0.1.0)." >&2
	echo "  COMMIT defaults to HEAD. Nothing is changed outside a scratch folder, which is removed at the end." >&2
	exit 2
}

[ "$#" -ge 1 ] && [ "$#" -le 2 ] || usage
version=$1
case "$version" in
*[!0-9.]* | "" | .* | *. | *..*) usage ;;
esac
[ "$(printf '%s' "$version" | tr -cd '.' | wc -c | tr -d ' ')" = 2 ] || usage

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
repo=$(git -C "$script_dir" rev-parse --show-toplevel)
commit=$(git -C "$repo" rev-parse --verify "${2:-HEAD}^{commit}") || { echo "release-check: no such commit" >&2; exit 2; }
short=$(printf '%.12s' "$commit")

scratch=$(mktemp -d "${TMPDIR:-/tmp}/arbor-release-check.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
mkdir "$scratch/src" "$scratch/gocache"

step() { printf '\n== %s\n' "$1"; }
fail() { printf 'release-check: FAILED: %s\n' "$1" >&2; exit 1; }

step "1. clean copy of $short (git archive, no uncommitted files)"
git -C "$repo" archive "$commit" | tar -x -C "$scratch/src"
[ -f "$scratch/src/packaging/homebrew/arbor.rb" ] || fail "packaging/homebrew/arbor.rb is not in this commit"
grep -qF -- '-X main.version=#{version}' "$scratch/src/packaging/homebrew/arbor.rb" || fail "the recipe does not set the version with -X main.version=#{version}"
echo "ok: the recipe sets the version the same way this script does"

export GOCACHE="$scratch/gocache"
export GOFLAGS=
unset GOOS GOARCH CGO_ENABLED

step "2. gofmt"
unformatted=$(cd "$scratch/src" && gofmt -l cmd internal scripts)
[ -z "$unformatted" ] || { printf '%s\n' "$unformatted" >&2; fail "gofmt lists the files above"; }
echo "ok: gofmt prints nothing"

step "3. go vet ./..."
go -C "$scratch/src" vet ./... || fail "go vet found problems"
echo "ok: go vet is clean"

step "4. build cmd/arbor with the recipe's flags (-trimpath -s -w -X main.version=$version)"
go -C "$scratch/src" build -trimpath -ldflags "-s -w -X main.version=$version" -o "$scratch/arbor" ./cmd/arbor || fail "the build failed"
echo "ok: built"

step "5. arbor --version"
printed=$("$scratch/arbor" --version) || fail "arbor --version did not run"
echo "$printed"
[ "$printed" = "arbor $version" ] || fail "expected 'arbor $version'"
echo "ok: the binary prints its version"

step "6. result"
echo "READY: commit $commit builds and reports $version. Scratch folder removed (the Go module download cache is shared and may gain downloaded modules)."
origin=$(git -C "$repo" remote get-url origin 2>/dev/null || true)
case "$origin" in
*/arbor | */arbor.git | *:arbor | *:arbor.git) public=1 ;;
*) public=0 ;;
esac

if [ "$public" = 0 ]; then
	echo
	echo "This folder is not the public release repository (its origin is: ${origin:-none}). The tag belongs in the public folder, so run this script there and use the commands it prints."
	exit 0
fi

cat <<EOF

Next, for a human (each line marked OUTWARD changes something outside this computer):

  1. OUTWARD  git tag -a v$version $short -m "Arbor $version"
  2. OUTWARD  git push origin v$version
  3. hash     curl -sL https://github.com/OWNER/arbor/archive/refs/tags/v$version.tar.gz | shasum -a 256
  4. edit     in the tap's Formula/arbor.rb replace vVERSION with v$version in the url and SHA256 with the hash from step 3
  5. OUTWARD  commit and push the tap
  6. check    brew install OWNER/tap/arbor && arbor --version   (must print: arbor $version)

Write the real account name where OWNER stands. A tag cannot be taken back once anyone has fetched it: if this release is bad, the fix is the next number.
EOF
