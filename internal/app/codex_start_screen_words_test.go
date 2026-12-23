package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func codexStartCapture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../agentsview/testdata/codex/" + name + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCloseOnACodexStartScreenSaysItWaitsOnAStartupQuestion(t *testing.T) {
	for _, screen := range []string{"trust-0.179", "signin-0.179", "update-source"} {
		t.Setenv("CODEX_HOME", t.TempDir())
		e := newDeskEnv(t)
		canStart(e.m)
		wt := filepath.Join(e.ws.Home(), "worktrees", e.a.ID, "wt-cx")
		if err := os.MkdirAll(wt, 0o755); err != nil {
			t.Fatal(err)
		}
		e.m.Update(agentsview.AgentStartedMsg{Name: "wt-cx", Requested: "wt-cx", Runtime: tree.RuntimeCodex, Program: tmuxdesk.ProgramCodex, ProjectID: e.a.ID,
			Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/wt-cx", Base: "main", Title: "branch: wt-cx", Pane: "%1", PID: 71000, Start: listedStart, Server: "wt-cx"}})
		e.m.agents.Inner().Polling = false
		e.setSessions("wt-cx")
		e.setPanes(codexPaneLineIn("wt-cx", "%1", wt))
		setCapture(t, codexStartCapture(t, screen))
		e.listing()
		for range 3 {
			e.poll(t)
		}
		selectAgent(t, e.m, "wt-cx")
		colon(e.m, "close")
		if want := "Not closed: wt-cx: waiting on a startup question"; e.m.notice != want {
			t.Errorf("%s: %q", screen, e.m.notice)
		}
	}
}

func TestAHandStartedCodexOnAStartScreenSaysWhatItAsks(t *testing.T) {
	for screen, asks := range map[string]string{
		"trust-0.179":   "Codex asks whether you trust this folder",
		"signin-0.179":  "Codex is asking you to sign in",
		"update-source": "Codex is offering an update",
	} {
		e := newDeskEnv(t)
		e.setSessions("cx-hand")
		e.setPanes(codexPaneLine("cx-hand", e.a.Path))
		e.listing()
		setCapture(t, codexStartCapture(t, screen))
		e.poll(t)
		selectAgent(t, e.m, "cx-hand")
		d := e.m.oneDetail()
		if d == nil || !strings.Contains(d.Note, asks+". Answer it in its pane.") {
			t.Errorf("%s: %+v", screen, d)
		}
	}
}
