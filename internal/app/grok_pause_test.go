package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func newGKPauseEnv(t *testing.T, screen string) (*deskEnv, string, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	e := newDeskEnv(t)
	canStart(e.m)
	name := "wt-gk"
	wt := filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name)
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	grok := filepath.Join(t.TempDir(), "grok")
	if err := os.WriteFile(grok, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	k := programs.ByID(programs.IDGrok)
	e.m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: k.Runtime, Program: k.Program, ProjectID: e.a.ID, Conv: gkOldID,
		Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1", PID: 73000, Start: listedStart, Server: name}})
	e.m.agents.Inner().Polling = false
	e.setSessions(name)
	e.setPanes(name + "\t%1\tgrok\t" + wt + "\t1700000000\t" + grok + " --session-id " + gkOldID)
	setCapture(t, screen)
	e.listing()
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	return e, name, grok
}

func grokTree(grok, extra string) string {
	socket := "/h/.grok/agent-host/daemon-73000.sock"
	supervisor := "/bin/sh -c \\012wait \"$child\"\\012 grok-agent-host-supervisor " + socket + " /h/x.json 99 /h/node /h/host.cjs --listen unix://" + socket + " --blobs-dir /h/.grok/agent-host --grok-host-server " + grok + " --metrics"
	return "    1     0     1 10-00:00:00 /sbin/launchd\n" +
		"73000 72990 72990 01:00:00 " + grok + " --session-id " + gkOldID + "\n" +
		"73010 73000 73010 59:00 " + supervisor + "\n" +
		"73011 73010 73010 59:00 /h/node /h/host.cjs --listen unix://" + socket + "\n" +
		"73012 73010 73010 59:00 /bin/sh -c command -p cat\n" +
		"73013 73012 73010 59:00 cat\n" + extra
}

func TestWRefusesAGrokBuildAgentWhileAShellCommandRunsUnderItsAgentHost(t *testing.T) {
	e, name, grok := newGKPauseEnv(t, gkScreen(t, "working-shell-command"))
	useRealBackground(t)
	table := grokTree(grok, "73020 73011 73020 00:30 /bin/zsh -c IFS= builtin read -r -d '' __cursor_command\n73021 73020 73020 00:30 sleep 30\n")
	t.Cleanup(claudecode.SetProcessTable(func() (string, error) { return table, nil }))
	selectAgent(t, e.m, name)
	press(e.m, "w")
	if !strings.HasPrefix(e.m.notice, "Not paused: ") || !strings.Contains(e.m.notice, "a background command is still running (sleep)") {
		t.Fatalf("notice %q", e.m.notice)
	}
	if n := agentNamed(e.m.tree, name); n.Paused || n.StoppedByRestart {
		t.Errorf("record %+v", n)
	}
	table = grokTree(grok, "")
	if names, why := e.m.agents.BackgroundCommands(73000); len(names) != 0 || why != "" {
		t.Errorf("with only its agent host running: %v %q", names, why)
	}
}
