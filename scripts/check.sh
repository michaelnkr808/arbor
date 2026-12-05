#!/usr/bin/env bash
# The check every task runs before it says "done". It runs, in
# order: gofmt (must print nothing, tracked and new files), go vet, the exhaustive analyzer (every
# switch over a named state type handles all its cases or has a commented
# default), then the race tests with every AI key variable unset so a test can
# never reach a real provider, and last the scenario suite (internal/scenario:
# the real Arbor in a private tmux). It stops at the first failing step, says which
# step failed, and exits non-zero. Run it from anywhere; it works in the repo
# root.
#
# Option: --only unit | --only scenarios runs just that part (CI runs the two
# side by side as two jobs). "unit" is everything above the scenario suite
# (gofmt, vet, exhaustive, race tests of every other package, the no-real-AI
# guard); "scenarios" is the scenario suite and its guard. With no option it
# runs everything, in the order above.
set -euo pipefail

cd "$(dirname "$0")/.."

only=""
case "${1:-}" in
"") ;;
--only)
	only="${2:-}"
	if [ "$only" != "unit" ] && [ "$only" != "scenarios" ]; then
		echo "usage: scripts/check.sh [--only unit|scenarios]" >&2
		exit 2
	fi
	if [ "$#" -gt 2 ]; then
		echo "usage: scripts/check.sh [--only unit|scenarios]" >&2
		exit 2
	fi
	;;
*)
	echo "usage: scripts/check.sh [--only unit|scenarios]" >&2
	exit 2
	;;
esac
# want NAME: true when no --only was given or it names this part.
want() { [ -z "$only" ] || [ "$only" = "$1" ]; }

# Pinned on purpose: the newest release at the time of writing that works with
# this repo's Go version. Change it deliberately, not by accident.
EXHAUSTIVE_VERSION="v0.17.1"

step=""

# Every tmux server a test starts with -L puts its socket under TMUX_TMPDIR.
# Point it at a folder of this run's own, so no test leaves a socket in the
# shared /tmp/tmux-<uid>; at the end any server still running there is
# stopped and the folder removed.
sockets="$(mktemp -d /tmp/arbor-check.XXXXXX)"
export TMUX_TMPDIR="$sockets"
cleanup() {
	status=$?
	# Every server under the folder: the tests' own (-L) and the scenario
	# desks' (ARBOR_SCENARIO_ROOT below), even after a hang or a Ctrl-C that
	# skipped the tests' own cleanup.
	find "$sockets" -type s 2>/dev/null | while read -r s; do
		tmux -S "$s" kill-server 2>/dev/null || true
	done
	left=$(find "$sockets" -type s 2>/dev/null | wc -l | tr -d ' ')
	if [ "$left" != "0" ]; then echo "check.sh: removed $left tmux sockets the tests left behind"; fi
	rm -rf "$sockets"
	if [ "$status" -ne 0 ]; then echo "check.sh FAILED at step: ${step}" >&2; fi
}
trap cleanup EXIT

if want unit; then
step="gofmt"
echo "== gofmt"
# Tracked files plus new files not yet added to git (but not ignored ones, so
# the worktrees under .claude/worktrees stay out).
unformatted="$(git ls-files -z -co --exclude-standard '*.go' | xargs -0 gofmt -l)"
if [ -n "$unformatted" ]; then
	echo "these files need gofmt:" >&2
	echo "$unformatted" >&2
	exit 1
fi

step="go vet"
echo "== go vet"
go vet ./...
go vet -tags live ./...

step="exhaustive"
echo "== exhaustive ${EXHAUSTIVE_VERSION}"
go run "github.com/nishanths/exhaustive/cmd/exhaustive@${EXHAUSTIVE_VERSION}" -d ./...
fi

# The AI key variables, unset for every test run.
# TMUX and TMUX_PANE too: a test that runs a bare tmux must never follow them
# to the server check.sh itself was started in.
unset_keys=(-u TMUX -u TMUX_PANE -u ANTHROPIC_API_KEY -u ANTHROPIC_AUTH_TOKEN -u OPENAI_API_KEY
	-u GEMINI_API_KEY -u GOOGLE_API_KEY -u OPENROUTER_API_KEY -u CODEX_API_KEY -u CLAUDE_CODE_USE_BEDROCK
	-u CLAUDE_CODE_USE_VERTEX -u CLAUDE_CODE_USE_FOUNDRY)

# No test may start the real claude or codex: that spends the owner's
# subscription, and the process can outlive its test and write into the
# test's temp folder. For each of the two that is installed, a stand-in of the
# same name goes first on PATH; it notes who called it and fails. Programs
# that are not installed get none, so LookPath answers as before (CI has
# neither). A test that needs one gives its own fake.
guard="$sockets/no-real-ai"
mkdir -p "$guard"
for b in claude codex; do
	if command -v "$b" >/dev/null 2>&1; then
		cat >"$guard/$b" <<EOF
#!/bin/sh
echo "$b \$* (started by: \$(ps -o command= -p \$PPID | cut -c1-200))" >>"$guard/calls"
echo "check.sh: a test started the real $b; give it a fake" >&2
exit 97
EOF
		chmod +x "$guard/$b"
	fi
done
export PATH="$guard:$PATH"
no_real_ai() {
	if [ -s "$guard/calls" ]; then
		echo "tests started the real claude or codex:" >&2
		cat "$guard/calls" >&2
		exit 1
	fi
}

if want unit; then
step="go test -race"
echo "== go test -race (AI key variables unset)"
# Every package but the scenario suite, which has a step of its own below.
pkgs="$(go list ./... | grep -v '/internal/scenario$')"
# shellcheck disable=SC2086 # one word per package
env "${unset_keys[@]}" go test -race $pkgs
step="no real claude or codex (go test -race)"
no_real_ai
fi

# The scenario suite (rule 7 of docs/reference/development.md): the real
# Arbor in a private tmux server with the stand-in claude, one test per
# everyday flow. It needs tmux.
if want scenarios; then
step="scenarios"
echo "== scenarios (internal/scenario)"
# Its desks are made under this run's folder, so the trap above stops their
# servers even when a test hangs; -timeout makes a hang fail in minutes (15:
# a slower CI runner needs several times the minute or two a laptop does).
# go test's own parallelism (the core count) is kept: more scenarios at once
# than cores starves them on a small runner.
env "${unset_keys[@]}" ARBOR_SCENARIO_ROOT="$sockets" go test -race -count=1 -timeout 15m ./internal/scenario
step="no real claude or codex (scenarios)"
no_real_ai
fi

echo "check.sh: all steps passed"
