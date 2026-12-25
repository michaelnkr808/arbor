#!/usr/bin/env bash
set -euo pipefail

usage() {
	echo "usage: scripts/release-check.sh VERSION [COMMIT] [--out FOLDER]" >&2
	echo "  VERSION is the number only, for example 0.1.0 (the tag will be v0.1.0)." >&2
	echo "  COMMIT defaults to HEAD. Nothing is changed outside a scratch folder, which is removed at the end." >&2
	echo "  FOLDER, new or empty, gets the four archives and SHA256SUMS once everything passed." >&2
	exit 2
}

out=""
words=()
while [ "$#" -gt 0 ]; do
	case "$1" in
	--out)
		[ "$#" -ge 2 ] && [ -n "$2" ] || usage
		out=$2
		shift 2
		;;
	-*) usage ;;
	*)
		words+=("$1")
		shift
		;;
	esac
done
[ "${#words[@]}" -ge 1 ] && [ "${#words[@]}" -le 2 ] || usage
version=${words[0]}
case "$version" in
*[!0-9.]* | "" | .* | *. | *..*) usage ;;
esac
[ "$(printf '%s' "$version" | tr -cd '.' | wc -c | tr -d ' ')" = 2 ] || usage

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
repo=$(git -C "$script_dir" rev-parse --show-toplevel)
commit=$(git -C "$repo" rev-parse --verify "${words[1]:-HEAD}^{commit}") || { echo "release-check: no such commit" >&2; exit 2; }
short=$(printf '%.12s' "$commit")
when=$(git -C "$repo" show -s --format=%ct "$commit")
if [ -n "$out" ]; then
	if [ -e "$out" ] && { [ ! -d "$out" ] || [ -n "$(ls -A "$out")" ]; }; then
		echo "release-check: $out is not an empty folder" >&2
		exit 2
	fi
fi

scratch=$(mktemp -d "${TMPDIR:-/tmp}/arbor-release-check.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
scratch=$(cd "$scratch" && pwd -P)
mkdir "$scratch/src" "$scratch/gocache" "$scratch/home" "$scratch/release" "$scratch/bin"

step() { printf '\n== %s\n' "$1"; }
fail() { printf 'release-check: FAILED: %s\n' "$1" >&2; exit 1; }
says() { env -u TMUX -u TMUX_PANE HOME="$scratch/home" "$1" --version </dev/null; }
build_one() {
	local src=$1 cache=$2 os=$3 arch=$4 to=$5
	env GOCACHE="$cache" CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" GOAMD64=v1 GOARM64=v8.0 \
		go -C "$src" build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$version -X main.channel=download" -o "$to/arbor" ./cmd/arbor || return 1
	"$scratch/pack" "$to.tar.gz" "$when" "$to/arbor" "$src/LICENSE" "$src/README.md"
}

step "1. clean copy of $short (git archive, no uncommitted files)"
git -C "$repo" archive "$commit" | tar -x -C "$scratch/src"
[ -f "$scratch/src/packaging/homebrew/arbor.rb" ] || fail "packaging/homebrew/arbor.rb is not in this commit"

export GOCACHE="$scratch/gocache"
export GOENV=off
unset GOFLAGS GOOS GOARCH CGO_ENABLED GOEXPERIMENT GOFIPS140 GOAMD64 GOARM64
GOTOOLCHAIN=go$(awk '$1 == "go" { print $2; exit }' "$scratch/src/go.mod")
export GOTOOLCHAIN

step "2. gofmt"
unformatted=$(cd "$scratch/src" && gofmt -l cmd internal scripts)
[ -z "$unformatted" ] || { printf '%s\n' "$unformatted" >&2; fail "gofmt lists the files above"; }
echo "ok: gofmt prints nothing"

step "3. go vet ./..."
go -C "$scratch/src" vet ./... || fail "go vet found problems"
echo "ok: go vet is clean"

step "4. build cmd/arbor with the release's flags (-trimpath -s -w -X main.version=$version)"
go -C "$scratch/src" build -trimpath -ldflags "-s -w -X main.version=$version" -o "$scratch/arbor" ./cmd/arbor || fail "the build failed"
echo "ok: built"

step "5. arbor --version"
printed=$(says "$scratch/arbor") || fail "arbor --version did not run"
echo "$printed"
[ "$printed" = "arbor $version" ] || fail "expected 'arbor $version'"
echo "ok: the binary prints its version"

step "6. the four archives (macOS and Linux, amd64 and arm64)"
go -C "$scratch/src" build -trimpath -o "$scratch/pack" ./scripts/pack || fail "the packer did not build"
private=("$scratch" "$repo" "$(go env GOMODCACHE)")
case "${HOME:-}" in
/Users/?* | /home/?*) private+=("$HOME") ;;
esac
host_os=$(go env GOHOSTOS)
host_arch=$(go env GOHOSTARCH)
for os in darwin linux; do
	name=$os
	[ "$os" = linux ] || name=macos
	for arch in amd64 arm64; do
		to="$scratch/bin/arbor-$name-$arch"
		mkdir "$to"
		build_one "$scratch/src" "$scratch/gocache" "$os" "$arch" "$to" || fail "arbor-$name-$arch did not build"
		for p in "${private[@]}"; do
			if grep -aqF -- "$p" "$to/arbor"; then fail "arbor-$name-$arch holds the private path $p"; fi
		done
		mv "$to.tar.gz" "$scratch/release/"
		mkdir "$to/unpacked"
		tar -xzf "$scratch/release/arbor-$name-$arch.tar.gz" -C "$to/unpacked" || fail "arbor-$name-$arch.tar.gz does not unpack"
		[ "$(ls "$to/unpacked" | LC_ALL=C sort | tr '\n' ' ')" = "LICENSE README.md arbor " ] || fail "arbor-$name-$arch.tar.gz does not hold exactly LICENSE, README.md and arbor"
		if [ "$os" != "$host_os" ]; then
			echo "ok: arbor-$name-$arch.tar.gz (not run, this computer is another system)"
			continue
		fi
		if [ "$arch" != "$host_arch" ] && ! { [ "$os" = darwin ] && arch "-$([ "$arch" = amd64 ] && echo x86_64 || echo arm64)" /usr/bin/true 2>/dev/null; }; then
			echo "ok: arbor-$name-$arch.tar.gz (not run, this computer has another processor)"
			continue
		fi
		if [ "$os/$arch" = darwin/arm64 ]; then
			codesign --verify "$to/unpacked/arbor" || fail "the signature of arbor-$name-$arch is not valid once unpacked"
		fi
		printed=$(says "$to/unpacked/arbor") || fail "arbor-$name-$arch did not run"
		[ "$printed" = "arbor $version" ] || fail "arbor-$name-$arch says '$printed', expected 'arbor $version'"
		echo "ok: arbor-$name-$arch.tar.gz unpacks and says $printed"
	done
done
(cd "$scratch/release" && shasum -a 256 *.tar.gz >SHA256SUMS) || fail "the checksums were not written"
cat "$scratch/release/SHA256SUMS"

step "7. the same commit gives the same bytes"
again="$scratch/another-folder"
name=$host_os
[ "$host_os" != darwin ] || name=macos
mkdir -p "$again/src" "$again/gocache" "$again/arbor-$name-$host_arch"
git -C "$repo" archive "$commit" | tar -x -C "$again/src"
build_one "$again/src" "$again/gocache" "$host_os" "$host_arch" "$again/arbor-$name-$host_arch" || fail "the second build failed"
cmp "$again/arbor-$name-$host_arch.tar.gz" "$scratch/release/arbor-$name-$host_arch.tar.gz" || fail "a second build in another folder gave other bytes"
echo "ok: a second build of arbor-$name-$host_arch in another folder, from an empty cache, is identical"

step "8. the Homebrew recipe for these archives"
fill=(-e "s/VERSION/$version/g")
while read -r sum archive; do
	key=${archive%.tar.gz}
	key=$(printf '%s' "${key#arbor-}" | tr 'a-z-' 'A-Z_')
	fill+=(-e "s/SHA256_$key/$sum/")
done <"$scratch/release/SHA256SUMS"
sed "${fill[@]}" "$scratch/src/packaging/homebrew/arbor.rb" >"$scratch/arbor.rb"
while read -r sum archive; do
	grep -A1 -F "/v$version/$archive\"" "$scratch/arbor.rb" | grep -qF "sha256 \"$sum\"" || fail "the recipe does not give $archive its checksum"
done <"$scratch/release/SHA256SUMS"
cat "$scratch/arbor.rb"

step "9. result"
if [ -n "$out" ]; then
	mkdir -p "$out"
	out=$(cd "$out" && pwd -P)
	cp "$scratch/release/"* "$out/"
	echo "The archives and SHA256SUMS are in $out"
fi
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
  3. OUTWARD  gh release create v$version --repo OWNER/arbor --verify-tag --title "Arbor $version" --notes-file NOTES ${out:-FOLDER}/*
  4. check    the install line in the README, on a Mac and on Linux; arbor --version must print: arbor $version
  5. edit     replace the tap's Formula/arbor.rb with the recipe printed in step 8 above
  6. OUTWARD  commit and push the tap
  7. check    brew update && brew install OWNER/tap/arbor && arbor --version   (must print: arbor $version; with Arbor already installed by brew: brew upgrade arbor)

Write the real account name where OWNER stands. FOLDER is what you give to --out: the four archives and SHA256SUMS go on the release together, or the installer finds no download. A tag cannot be taken back once anyone has fetched it: if this release is bad, the fix is the next number.
EOF
