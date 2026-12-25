package agentsview

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func newKeptRig(t *testing.T, k programs.Kind) *listRig {
	t.Helper()
	r := newListRig(t, k)
	second := func(panes []CodexPane) []CodexPane {
		p := panes[0]
		p.Name, p.PaneID = "bo", "%8"
		return append(panes, p)
	}
	switch {
	case k.IsClaudeCode():
		s := r.msg.Sessions[0]
		s.ID, s.Name, s.SessionID, s.PID = "s2", "s2", "conv-2", 4343
		r.msg.Sessions = []claudecode.Session{r.msg.Sessions[0], s}
		r.msg.Groups["s2"] = r.msg.Groups["s1"]
		r.msg.Tmux.Names["s2"], r.msg.Tmux.Panes["s2"] = "bo", "%8"
	case k.IsCodex():
		r.msg.Codex.Panes = second(r.msg.Codex.Panes)
	case k.IsOpenCode():
		r.msg.OpenCode.Panes = second(r.msg.OpenCode.Panes)
	default:
		r.msg.Basic.Panes = second(r.msg.Basic.Panes)
	}
	r.msg.Tmux.Live["bo"] = true
	r.polls(t, 1, true, true)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tsh\t100\tsh")
	return r
}

func (r *listRig) on(t *testing.T, name string) {
	t.Helper()
	for i, row := range r.s.AgentRows() {
		if row.TmuxName == name {
			r.s.agents.Cursor, r.s.agents.CursorKey = i, row.Key
			return
		}
	}
	t.Fatalf("no row %s", name)
}

func (r *listRig) box(t *testing.T, name string) string {
	t.Helper()
	r.on(t, name)
	screen := map[string]string{
		programs.IDClaudeCode:  idleClaudeScreen,
		programs.IDCodex:       "  gpt\n\n› \x1b[2mAsk Codex to do anything\x1b[0m\n\n  ? for shortcuts\n",
		programs.IDOpenCode:    openCodeScreen(t, "idle-120"),
		programs.IDGrok:        grokRealScreen(t, "idle-empty"),
		programs.IDAntigravity: agyIdleBox(t),
		programs.IDMuse:        museScreen(t, "home-empty-120"),
	}[r.k.ID]
	r.setScreens(t, map[string]string{"ag": "_7", "bo": "_8"}[name], screen)
	r.openBox(t)
	return r.value()
}

func (r *listRig) enter(t *testing.T, text string) tea.Cmd {
	t.Helper()
	r.s.agents.Answer.Reply.Input.SetValue(text)
	cmd, _ := r.key("enter")
	r.s.NoteUserInput()
	return cmd
}

func (r *listRig) refuse(t *testing.T, name, text string) {
	t.Helper()
	r.box(t, name)
	r.run(t, r.enter(t, text))
	if r.s.ReplyOpen() || !strings.Contains(r.h.notice, "r on "+r.s.agents.Answer.Kept.Who.shownName()+" brings") {
		t.Fatalf("%s: open %v, notice %q", name, r.s.ReplyOpen(), r.h.notice)
	}
}

func (r *listRig) unsent() []string {
	var texts []string
	for _, u := range r.s.UnsentTexts(true) {
		texts = append(texts, u.Text)
	}
	slices.Sort(texts)
	return texts
}

func eachKeptRig(t *testing.T, run func(t *testing.T, r *listRig)) {
	t.Helper()
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) { run(t, newKeptRig(t, k)) })
	}
}

func TestARefusedReplyStaysWhenOneToAnotherAgentIsRefusedToo(t *testing.T) {
	eachKeptRig(t, func(t *testing.T, r *listRig) {
		r.refuse(t, "ag", "for ag")
		r.refuse(t, "bo", "for bo")
		if got := r.unsent(); !slices.Equal(got, []string{"for ag", "for bo"}) {
			t.Fatalf("not sent: %q", got)
		}
		for _, name := range []string{"ag", "bo"} {
			if got := r.box(t, name); got != "for "+name || r.h.notice != "Your message is back in the box" {
				t.Errorf("r on %s: box %q, notice %q", name, got, r.h.notice)
			}
			r.key("esc")
			if r.h.notice != "Nothing sent" {
				t.Errorf("Esc on %s: %q", name, r.h.notice)
			}
		}
		if got := r.unsent(); len(got) != 0 || r.arrived() != 0 {
			t.Errorf("left %q, typed %d", got, r.arrived())
		}
	})
}

func TestTwoRefusedRepliesToOneAgentAreBothKept(t *testing.T) {
	eachKeptRig(t, func(t *testing.T, r *listRig) {
		r.box(t, "ag")
		first := r.enter(t, "one")
		r.box(t, "ag")
		r.run(t, first)
		if !r.s.ReplyOpen() || r.value() != "" {
			t.Fatalf("the open box took the refused text: %q", r.value())
		}
		r.run(t, r.enter(t, "two"))
		name := r.s.agents.Answer.Kept.Who.shownName()
		if want := "Your 2 messages to " + name + " are kept: r on " + name + " brings them back, newest first"; !strings.Contains(r.h.notice, want) {
			t.Errorf("notice %q, want %q in it", r.h.notice, want)
		}
		if got := r.unsent(); !slices.Equal(got, []string{"one", "two"}) {
			t.Fatalf("not sent: %q", got)
		}
		if got := r.box(t, "ag"); got != "two" || r.h.notice != "Your message is back in the box; 1 more message to "+name+" is kept, r again after this one" {
			t.Errorf("r: box %q, notice %q", got, r.h.notice)
		}
		r.key("esc")
		if want := "Nothing sent. Another message to " + name + " is kept: r on " + name + " brings it back"; r.h.notice != want {
			t.Errorf("Esc: %q, want %q", r.h.notice, want)
		}
		if got := r.box(t, "bo"); got != "" {
			t.Errorf("another agent got %q", got)
		}
		r.key("esc")
		if got := r.box(t, "ag"); got != "one" || r.h.notice != "Your message is back in the box" {
			t.Errorf("r again: box %q, notice %q", got, r.h.notice)
		}
		if r.arrived() != 0 {
			t.Errorf("typed %d times", r.arrived())
		}
	})
}

func TestAKeptReplyIsNotOfferedToAnotherProgramUnderTheSameName(t *testing.T) {
	eachKeptRig(t, func(t *testing.T, r *listRig) {
		r.refuse(t, "ag", "for ag")
		for _, other := range programs.All() {
			if other.ID != r.k.ID {
				r.s.agents.Answer.Kept.Who.Program = other.Program
				break
			}
		}
		if got := r.box(t, "ag"); got != "" || !strings.Contains(r.h.notice, "stays kept, not for this one") {
			t.Errorf("box %q, notice %q", got, r.h.notice)
		}
		if got := r.unsent(); !slices.Equal(got, []string{"for ag"}) {
			t.Errorf("not sent: %q", got)
		}
	})
}

func TestAHalfWrittenReplyIsKeptWhenTheCursorLeavesItsAgent(t *testing.T) {
	eachKeptRig(t, func(t *testing.T, r *listRig) {
		r.box(t, "ag")
		r.s.agents.Answer.Reply.Input.SetValue("half")
		r.on(t, "bo")
		r.key("x")
		if r.s.ReplyOpen() || !strings.Contains(r.h.notice, "Your message is kept: r on ") {
			t.Fatalf("open %v, notice %q", r.s.ReplyOpen(), r.h.notice)
		}
		if got := r.box(t, "ag"); got != "half" {
			t.Errorf("r: %q", got)
		}
	})
}

func TestMessagesOfTwoProjectSendsAreAllKept(t *testing.T) {
	eachKeptRig(t, func(t *testing.T, r *listRig) {
		r.on(t, "ag")
		who, why := r.s.answerTargetFor(r.cursor(t))
		if why != "" {
			t.Fatal(why)
		}
		for _, text := range []string{"first round", "second round"} {
			r.s.finishProjectRun(&projectRun{id: "p", name: "p", text: text, total: 1, skips: []projectSkip{{name: "ag", why: "gone", who: who}}})
		}
		r.s.keepProjectText("p", "for all of p")
		r.s.keepProjectText("q", "for all of q")
		if got := r.unsent(); !slices.Equal(got, []string{"first round", "for all of p", "for all of q", "second round"}) {
			t.Fatalf("not sent: %q", got)
		}
		for _, want := range []string{"second round", "first round"} {
			if got := r.box(t, "ag"); got != want {
				t.Errorf("r: %q, want %q", got, want)
			}
			r.key("esc")
		}
	})
}

func TestAKeptReplyBesideAHeldMessageSaysWhenItComesBack(t *testing.T) {
	eachKeptRig(t, func(t *testing.T, r *listRig) {
		r.refuse(t, "ag", "for ag")
		r.put(t, "held")
		r.s.agents.Answer.Held.All = r.heldFile(t)
		r.on(t, "ag")
		r.key("r")
		if r.value() != r.text || !strings.Contains(r.h.notice, "1 message not sent before is kept too: r again once this one is sent or dropped") {
			t.Errorf("box %q, notice %q", r.value(), r.h.notice)
		}
		if got := r.unsent(); !slices.Equal(got, []string{"for ag"}) {
			t.Errorf("not sent: %q", got)
		}
	})
}
