package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestARealTmuxSaysWhichAgentsWindowChanged(t *testing.T) {
	_, socket, run := wTmux(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "codex")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho ready\nwhile [ ! -e \"$1\" ]; do sleep 0.05; done\necho changed\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"still", "moves"} {
		run("new-session", "-d", "-s", name, "-x", "80", "-y", "20", script, filepath.Join(dir, name))
	}
	desk := tmuxdesk.New()
	desk.Socket = socket
	active := func() map[string]int64 {
		t.Helper()
		panes, err := desk.CodexPanes(context.Background())
		if err != nil || len(panes) != 2 {
			t.Fatalf("panes %+v, %v", panes, err)
		}
		out := map[string]int64{}
		for _, p := range panes {
			out[p.Session] = p.Active
		}
		return out
	}
	time.Sleep(2 * time.Second)
	before := active()
	if err := os.WriteFile(filepath.Join(dir, "moves"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); active()["moves"] == before["moves"]; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the window that changed still says %d", before["moves"])
		}
	}
	if now := active(); now["still"] != before["still"] || before["still"] == 0 {
		t.Errorf("the window nothing happened in went from %d to %d", before["still"], now["still"])
	}
}

func TestARealTmuxKeepsWhoAShownAgentIs(t *testing.T) {
	_, socket, run := wTmux(t)
	s, _, _, _ := newState(t)
	script := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	run("new-session", "-d", "-s", "cx", "-x", "80", "-y", "20", script)
	pane := run("list-panes", "-t", "=cx:", "-F", "#{pane_id}")
	desk := tmuxdesk.New()
	desk.Socket = socket
	look := func() CodexPane {
		t.Helper()
		codex, _, _ := askAllPanes(context.Background(), desk, s.host.Workspace())
		if len(codex.Panes) != 1 || codex.Panes[0].proc <= 1 {
			t.Fatalf("panes %+v", codex.Panes)
		}
		return codex.Panes[0]
	}
	own := look()
	run("split-window", "-d", "-t", "=cx:", "sleep", "600")
	run("join-pane", "-d", "-h", "-s", pane, "-t", "=keeper:")
	shown := look()
	if shown.Name != "keeper" || shown.Created.Equal(own.Created) {
		t.Fatalf("the pane did not move into the other session: %+v", shown)
	}
	if shown.who() != own.who() {
		t.Errorf("shown beside Arbor it is %q, in its own session %q", shown.who(), own.who())
	}
	run("respawn-pane", "-k", "-t", pane, script)
	if again := look(); again.who() == own.who() {
		t.Errorf("a new process in the pane is still %q", again.who())
	}
}
