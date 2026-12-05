package agentsview

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// fakeSidebar records what the view asked of the live view and answers as a
// test says.
type fakeSidebar struct {
	toggles      []tmuxdesk.Target
	programs     []string
	outcome      tmuxdesk.Outcome
	err          error
	hides        int
	hideErr      error // what Hide returns
	restores     int
	restored     int
	sizeRestores int
	origins      map[string]string
	// Focus and the attach split.
	focuses   int
	focusErr  error
	labels    []string // each SetLabel
	attaches  []string // "<claude path> <id>" for each OpenAttach
	attachOut tmuxdesk.Outcome
	attachErr error
	attachID  string // AttachShown
}

func (f *fakeSidebar) Toggle(_ context.Context, t tmuxdesk.Target, program string) (tmuxdesk.Outcome, error) {
	f.toggles = append(f.toggles, t)
	f.programs = append(f.programs, program)
	return f.outcome, f.err
}
func (f *fakeSidebar) Focus(context.Context) error { f.focuses++; return f.focusErr }
func (f *fakeSidebar) SetLabel(_ context.Context, label string) error {
	f.labels = append(f.labels, label)
	return nil
}
func (f *fakeSidebar) OpenAttach(_ context.Context, claudePath, id string) (tmuxdesk.Outcome, error) {
	f.attaches = append(f.attaches, claudePath+" "+id)
	return f.attachOut, f.attachErr
}
func (f *fakeSidebar) Hide(context.Context) error { f.hides++; return f.hideErr }
func (f *fakeSidebar) RestoreMarked(context.Context) (int, error) {
	f.restores++
	return f.restored, nil
}
func (f *fakeSidebar) AttachShown() string                  { return f.attachID }
func (f *fakeSidebar) Origins() map[string]string           { return f.origins }
func (f *fakeSidebar) Widen(context.Context) error          { return nil }
func (f *fakeSidebar) Size(context.Context, int, int) error { return nil }
func (f *fakeSidebar) Restore(context.Context) error        { return nil }
func (f *fakeSidebar) RestoreSize(context.Context) error    { f.sizeRestores++; return nil }

// liveRig is the answer rig (one Claude agent "ag" in pane %7, pid 4242, Arbor
// in session "arbor") with a fake live view and Arbor inside tmux.
func liveRig(t *testing.T) (*answerRig, *fakeSidebar) {
	t.Helper()
	r := newAnswerRig(t, idleClaudeScreen)
	r.s.desk.Getenv = func(name string) string {
		if name == "TMUX" {
			return "/tmp/tmux-1/test,1,0"
		}
		return ""
	}
	fs := &fakeSidebar{}
	r.s.sidebar = fs
	return r, fs
}

func TestVShowsTheAgentUnderTheCursor(t *testing.T) {
	r, fs := liveRig(t)
	fs.outcome = tmuxdesk.Shown
	if cmd := r.s.agentsEnter(); cmd != nil {
		t.Fatalf("v: cmd %v", cmd != nil)
	}
	if len(fs.toggles) != 1 {
		t.Fatalf("Toggle calls = %d; notice %q", len(fs.toggles), r.h.notice)
	}
	want := tmuxdesk.Target{PaneID: "%7", Session: "ag", PID: 4242}
	if fs.toggles[0] != want || fs.programs[0] != tmuxdesk.ProgramClaude {
		t.Errorf("target %+v program %q, want %+v claude", fs.toggles[0], fs.programs[0], want)
	}
	if !strings.Contains(r.h.notice, "back to the list") {
		t.Errorf("notice = %q", r.h.notice)
	}
	if len(r.h.logs) != 1 || !strings.HasPrefix(r.h.logs[0], "live view: showed ") {
		t.Errorf("logs = %q", r.h.logs)
	}

	fs.outcome = tmuxdesk.PutBack
	r.s.agentsEnter()
	if !strings.Contains(r.h.notice, "back where it came from") || len(fs.toggles) != 2 {
		t.Errorf("v again: notice %q, calls %d", r.h.notice, len(fs.toggles))
	}
	if len(r.h.logs) != 2 || !strings.HasPrefix(r.h.logs[1], "live view: put back ") {
		t.Errorf("logs = %q", r.h.logs)
	}
}

func TestVOutsideTmuxSaysHowToStart(t *testing.T) {
	r, fs := liveRig(t)
	r.s.desk.Getenv = func(string) string { return "" }
	r.s.agentsEnter()
	if want := "start Arbor inside tmux for the live view (tmux new -s desk, then arbor)"; r.h.notice != want {
		t.Errorf("notice = %q, want %q", r.h.notice, want)
	}
	if len(fs.toggles) != 0 {
		t.Error("asked for the live view outside tmux")
	}
}

func TestVRefusesWhatCannotBeShown(t *testing.T) {
	t.Run("Arbor's own session", func(t *testing.T) {
		r, fs := liveRig(t)
		r.s.agents.OwnSession = "ag"
		r.s.agentsEnter()
		if len(fs.toggles) != 0 || !strings.Contains(r.h.notice, "Arbor runs in") {
			t.Errorf("toggles %d notice %q", len(fs.toggles), r.h.notice)
		}
	})
	t.Run("a terminal that is not in tmux", func(t *testing.T) {
		r, fs := liveRig(t)
		r.s.agents.TmuxNames, r.s.agents.TmuxPanes = map[string]string{}, map[string]string{}
		r.s.agentsEnter()
		if len(fs.toggles) != 0 || r.h.notice == "" {
			t.Errorf("toggles %d notice %q", len(fs.toggles), r.h.notice)
		}
	})
	t.Run("a background session", func(t *testing.T) {
		r, fs := liveRig(t)
		bg := session("bg1", claudecode.StateWorking)
		place(r.s, nil, bg)
		r.selectFirst(t)
		r.s.agentsEnter()
		if len(fs.toggles) != 0 || r.h.notice == "" {
			t.Errorf("toggles %d notice %q", len(fs.toggles), r.h.notice)
		}
	})
	t.Run("a heading", func(t *testing.T) {
		// Enter on a heading is never shown itself: it goes to the best agent
		// under it (agentsEnterHeading), so exactly that one agent is shown.
		r, fs := liveRig(t)
		r.s.agents.Cursor, r.s.agents.CursorKey = 0, r.s.AgentRows()[0].Key
		r.s.agentsEnter()
		if len(fs.toggles) != 1 || fs.toggles[0].Session != "ag" {
			t.Errorf("toggles %+v, want only the agent under the heading", fs.toggles)
		}
	})
	t.Run("the live view says no", func(t *testing.T) {
		r, fs := liveRig(t)
		fs.err = tmuxdesk.ErrNotAgent
		r.s.agentsEnter()
		if !strings.Contains(r.h.notice, "isn't running the agent any more") {
			t.Errorf("notice = %q", r.h.notice)
		}
		fs.err = errors.New("no space for a new pane")
		r.s.agentsEnter()
		if !strings.Contains(r.h.notice, "Couldn't show it beside Arbor") || !strings.Contains(r.h.notice, "no space") {
			t.Errorf("notice = %q", r.h.notice)
		}
		if len(r.h.logs) != 0 {
			t.Errorf("a refusal was logged as a show: %q", r.h.logs)
		}
	})
}

// While an agent is shown beside Arbor, A and r say so instead of the
// misleading "not running the agent" refusal, and type nothing.
func TestAnsweringAShownAgentSaysItIsOpenBeside(t *testing.T) {
	r, fs := liveRig(t)
	fs.origins = map[string]string{"%7": "ag"}
	r.seePrompt(permScreen)
	r.key("A")
	if r.h.notice != "It's open beside Arbor: type in it directly" || r.s.agents.Answer.Mode.On {
		t.Errorf("A: notice %q, mode %v", r.h.notice, r.s.agents.Answer.Mode.On)
	}
	r.h.notice = ""
	if cmd, _ := r.key("r"); cmd != nil || r.h.notice != "It's open beside Arbor: type in it directly" {
		t.Errorf("r: notice %q", r.h.notice)
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
	if _, why := r.s.leadTarget("s1"); why != "It's open beside Arbor: type in it directly" {
		t.Errorf("leadTarget: %q", why)
	}
	// Not shown: the old behaviour.
	fs.origins = nil
	r.h.notice = ""
	r.key("A")
	if !r.s.agents.Answer.Mode.On {
		t.Errorf("A did not start answer mode when nothing is shown; notice %q", r.h.notice)
	}
}

// A fold's summary goes to its parent even while the parent is shown beside
// Arbor.
// Nobody types it by hand, so "type in it directly" is no answer; tmuxdesk
// accepts the shown pane by its @arbor-origin mark.
func TestSendToAgentTypesIntoAnAgentShownBeside(t *testing.T) {
	r, fs := liveRig(t)
	fs.origins = map[string]string{"%7": "ag"}
	r.setScreens(t, "_7", idleClaudeScreen, typedClaude("Fold of x: done"))
	cmd, ok := r.s.SendToAgent("claude:s1", "Fold of x: ", "done")
	if !ok {
		t.Fatalf("refused a shown parent: %q", r.h.notice)
	}
	r.run(t, cmd)
	pasted := false
	for _, c := range r.typed() {
		pasted = pasted || strings.Contains(c, "Fold of x: done")
	}
	if !pasted {
		t.Errorf("the summary was not typed into the shown parent: %q", r.typed())
	}
}

func TestRightPaneHintNamesEnterAndTheWayBack(t *testing.T) {
	r, _ := liveRig(t)
	d := r.s.tmuxDetail(ui.ClaudeDetail{}, claudecode.Session{ID: "s1"}, "ag")
	for _, want := range []string{"Enter shows it beside Arbor", "Enter again puts it back", "prefix ← returns to this list"} {
		if !strings.Contains(d.Hint, want) {
			t.Errorf("hint = %q, want it to contain %q", d.Hint, want)
		}
	}
	if strings.Contains(d.Hint, "twice") || strings.Contains(d.Hint, "switches") {
		t.Errorf("the old jump is still described: %q", d.Hint)
	}
	row, _ := r.s.CursorRow()
	if got := r.s.UnlistedDetail(Row{Name: row.Name, TmuxName: "x"}).Hint; !strings.Contains(got, "Enter shows it beside Arbor") {
		t.Errorf("unlisted hint = %q", got)
	}
}

func TestVOnACodexAgentChecksByProgram(t *testing.T) {
	r, fs := liveRig(t)
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	a.CodexPanes = []CodexPane{{Name: "cx", State: CodexIdle, PaneID: "%9", Path: "/w"}}
	r.selectFirst(t)
	fs.outcome = tmuxdesk.Shown
	r.s.agentsEnter()
	want := tmuxdesk.Target{PaneID: "%9", Session: "cx"}
	if len(fs.toggles) != 1 || fs.toggles[0] != want || fs.programs[0] != tmuxdesk.ProgramCodex {
		t.Errorf("toggles %+v programs %q", fs.toggles, fs.programs)
	}
}

func TestLiveRecoverAndQuit(t *testing.T) {
	r, fs := liveRig(t)
	fs.restored = 1
	r.s.RecoverLive()
	if fs.restores != 1 || !strings.Contains(r.h.notice, "Put back") {
		t.Errorf("restores %d notice %q", fs.restores, r.h.notice)
	}
	r.s.PutBackLive()
	r.s.PutBackLive() // quitting twice is harmless
	if fs.hides != 2 {
		t.Errorf("hides = %d", fs.hides)
	}
	// With no tmux at all, both do nothing.
	bare := &State{}
	bare.RecoverLive()
	bare.PutBackLive()
}

func TestShownAgentKeepsItsOwnSessionInThePoll(t *testing.T) {
	msg := ClaudePollMsg{
		Tmux:  tmuxResult{Names: map[string]string{"s1": "arbor", "s2": "other"}, Panes: map[string]string{"s1": "%7", "s2": "%8"}},
		Codex: CodexResult{Panes: []CodexPane{{Name: "arbor", PaneID: "%9"}, {Name: "x", PaneID: "%10"}}},
	}
	applyShown(&msg, map[string]string{"%7": "ag", "%9": "cx"})
	if msg.Tmux.Names["s1"] != "ag" || msg.Tmux.Names["s2"] != "other" {
		t.Errorf("names = %v", msg.Tmux.Names)
	}
	if msg.Codex.Panes[0].Name != "cx" || msg.Codex.Panes[1].Name != "x" {
		t.Errorf("codex = %+v", msg.Codex.Panes)
	}
	applyShown(&msg, nil) // nothing shown: nothing changes
	if msg.Tmux.Names["s1"] != "ag" {
		t.Error("applyShown with nothing shown changed the names")
	}
}

func TestRealSidebarIsMadeWithTheDesk(t *testing.T) {
	s := &State{}
	s.EnableDesk(nil)
	if s.sidebar != nil {
		t.Error("no desk, no live view")
	}
	d := tmuxdesk.New()
	d.Timeout = time.Second
	s.EnableDesk(d)
	if s.sidebar == nil {
		t.Error("a desk should bring a live view")
	}
}
