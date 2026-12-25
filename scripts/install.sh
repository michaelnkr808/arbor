#!/bin/sh
set -u

repo=https://github.com/michaelnkr808/arbor
from=${ARBOR_INSTALL_FROM:-$repo/releases/latest/download}
work=
stage=
dir=
made=0
installed=0
result=1
tool=
child=
missing=44
exec 3>&2

say() { printf '%s\n' "$1"; }

fail() {
	printf 'arbor install: %s\n' "$1" >&3
	exit 1
}

cleanup() {
	trap - EXIT
	trap '' HUP INT TERM
	[ -z "$work" ] || rm -rf "$work"
	[ -z "$stage" ] || rm -rf "$stage"
	if [ "$installed" = 0 ]; then
		d=$dir
		while [ "$made" -gt 0 ]; do
			rmdir "$d" 2>/dev/null
			d=$(dirname "$d")
			made=$((made - 1))
		done
	fi
	exit "$result"
}

stopped() {
	if [ -n "$child" ]; then
		{
			kill "$child"
			wait "$child"
		} 2>/dev/null
	fi
	printf 'arbor install: stopped, nothing was changed.\n' >&3
	result=130
	exit "$result"
}

system_name() {
	os=$(uname -s)
	arch=$(uname -m)
	case "$os" in
	Darwin)
		os=macos
		if [ "$arch" = x86_64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null)" = 1 ]; then arch=arm64; fi
		;;
	Linux) os=linux ;;
	*) fail "there is no ready-made Arbor for $os, only for macOS and Linux." ;;
	esac
	case "$arch" in
	x86_64 | amd64) arch=amd64 ;;
	arm64 | aarch64) arch=arm64 ;;
	*) fail "there is no ready-made Arbor for a $arch processor, only for 64-bit Intel, AMD and ARM ones." ;;
	esac
}

from_work() { cd "$work" && exec "$@"; }

load() {
	from_work "$@" </dev/null >"$work/code" 2>"$work/said" &
	child=$!
	{ wait "$child"; } 2>/dev/null
	ended=$?
	child=
	return "$ended"
}

fetch() {
	if [ "$tool" = curl ]; then
		load curl -q -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 20 --speed-limit 1 --speed-time 30 -o "$2" -w '%{http_code}' "$from/$1" && return 0
		[ "$(cat "$work/code")" != 404 ] || return "$missing"
		return 1
	fi
	load env LC_ALL=C wget -T 30 -O "$2" "$from/$1" && return 0
	if grep -q -e 'ERROR 404' -e 'HTTP/[0-9.]* 404' "$work/said"; then return "$missing"; fi
	return 1
}

hash_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum <"$1" | awk '{ print $1 }'
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 <"$1" | awk '{ print $1 }'
	else
		openssl dgst -sha256 <"$1" | awk '{ print $NF }'
	fi
}

path_line() {
	case "${SHELL:-}" in
	*/fish) printf "fish_add_path '%s'\n" "$dir" ;;
	*)
		if [ "$dir" = "${HOME:-}/.local/bin" ]; then
			printf '%s\n' 'export PATH="$HOME/.local/bin:$PATH"'
		else
			printf "export PATH='%s':\"\$PATH\"\n" "$dir"
		fi
		;;
	esac
}

after() {
	found=0
	other=$(command -v arbor 2>/dev/null)
	if [ "$other" -ef "$dir/arbor" ]; then
		found=1
		other=
	fi
	[ -n "$other" ] || other=${HOME:-}/go/bin/arbor
	if [ -x "$other" ] && ! [ "$other" -ef "$dir/arbor" ]; then
		say "There is another arbor at $other. Remove that one, or it may be the one that runs."
	fi
	case "$found:$PATH:" in
	1:* | *":$dir:"*) ;;
	*)
		say "$dir is not on your PATH. Add this line to your shell's startup file, then open a new terminal:"
		path_line
		;;
	esac
	command -v tmux >/dev/null 2>&1 || say "Arbor needs tmux 3.2 or later, which is not installed here yet. Arbor offers to install it when you start it."
}

main() {
	[ "$#" -le 1 ] || fail "give at most one word, the folder to put arbor in."
	case "${1:-}" in
	-*) fail "the only thing you can give is the folder to put arbor in." ;;
	'')
		[ -n "${HOME:-}" ] || fail "HOME is not set, so name the folder to put arbor in."
		dir=$HOME/.local/bin
		;;
	/*) dir=$1 ;;
	*) dir=$(pwd)/$1 ;;
	esac
	while [ "$dir" != / ] && [ "$dir" != "${dir%/}" ]; do dir=${dir%/}; done
	[ ! -d "$dir/arbor" ] || fail "$dir/arbor is a folder, so arbor can't go there."

	system_name
	case "$from" in
	https://*) ;;
	*) fail "Arbor is only downloaded over https." ;;
	esac
	if command -v curl >/dev/null 2>&1; then
		tool=curl
	elif command -v wget >/dev/null 2>&1; then
		tool=wget
	else
		fail "curl or wget is needed to download Arbor, and neither is installed."
	fi
	command -v sha256sum >/dev/null 2>&1 || command -v shasum >/dev/null 2>&1 || command -v openssl >/dev/null 2>&1 ||
		fail "sha256sum, shasum or openssl is needed to check the download, and none is installed."

	trap cleanup EXIT
	trap stopped HUP INT TERM
	work=$(mktemp -d "${TMPDIR:-/tmp}/arbor-install.XXXXXX" 2>/dev/null) || fail "could not make a temporary folder."
	case "$work" in
	/*) ;;
	*) work=$(pwd)/$work ;;
	esac

	archive=arbor-$os-$arch.tar.gz
	say "Downloading $archive"
	fetch SHA256SUMS "$work/SHA256SUMS"
	case $? in
	0) ;;
	"$missing") fail "there is no Arbor release to download yet." ;;
	*) fail "the download failed, check your connection and try again." ;;
	esac
	fetch "$archive" "$work/$archive"
	case $? in
	0) ;;
	"$missing") fail "the newest Arbor release has no $archive." ;;
	*) fail "the download failed, check your connection and try again." ;;
	esac

	want=$(awk -v name="$archive" '$2 == name { print $1; exit }' "$work/SHA256SUMS")
	[ "${#want}" = 64 ] || fail "the release lists no checksum for $archive, so it was not installed."
	[ "$(hash_of "$work/$archive")" = "$want" ] || fail "the download does not match its checksum, so it was thrown away."

	d=$dir
	while [ ! -e "$d" ]; do
		made=$((made + 1))
		d=$(dirname "$d")
	done
	mkdir -p "$dir" 2>/dev/null || fail "could not make the folder $dir."
	stage=$(mktemp -d "$dir/.arbor-install.XXXXXX" 2>/dev/null) || fail "you can't write to $dir, so name another folder."
	tar -xzf "$work/$archive" -C "$stage" arbor 2>/dev/null || fail "the download could not be unpacked."
	if [ ! -f "$stage/arbor" ] || [ -L "$stage/arbor" ]; then fail "the download holds no arbor program."; fi
	chmod 755 "$stage/arbor" || fail "could not make arbor executable."
	{
		version=$(
			HOME=$stage
			export HOME
			unset TMUX TMUX_PANE
			"$stage/arbor" --version </dev/null
		)
	} 2>/dev/null
	case "$version" in
	"arbor "*) ;;
	*) fail "the downloaded arbor does not run on this computer, so nothing was changed." ;;
	esac

	verb=Installed
	if [ -e "$dir/arbor" ]; then verb="Updated to"; fi
	trap '' HUP INT TERM
	mv -f "$stage/arbor" "$dir/arbor" 2>/dev/null || fail "could not write $dir/arbor."
	installed=1
	result=0
	say "$verb $version in $dir."
	[ "$verb" = Installed ] || say "An Arbor that is open stays on the old version until you quit it and open it again."
	after
}

{ main "$@"; }
