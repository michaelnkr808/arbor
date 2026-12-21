package app

import (
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
)

const ownWatcherWrapper = `/bin/sh -c exec 3<&0; "$@" & watcher=$!; (read -r _ <&3; kill 0) & stopper=$!; wait $watcher; kill $stopper sh `

const ownWatcherGit = `/opt/homebrew/bin/git -c protocol.ext.allow=never -c core.alternateRefsCommand=f() { git --git-dir="$1" for-each-ref --format='%(objectname)'; }; f -c submodule.recurse=false --literal-pathspecs -c core.hooksPath=/dev/null -c core.fsmonitor= -c core.askPass= -c core.quotePath=false -c core.safecrlf=false fsmonitor--daemon run`

// An agent whose only child in a group of its own is Claude Code's git
// watcher closes: the real check reads a process table with the watcher under
// the agent's claude. The same agent with a command it left running is
// refused with that command's name.
func TestCloseAgentWithOnlyItsOwnGitWatcher(t *testing.T) {
	r := newCloseEnv(t)
	pid := 0
	for _, x := range r.m.agents.RestartRows() {
		if x.Name == "spec" {
			pid = x.PID
		}
	}
	if pid <= 1 {
		t.Fatalf("no pid for spec")
	}
	p := strconv.Itoa(pid)
	rows := p + " 1 " + p + " claude --resume sess-spec\n" +
		"5100 " + p + " 5100 " + ownWatcherWrapper + ownWatcherGit + "\n" +
		"5101 5100 5100 " + ownWatcherGit + "\n" +
		"5102 5100 5100 " + ownWatcherWrapper + ownWatcherGit + "\n"
	extra := ""
	t.Cleanup(claudecode.SetProcessTable(func() (string, error) { return rows + extra, nil }))
	t.Cleanup(agentsview.SetBackgroundCommands(claudecode.BackgroundCommands))

	extra = "5200 " + p + " 5200 /bin/zsh -c source /Users/someone/.claude/shell-snapshots/snapshot-zsh-1.sh 2>/dev/null || true && eval 'sleep 600' < /dev/null\n" +
		"5201 5200 5200 sleep 600\n"
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	if r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "Not closed: spec: a background command is still running (sleep)") {
		t.Fatalf("a real command: %v %q", r.m.closing.phase, r.m.notice)
	}

	extra = ""
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	if r.m.closing.phase != closeConfirm {
		t.Fatalf("the watcher alone: %v %q", r.m.closing.phase, r.m.notice)
	}
}

// A :restart plan over three agents, each with a dev server running for an
// hour, answers from one reading per agent: no second reading, no wait.
func TestRestartPlanOverOldCommandsReadsOncePerAgent(t *testing.T) {
	r := newCloseEnv(t)
	var rows strings.Builder
	n := 0
	for _, x := range r.m.agents.RestartRows() {
		if x.PID <= 1 {
			continue
		}
		p := strconv.Itoa(x.PID)
		child := strconv.Itoa(6000 + n*10)
		rows.WriteString(p + " 1 " + p + " 00:00:00 claude --resume x\n")
		rows.WriteString(child + " " + p + " " + child + " 01:00:00 /bin/zsh -c source /Users/someone/.claude/shell-snapshots/snapshot-zsh-1.sh 2>/dev/null || true && eval 'npm run dev' < /dev/null\n")
		n++
	}
	if n < 3 {
		t.Fatalf("only %d agents with a pid", n)
	}
	reads := 0
	t.Cleanup(claudecode.SetProcessTable(func() (string, error) { reads++; return rows.String(), nil }))
	var perCall []int
	t.Cleanup(agentsview.SetBackgroundCommands(func(pid int) ([]string, error) {
		before := reads
		names, err := claudecode.BackgroundCommands(pid)
		perCall = append(perCall, reads-before)
		return names, err
	}))
	colon(r.m, "restart")
	if len(perCall) < 3 {
		t.Fatalf("the plan checked %d agents: %q", len(perCall), r.m.notice)
	}
	for i, c := range perCall {
		if c != 1 {
			t.Errorf("check %d read the table %d times, want 1", i, c)
		}
	}
	if !strings.Contains(r.m.notice, "background command") {
		t.Errorf("notice %q", r.m.notice)
	}
}
