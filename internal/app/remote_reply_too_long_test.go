package app

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestARemoteReplyTooLongForItsProgramStaysInTheBox(t *testing.T) {
	for id, takes := range map[string]string{
		programs.IDClaudeCode:  "Claude Code takes 10,000",
		programs.IDCodex:       "Codex takes 2,000",
		programs.IDOpenCode:    "OpenCode takes 10,000",
		programs.IDGrok:        "Grok Build takes 10,000",
		programs.IDAntigravity: "Antigravity takes 2,000",
		programs.IDMuse:        "Muse Code takes 2,000",
	} {
		k := programs.ByID(id)
		t.Run(k.Name, func(t *testing.T) {
			g := newGuardScene(t, false)
			stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) { return machines.ActResult{}, errors.New("no") })
			g.pressOn(t, alphaRow, "r")
			g.m.remote.program = k.Program
			text := strings.Repeat("a", 20000)
			g.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
			screen := strings.Join(strings.Fields(ansi.Strip(strings.Join(g.m.remoteLines(60), " "))), " ")
			if !strings.Contains(screen, "20,000 characters, "+takes) {
				t.Errorf("the box says %q", screen[max(0, len(screen)-200):])
			}
			if !strings.Contains(ansi.Strip(g.m.View()), "Too long, so Enter sends nothing") {
				t.Errorf("not on screen:\n%s", ansi.Strip(g.m.View()))
			}
			g.pressOn(t, alphaRow, "enter")
			if !g.m.remote.open() || g.m.remote.area().Value() != text || !strings.Contains(g.m.notice, takes) || len(stub.sent()) != 0 {
				t.Errorf("open %v, %d characters, notice %q, sent %d", g.m.remote.open(), len(g.m.remote.area().Value()), g.m.notice, len(stub.sent()))
			}
		})
	}
}

func TestARemoteRowsProgramSetsTheLimit(t *testing.T) {
	g := newGuardScene(t, false)
	g.pressOn(t, alphaRow, "r")
	row, ok := g.m.agents.CursorRow()
	if !ok || g.m.remote.program != programs.ByRuntime(row.Runtime).Program || g.m.remote.program == "" {
		t.Errorf("program %q of row %+v", g.m.remote.program, row)
	}
}
