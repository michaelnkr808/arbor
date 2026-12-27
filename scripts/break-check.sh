#!/usr/bin/env bash
set -euo pipefail

usage() {
	echo "usage: scripts/break-check.sh [NAME...]   (a NAME is a file of scripts/breaks without .patch; no NAME runs them all)" >&2
	exit 2
}
case "${1:-}" in
-*) usage ;;
esac

cd "$(dirname "$0")/.."

commit="$(git rev-parse --short HEAD)"
if [ -n "$(git status --porcelain)" ]; then
	echo "break-check.sh: checks commit $commit, not what is changed and not committed here"
fi

scratch="$(mktemp -d /tmp/arbor-breaks.XXXXXX)"
cleanup() {
	chmod -R u+rwX "$scratch" 2>/dev/null || true
	{ find "$scratch" -type s 2>/dev/null || true; } | while read -r s; do
		tmux -S "$s" kill-server </dev/null 2>/dev/null || true
	done || true
	rm -rf "$scratch"
}
trap cleanup EXIT
trap 'exit 130' HUP INT TERM

mkdir "$scratch/src" "$scratch/home" "$scratch/tmp"
git archive HEAD | tar -x -C "$scratch/src"

clean=(env -i "PATH=$PATH" "LANG=${LANG:-en_US.UTF-8}" "HOME=$scratch/home" "TMPDIR=$scratch/tmp" "TMUX_TMPDIR=$scratch"
	"GOCACHE=$(go env GOCACHE)" "GOMODCACHE=$(go env GOMODCACHE)")

names=("$@")
if [ "${#names[@]}" -eq 0 ]; then
	for patch in "$scratch"/src/scripts/breaks/*.patch; do
		name="$(basename "$patch")"
		names+=("${name%.patch}")
	done
fi

tests_of() { sed -n '/^diff /q; s/^Tests: //p' "$1"; }

run_tests() {
	local patch=$1 want=$2 out="$scratch/out" status=0 package tests pattern test
	while read -r package tests; do
		pattern="$(printf '%s\n' $tests | cut -d/ -f1 | sort -u | paste -sd'|' -)"
		(cd "$scratch/src" && "${clean[@]}" go test -vet=off -count=1 -p 2 -timeout 10m -v -run "^($pattern)\$" "$package") >"$out" 2>&1 </dev/null || true
		if ! grep -qE '^ *--- (PASS|FAIL): ' "$out"; then
			echo "  $package ran no test:"
			tail -n 15 "$out" | sed 's/^/    /'
			status=1
			continue
		fi
		for test in $tests; do
			if grep -qF -- "--- $want: $test (" "$out"; then
				[ "$want" = PASS ] || echo "  red, as it should be: $test"
				continue
			fi
			status=1
			if [ "$want" = PASS ]; then
				echo "  $test does not pass without the break:"
				tail -n 15 "$out" | sed 's/^/    /'
			else
				echo "  STAYED GREEN: $test ($package)"
			fi
		done
	done < <(tests_of "$patch")
	return "$status"
}

bad=()
for name in "${names[@]}"; do
	patch="$scratch/src/scripts/breaks/$name.patch"
	if [ ! -f "$patch" ]; then
		echo "== $name: commit $commit has no scripts/breaks/$name.patch"
		bad+=("$name")
		continue
	fi
	echo "== $name: $(sed -n '/^diff /q; s/^Promise: //p' "$patch")"
	if [ -z "$(tests_of "$patch")" ]; then
		echo "  the patch names no test"
		bad+=("$name")
		continue
	fi
	if ! (cd "$scratch/src" && git apply --check "$patch"); then
		echo "  the break no longer applies: the code it breaks has changed, so write it again"
		bad+=("$name")
		continue
	fi
	if ! run_tests "$patch" PASS; then
		bad+=("$name")
		continue
	fi
	(cd "$scratch/src" && git apply "$patch")
	if ! run_tests "$patch" FAIL; then bad+=("$name"); fi
	(cd "$scratch/src" && git apply -R "$patch")
done

if [ "${#bad[@]}" -gt 0 ]; then
	echo "break-check.sh FAILED: ${bad[*]}" >&2
	exit 1
fi
echo "break-check.sh: every break was caught (commit $commit, ${#names[@]} breaks)"
