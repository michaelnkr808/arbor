package agentsview

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

type otherProgramCase struct {
	id, pane, session, reply string
}

var otherProgramCases = []otherProgramCase{
	{programs.IDOpenCode, "%31", "oc", "Arbor can't tell when to type into OpenCode agents yet"},
	{programs.IDGrok, "%32", "gk", "Arbor can't tell when to type into Grok Build agents yet"},
	{programs.IDAntigravity, "%33", "ag2", "Arbor can't tell when to type into Antigravity agents yet"},
	{programs.IDMuse, "%34", "mu", "Arbor can't tell when to type into Muse Code agents yet"},
}

func otherProgramRig(t *testing.T, c otherProgramCase) (*answerRig, *fakeSidebar, programs.Kind) {
	t.Helper()
	r, fs := liveRig(t)
	k := programs.ByID(c.id)
	p := CodexPane{Name: c.session, PaneID: c.pane, Created: time.Now(), Runtime: k.Runtime}
	if k.IsOpenCode() {
		p.Runtime = ""
		r.s.agents.OpenCodePanes = []CodexPane{p}
	} else {
		r.s.agents.BasicPanes = []CodexPane{p}
	}
	r.s.agents.OtherOpen = true
	r.s.PointAgentsAt(k.RowKey(c.session))
	row, ok := r.s.CursorRow()
	if !ok || row.TmuxName != c.session {
		t.Fatalf("%s: cursor row %+v %v", k.Name, row, ok)
	}
	return r, fs, k
}

func TestEnterShowsTheAgentOfEveryProgramBesideTheList(t *testing.T) {
	for _, c := range otherProgramCases {
		r, fs, k := otherProgramRig(t, c)
		fs.outcome = tmuxdesk.Shown
		r.s.agentsEnter()
		if len(fs.toggles) != 1 {
			t.Errorf("%s: Enter asked for no show; notice %q", k.Name, r.h.notice)
			continue
		}
		if want := (tmuxdesk.Target{PaneID: c.pane, Session: c.session}); fs.toggles[0] != want || fs.programs[0] != k.Program {
			t.Errorf("%s: shown %+v as %q, want %+v as %q", k.Name, fs.toggles[0], fs.programs[0], want, k.Program)
		}
		if !strings.Contains(r.h.notice, "back to the list") {
			t.Errorf("%s: notice %q", k.Name, r.h.notice)
		}
	}
}

func TestReplyOnEveryOtherProgramIsStillRefusedWithTodaysWords(t *testing.T) {
	for _, c := range otherProgramCases {
		if c.id == programs.IDAntigravity || c.id == programs.IDOpenCode || c.id == programs.IDGrok || c.id == programs.IDMuse {
			continue
		}
		r, fs, k := otherProgramRig(t, c)
		for _, key := range []string{"r", "A"} {
			r.h.notice = ""
			r.s.answerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
			if r.h.notice != c.reply {
				t.Errorf("%s %s: notice %q, want %q", k.Name, key, r.h.notice, c.reply)
			}
			if r.s.agents.Answer.Reply.Open || r.s.agents.Answer.Mode.On {
				t.Errorf("%s %s: a box or answer mode opened", k.Name, key)
			}
		}
		row, _ := r.s.CursorRow()
		if _, why := r.s.answerTargetFor(row); why != c.reply {
			t.Errorf("%s: the typing target says %q, want %q", k.Name, why, c.reply)
		}
		if len(fs.toggles) != 0 {
			t.Errorf("%s: r or A showed the pane", k.Name)
		}
		if data, _ := os.ReadFile(r.log); strings.Contains(string(data), "send-keys") || strings.Contains(string(data), "paste-buffer") || strings.Contains(string(data), "load-buffer") {
			t.Errorf("%s: something was typed: %q", k.Name, data)
		}
	}
}

func TestEnterOnAnotherProgramWithNoPaneOrOnAnUnknownProgramStaysRefused(t *testing.T) {
	r, fs := liveRig(t)
	r.s.agents.BasicPanes = []CodexPane{{Name: "gk", Created: time.Now(), Runtime: programs.ByID(programs.IDGrok).Runtime}}
	r.s.agents.OtherOpen = true
	r.s.PointAgentsAt(programs.ByID(programs.IDGrok).RowKey("gk"))
	r.s.agentsEnter()
	if len(fs.toggles) != 0 || r.h.notice != "Arbor can't tell which pane that Grok Build agent is in" {
		t.Errorf("no pane id: toggles %d, notice %q", len(fs.toggles), r.h.notice)
	}
	if _, why := r.s.showTargetFor(Row{TmuxName: "x", AgentRow: ui.AgentRow{Runtime: "zzz"}}); why != programs.ByRuntime("zzz").Rule(programs.Reply).Reason {
		t.Errorf("an unknown program: %q", why)
	}
}
