package agentsview

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func openCodeCase() otherProgramCase {
	for _, c := range otherProgramCases {
		if c.id == programs.IDOpenCode {
			return c
		}
	}
	return otherProgramCase{}
}

func TestReplyOnAnOpenCodeRowTargetsItsOwnPane(t *testing.T) {
	c := openCodeCase()
	r, _, k := otherProgramRig(t, c)
	row, _ := r.s.CursorRow()
	got, why := r.s.answerTargetFor(row)
	if why != "" {
		t.Fatalf("refused: %q", why)
	}
	if got.Program != k.Program || got.Pane != (tmuxdesk.Target{PaneID: c.pane, Session: c.session}) {
		t.Errorf("target %+v, want pane %s of %s as %q", got, c.pane, c.session, k.Program)
	}
}

func TestAOnAnOpenCodeRowSaysItsQuestionsAreAnsweredInItsPane(t *testing.T) {
	r, fs, _ := otherProgramRig(t, openCodeCase())
	r.s.answerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("A")})
	if r.h.notice != "Arbor never answers OpenCode's questions; answer them in its pane" {
		t.Errorf("notice %q", r.h.notice)
	}
	if r.s.agents.Answer.Mode.On || len(fs.toggles) != 0 {
		t.Errorf("A opened answer mode or showed the pane")
	}
	if data, _ := os.ReadFile(r.log); strings.Contains(string(data), "send-keys") || strings.Contains(string(data), "paste-buffer") {
		t.Errorf("something was typed: %q", data)
	}
}
