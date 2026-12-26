#!/usr/bin/env bash
# The check every task runs before it says "done". It runs, in
# order: the public export's private-string scan (on the committed tree; skipped
# in the public copy, which has no export script), gofmt (must print nothing,
# tracked and new files), go vet, the exhaustive analyzer (every
# switch over a named state type handles all its cases or has a commented
# default), then the race tests with every AI key variable unset so a test can
# never reach a real provider, and last the scenario suite (internal/scenario:
# the real Arbor in a private tmux). It stops at the first failing step, says which
# step failed, and exits non-zero. Run it from anywhere; it works in the repo
# root.
#
# Option: --only PART runs just that part. "unit" is everything above the
# scenario suite (gofmt, vet, exhaustive, race tests of every other package,
# the no-real-AI guard); "scenarios" is the scenario suite and its guard. CI
# runs "unit" in three parts side by side, since internal/app alone takes most
# of the time: "rest" is "unit" without internal/app, and "app-1" and "app-2"
# are the two halves of internal/app's tests. With no option it runs
# everything, in the order above.
set -euo pipefail

cd "$(dirname "$0")/.."

usage() {
	echo "usage: scripts/check.sh [--only unit|rest|app-1|app-2|scenarios]" >&2
	exit 2
}
only=""
case "${1:-}" in
"") ;;
--only)
	only="${2:-}"
	case "$only" in
	unit | rest | app-1 | app-2 | scenarios) ;;
	*) usage ;;
	esac
	if [ "$#" -gt 2 ]; then usage; fi
	;;
*) usage ;;
esac
# want NAME...: true when no --only was given or it is one of the names.
want() {
	[ -z "$only" ] && return 0
	for part in "$@"; do
		if [ "$only" = "$part" ]; then return 0; fi
	done
	return 1
}

app_half='^(Test|Fuzz|Example)[A-M]'

start_load="$({ cat /proc/loadavg 2>/dev/null || sysctl -n vm.loadavg 2>/dev/null; } | tr -d '{}' | awk 'NF { print $1; exit }')"
start_load="${start_load:-0}"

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

if want unit rest; then
# The public export's private-string scan (ticket ids of the private tracker,
# names, home paths), run on the committed tree: scripts/export-public.sh
# builds the public copy of HEAD into a folder of this run's own (removed by
# the trap above, passed or failed; it never commits or pushes) and refuses
# with its own list of hits. It exports HEAD, so edits not yet committed are
# not scanned: commit before the check, or a hit shows up only afterwards.
# The public copy does not contain scripts/export-public.sh, so there the step
# is skipped (with one line saying so) instead of failing.
step="public export scan"
if [ -f scripts/export-public.sh ]; then
	echo "== public export scan (scripts/export-public.sh on HEAD)"
	# The script lists its hits on stdout; show them only when it fails.
	if ! export_out="$(bash scripts/export-public.sh "$sockets/public-export" 2>&1)"; then
		echo "$export_out" >&2
		exit 1
	fi
else
	echo "== public export scan: skipped (not in this copy)"
fi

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

if want unit rest app-1 app-2; then
step="go test -race"
echo "== go test -race (AI key variables unset)"
# Every package but the scenario suite, which has a step of its own below.
pkgs="$(go list ./... | grep -v '/internal/scenario$')"
halves=()
case "$only" in
rest) pkgs="$(grep -v '/internal/app$' <<<"$pkgs")" ;;
app-1) pkgs=./internal/app halves=(-run "$app_half") ;;
app-2) pkgs=./internal/app halves=(-skip "$app_half") ;;
esac
cores="$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 2)"
unit_timeout="$(awk -v c="$cores" -v l="$start_load" 'BEGIN { f = l / (c / 2); if (f < 1) f = 1; t = int(25 * f + 0.999); if (t > 60) t = 60; print t }')"
if [ "$unit_timeout" -gt 25 ]; then
	echo "unit tests: -timeout ${unit_timeout}m (load $start_load on $cores cores; -timeout 25m on a quiet machine)"
else
	echo "unit tests: -timeout ${unit_timeout}m (load $start_load on $cores cores)"
fi
# shellcheck disable=SC2086 # one word per package
env "${unset_keys[@]}" go test -race -timeout "${unit_timeout}m" ${halves[@]+"${halves[@]}"} $pkgs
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
# servers even when a test hangs; -timeout makes a hang fail in minutes (25:
# a slower CI runner needs several times the minute or two a laptop does).
# At most 6 scenarios run at once (fewer on a machine with fewer cores: more
# scenarios at once than cores starves them on a small runner; and on a
# machine already busy when this script started (a load average above half
# the cores, read before the first step), no more than the cores it leaves
# idle, at least 2, with -timeout raised to match, said on the line before the
# run). Each scenario
# runs stand-in claudes that start and end all the time, and every desk's
# Arbor sees them all: its look before a resume (setupscan ConversationHolder)
# can't read the folder of one that ended between the process list and that
# look, counts it as unclear, and refuses after 8 s of such looks. That look
# was fixed in #187, but the cap stays: without it (go test's default, 12 on a
# 12-core Mac) the first scenarios-only run still failed
# (TestStartAgainKeepsItsOwnName timed out after 30s waiting for a row to say
# idle). It costs about a minute and a half (about 4 minutes become 5 to 6).
cores="$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 2)"
parallel=$((cores < 6 ? cores : 6))
load="$start_load"
busy_parallel="$(awk -v c="$cores" -v l="$load" -v p="$parallel" 'BEGIN { n = p; if (l > c / 2) n = int(c - l + 0.5); if (n < 2) n = 2; if (n > p) n = p; print n }')"
timeout=25
if [ "$busy_parallel" -lt "$parallel" ]; then
	timeout=$(((25 * parallel + busy_parallel - 1) / busy_parallel))
	echo "scenarios: -parallel $busy_parallel -timeout ${timeout}m (load $load on $cores cores; -parallel $parallel -timeout 25m on a quiet machine)"
	parallel="$busy_parallel"
else
	echo "scenarios: -parallel $parallel -timeout ${timeout}m (load $load on $cores cores)"
fi
env "${unset_keys[@]}" ARBOR_SCENARIO_ROOT="$sockets" go test -race -count=1 -timeout "${timeout}m" -parallel "$parallel" ./internal/scenario
step="no real claude or codex (scenarios)"
no_real_ai
fi

echo "check.sh: all steps passed"
