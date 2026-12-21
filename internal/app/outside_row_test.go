package app

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
)

// outsideHandLine is the one-screen line of an agent found running in tmux
// that Arbor did not start ("hand"), at 120 columns: the line main 4341d7cd
// draws, with no "outside" word after the name (that mark was never drawn;
// only a saved record's row shows its program's word).
const outsideHandLine = "│▎F ○ hand ✻                        idle"

func TestAnOutsideClaudeRowLooksAsOnMain(t *testing.T) {
	e := newDeskEnv(t)
	web := e.a
	m := e.m
	e.inTmux(t, "arbor")
	t.Setenv("HOME", e.userHome)
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	const pid, start, sid = 7400, "Sat Nov 28 10:00:00 2026", "sess-hand"
	cards := t.TempDir()
	card := `{"pid":7400,"sessionId":"` + sid + `","cwd":"` + web.Path + `","procStart":"` + start +
		`","kind":"interactive","tmux":"hand:@1.%74","status":"idle"}`
	if err := os.WriteFile(filepath.Join(cards, "7400.json"), []byte(card), 0o600); err != nil {
		t.Fatal(err)
	}
	m.agents.SetOutsideOps(cards, func(p int) (string, error) {
		if p == pid {
			return start, nil
		}
		return "", os.ErrNotExist
	}, func(int, syscall.Signal) error { return nil })
	real, err := filepath.EvalSymlinks(web.Path)
	if err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(e.userHome, ".claude", "projects", crew.Slug(real), sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.procs[pid] = 1
	e.setPanes("7400\thand\t%74\t" + web.Path + "\t")
	e.listing(fakeSession{ID: "ag000074", Name: "hand", Cwd: web.Path, State: "idle", Status: "idle", PID: pid, SessionID: sid})
	e.poll(t)
	selectAgent(t, m, "hand")
	if row, _ := m.agents.CursorRow(); row.Outside == nil {
		t.Fatalf("the hand agent is not outside: %+v", row)
	}
	m.showViewRaw(common.ViewAgents)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	line := ""
	for _, l := range strings.Split(oneScreenText(m), "\n") {
		if strings.Contains(l, " hand ") && strings.Contains(l, "○") {
			line, _, _ = strings.Cut(l, "││") // the list pane only
			line = strings.TrimRight(line, " ")
			break
		}
	}
	if line != outsideHandLine {
		t.Errorf("the outside agent's line is not main's:\ngot  %q\nwant %q", line, outsideHandLine)
	}
}
