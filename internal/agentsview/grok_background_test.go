package agentsview

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func grokSupervisorLine(socket, server string) string {
	return "/bin/sh -c \\012socket=$1\\012wait \"$child\"\\012 grok-agent-host-supervisor " + socket + " /h/.grok/agent-host/daemon-5374-1d-5374.remote-settings.json 99 /h/.grok/runtime/x/node/bin/node --use-system-ca /h/.grok/runtime/x/host-dist/bin/xai-grok-agent-host.cjs --listen unix://" + socket + " --blobs-dir /h/.grok/agent-host --stop-on-stdin-close --grok-host-server " + server + " --metrics"
}

func TestOnlyGrokBuildsOwnAgentHostSupervisorIsLeftOutOfItsBackgroundCommands(t *testing.T) {
	dir := t.TempDir()
	grok := filepath.Join(dir, "grok")
	other := filepath.Join(dir, "other")
	for _, p := range []string{grok, other} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(dir, "grok-link")
	if err := os.Symlink(grok, link); err != nil {
		t.Fatal(err)
	}
	was := processCommand
	t.Cleanup(func() { processCommand = was })
	processCommand = func(pid int) (string, error) { return grok + " --session-id 6f1e2d3c-1111-4abc-8def-0123456789ab", nil }
	agent := grok + " --session-id 6f1e2d3c-1111-4abc-8def-0123456789ab"
	socket := "/Users/x/.grok/agent-host/daemon-5374.sock"
	own := grokSupervisorLine(socket, grok)
	if !grokHelpers(5374)(agent, own) {
		t.Fatalf("its own supervisor was counted: %q", own)
	}
	if !grokHelpers(5374)(agent, grokSupervisorLine(socket, link)) {
		t.Error("a supervisor naming the program through a link was counted")
	}
	for name, c := range map[string]struct{ parent, line string }{
		"another process's socket":       {agent, grokSupervisorLine("/Users/x/.grok/agent-host/daemon-999.sock", grok)},
		"a socket it does not listen on": {agent, strings.Replace(own, "--listen unix://"+socket, "--listen unix:///tmp/other.sock", 1)},
		"another host server":            {agent, grokSupervisorLine(socket, other)},
		"a relative socket":              {agent, grokSupervisorLine("agent-host/daemon-5374.sock", grok)},
		"not started by /bin/sh":         {agent, strings.Replace(own, "/bin/sh -c ", "/bin/bash -c ", 1)},
		"no host server":                 {agent, strings.Replace(own, " --grok-host-server "+grok, "", 1)},
		"the supervisor word twice":      {agent, own + " grok-agent-host-supervisor " + socket},
		"a child of another parent":      {"/bin/zsh", own},
		"a plain command":                {agent, "npm run dev"},
		"a sleep":                        {agent, "sleep 600"},
	} {
		if grokHelpers(5374)(c.parent, c.line) {
			t.Errorf("%s: left out", name)
		}
	}
	processCommand = func(pid int) (string, error) { return "grok", nil }
	if grokHelpers(5374)("grok", own) {
		t.Error("a supervisor was left out when the agent's program could not be read")
	}
}

func TestARestartLeavesGrokBuildsAgentHostOutAndStillSeesAShellItLeftRunning(t *testing.T) {
	s, h, _, _ := newState(t)
	n, err := h.tree.AddAgentNode(tree.RootID, "gk", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRuntime, n.Process.TmuxPID = "grok", 5374
	dir := t.TempDir()
	grok := filepath.Join(dir, "grok")
	if err := os.WriteFile(grok, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	socket := "/Users/x/.grok/agent-host/daemon-5374.sock"
	table := "    1     0     1 10-00:00:00 /sbin/launchd\n" +
		" 5374  5368  5368 01:00:00 " + grok + "\n" +
		" 5924  5374  5924 59:00 " + grokSupervisorLine(socket, grok) + "\n" +
		" 5933  5924  5924 59:00 /h/.grok/runtime/x/node/bin/node /h/.grok/runtime/x/host-dist/bin/xai-grok-agent-host.cjs --listen unix://" + socket + "\n"
	t.Cleanup(claudecode.SetProcessTable(func() (string, error) { return table, nil }))
	if names, why := s.BackgroundCommands(5374); why != "" || len(names) != 0 {
		t.Fatalf("only its agent host runs: names %v why %q", names, why)
	}
	under := table + "21201  5933 21201 00:30 /bin/zsh -c IFS= builtin read -r -d '' __cursor_command\n21225 21201 21201 00:30 sleep 30\n"
	t.Cleanup(claudecode.SetProcessTable(func() (string, error) { return under, nil }))
	if names, why := s.BackgroundCommands(5374); why != "" || !reflect.DeepEqual(names, []string{"sleep"}) {
		t.Errorf("a shell command Grok Build runs under its node host: names %v why %q", names, why)
	}
	t.Cleanup(claudecode.SetProcessTable(func() (string, error) { return table, nil }))
	table += " 6000  5374  6000 30:00 sleep 600\n"
	if names, why := s.BackgroundCommands(5374); why != "" || !reflect.DeepEqual(names, []string{"sleep"}) {
		t.Errorf("a command beside its agent host: names %v why %q", names, why)
	}
	n.AgentRuntime = "claude"
	table = strings.Replace(table, " 6000  5374  6000 30:00 sleep 600\n", "", 1)
	if names, _ := s.BackgroundCommands(5374); len(names) != 1 {
		t.Errorf("a Claude agent's supervisor-shaped child was left out: %v", names)
	}
}
