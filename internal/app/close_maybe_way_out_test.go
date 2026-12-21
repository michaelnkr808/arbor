package app

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/autopilot"
)

func forgotStep(m *Model, cmd tea.Cmd) int {
	n := 0
	for _, msg := range messages(cmd) {
		if f, ok := msg.(closeForgotMsg); ok {
			n++
			m.Update(f)
			m.View()
		}
	}
	return n
}

func maybeMarks(t *testing.T, r *closeEnv) int {
	t.Helper()
	all, err := r.m.ws.CloseJournal()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range all {
		if e.MaybeSent {
			n++
		}
	}
	return n
}

func (r *closeEnv) leaveMaybeSent(t *testing.T, name string) {
	t.Helper()
	r.send.fail = autopilot.ErrMaybeSent
	selectAgent(t, r.m, name)
	colon(r.m, "close")
	closeStep(r.m, pressCmd(r.m, "y"))
	r.send.fail = nil
	if !strings.Contains(r.m.notice, "may have been typed") || maybeMarks(t, r) != 1 {
		t.Fatalf("no may-have-been-typed mark: %q", r.m.notice)
	}
}

func readyScreens(t *testing.T, r *closeEnv, screens ...string) {
	t.Helper()
	d, _ := autopilotDesk(t, screens...)
	was := closeReadyLook
	closeReadyLook = func(*Model) func(context.Context, autopilot.Target) error { return newAutopilotSender(d).ready }
	t.Cleanup(func() { closeReadyLook = was })
	r.m.closing.target = autopilotTestTarget
}

func TestAStuckWrapUpAsksAndYOnlyForgets(t *testing.T) {
	noCloseCommand(t)
	r := newCloseEnv(t)
	r.leaveMaybeSent(t, "spec")
	before := len(r.send.all())
	colon(r.m, "close spec")
	want := "spec: Arbor's wrap-up may have been typed into it before, and its conversation does not show it, so Arbor types nothing: look at its pane. y: it was not sent, so forget that (then :close it again); n or Esc leaves it as it is"
	if r.m.closing.phase != closeConfirm || !r.m.closing.forget || r.m.closePrompt() != want {
		t.Fatalf("phase %v forget %v prompt %q notice %q", r.m.closing.phase, r.m.closing.forget, r.m.closePrompt(), r.m.notice)
	}
	readyScreens(t, r, claudeEmpty)
	if n := forgotStep(r.m, pressCmd(r.m, "y")); n != 1 {
		t.Fatalf("%d forget answers; notice %q", n, r.m.notice)
	}
	note := "spec: forgot that Arbor's wrap-up may have been sent. :close it again to close it"
	if maybeMarks(t, r) != 0 || r.m.closing.phase != closeNone || r.m.notice != note {
		t.Fatalf("marks %d phase %v notice %q", maybeMarks(t, r), r.m.closing.phase, r.m.notice)
	}
	for i := 0; i < 4; i++ {
		r.clock.jump(time.Second)
		closeStep(r.m, pressCmd(r.m, "y"))
	}
	if len(r.send.all()) != before || r.m.closing.phase != closeNone {
		t.Fatalf("a held y went on: typed %v phase %v notice %q", r.send.all()[before:], r.m.closing.phase, r.m.notice)
	}
	colon(r.m, "close spec")
	if r.m.closing.phase != closeConfirm || r.m.closing.forget || !strings.Contains(r.m.closePrompt(), "Close spec? It runs Arbor's wrap-up") {
		t.Fatalf("no usual question: phase %v prompt %q notice %q", r.m.closing.phase, r.m.closePrompt(), r.m.notice)
	}
	r.clock.jump(time.Second)
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.m.closing.phase != closeWaiting || len(r.send.all()) != before+1 {
		t.Fatalf("phase %v sends %d notice %q", r.m.closing.phase, len(r.send.all())-before, r.m.notice)
	}
}

func TestAStuckCloseKeepsItsHintAndOffersY(t *testing.T) {
	r := newCloseEnv(t)
	r.leaveMaybeSent(t, "spec")
	colon(r.m, "close spec")
	p := r.m.closePrompt()
	if !r.m.closing.forget || !strings.Contains(p, "type /close there yourself for :close to pick it up") ||
		!strings.Contains(p, "y: it was not sent, so forget that (then :close it again; a /close you type there is no longer picked up); n or Esc leaves it as it is") {
		t.Fatalf("prompt %q notice %q", p, r.m.notice)
	}
	readyScreens(t, r, claudeEmpty)
	forgotStep(r.m, pressCmd(r.m, "y"))
	if maybeMarks(t, r) != 0 || r.m.closing.phase != closeNone || r.m.notice != "spec: forgot that /close may have been sent. :close it again to close it" {
		t.Fatalf("marks %d notice %q", maybeMarks(t, r), r.m.notice)
	}
}

func TestYKeepsTheMarkWhenThePaneIsNotReady(t *testing.T) {
	for name, screen := range map[string]string{
		"text in the box": claudeTyped("half a thought"),
		"working":         claudeEmpty + "✻ Working (3s · esc to interrupt)\n",
	} {
		t.Run(name, func(t *testing.T) {
			noCloseCommand(t)
			r := newCloseEnv(t)
			r.leaveMaybeSent(t, "spec")
			before := len(r.send.all())
			colon(r.m, "close spec")
			readyScreens(t, r, screen)
			forgotStep(r.m, pressCmd(r.m, "y"))
			if maybeMarks(t, r) != 1 || r.m.closing.phase != closeNone || len(r.send.all()) != before ||
				!strings.HasPrefix(r.m.notice, "Not forgotten: spec: Arbor keeps its note that Arbor's wrap-up may have been typed into it (") {
				t.Fatalf("marks %d phase %v notice %q", maybeMarks(t, r), r.m.closing.phase, r.m.notice)
			}
			colon(r.m, "close spec")
			if !r.m.closing.forget {
				t.Fatalf("the question did not come back: %q", r.m.notice)
			}
		})
	}
}

func TestYKeepsTheMarkWhenThePaneCannotBeRead(t *testing.T) {
	r := newCloseEnv(t)
	r.leaveMaybeSent(t, "spec")
	colon(r.m, "close spec")
	r.clock.jump(time.Second)
	forgotStep(r.m, pressCmd(r.m, "y"))
	if maybeMarks(t, r) != 1 || r.m.closing.phase != closeNone || !strings.HasPrefix(r.m.notice, "Not forgotten: spec: ") {
		t.Fatalf("marks %d notice %q", maybeMarks(t, r), r.m.notice)
	}
}

func TestNOrEscLeavesTheMark(t *testing.T) {
	for _, key := range []string{"n", "esc"} {
		t.Run(key, func(t *testing.T) {
			noCloseCommand(t)
			r := newCloseEnv(t)
			r.leaveMaybeSent(t, "spec")
			before := len(r.send.all())
			colon(r.m, "close spec")
			if !r.m.closing.forget {
				t.Fatalf("no question: %q", r.m.notice)
			}
			forgotStep(r.m, pressCmd(r.m, key))
			if r.m.closing.phase != closeNone || maybeMarks(t, r) != 1 || len(r.send.all()) != before {
				t.Fatalf("phase %v marks %d notice %q", r.m.closing.phase, maybeMarks(t, r), r.m.notice)
			}
			colon(r.m, "close spec")
			if !r.m.closing.forget {
				t.Fatalf("the question did not come back: %q", r.m.notice)
			}
		})
	}
}

func TestALandedCloseIsPickedUpWithoutTheQuestion(t *testing.T) {
	r := newCloseEnv(t)
	r.leaveMaybeSent(t, "spec")
	r.typedInto(t, "spec", closeLine)
	colon(r.m, "close spec")
	if r.m.closing.forget || r.m.closing.pick != pickWait || strings.Contains(r.m.closePrompt(), "it was not sent") {
		t.Fatalf("forget %v pick %v prompt %q", r.m.closing.forget, r.m.closing.pick, r.m.closePrompt())
	}
}

func TestALandedWrapUpIsPickedUpWithoutTheQuestion(t *testing.T) {
	noCloseCommand(t)
	r := newCloseEnv(t)
	r.leaveMaybeSent(t, "spec")
	r.typedInto(t, "spec", closeWrapUp(false, ""))
	colon(r.m, "close spec")
	if r.m.closing.forget || r.m.closing.pick != pickWait {
		t.Fatalf("forget %v pick %v prompt %q notice %q", r.m.closing.forget, r.m.closing.pick, r.m.closePrompt(), r.m.notice)
	}
}

func TestYKeepsTheMarkWhenTheWrapUpLandedMeanwhile(t *testing.T) {
	r := newCloseEnv(t)
	r.leaveMaybeSent(t, "spec")
	colon(r.m, "close spec")
	if !r.m.closing.forget {
		t.Fatalf("no question: %q", r.m.notice)
	}
	readyScreens(t, r, claudeEmpty)
	cmd := pressCmd(r.m, "y")
	r.typedInto(t, "spec", closeLine)
	forgotStep(r.m, cmd)
	if maybeMarks(t, r) != 1 || r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "its conversation shows it now") {
		t.Fatalf("marks %d notice %q", maybeMarks(t, r), r.m.notice)
	}
	colon(r.m, "close spec")
	if r.m.closing.pick != pickWait || r.m.closing.forget {
		t.Fatalf("pick %v prompt %q", r.m.closing.pick, r.m.closePrompt())
	}
}

func TestAProjectCloseSkipsAStuckAgent(t *testing.T) {
	r := newCloseEnv(t)
	r.leaveMaybeSent(t, "spec")
	r.m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(r.m, "close")
	if r.m.closeAll == nil {
		t.Fatalf("no pane: %q", r.m.notice)
	}
	for _, it := range r.m.closeAll.items {
		if it.name == "spec" {
			t.Fatal("spec is in the plan")
		}
	}
	found := false
	for _, s := range r.m.closeAll.skipped {
		if s.name == "spec" && strings.Contains(s.why, "run :close on that agent itself to say whether it was sent") {
			found = true
		}
	}
	if !found {
		t.Fatalf("skipped %+v", r.m.closeAll.skipped)
	}
	if r.m.closing.phase != closeNone || maybeMarks(t, r) != 1 {
		t.Fatalf("phase %v marks %d", r.m.closing.phase, maybeMarks(t, r))
	}
}

func TestAMarkForAnotherConversationNeverAsks(t *testing.T) {
	r := newCloseEnv(t)
	r.leaveMaybeSent(t, "spec")
	var all []fakeSession
	for _, name := range []string{"boss", "spec", "solo"} {
		s := fakeSession{ID: closeIDs[name], Name: name, Cwd: r.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-" + name}
		if name == "spec" {
			s.SessionID = "sess-cleared"
		}
		all = append(all, s)
	}
	r.listing(all...)
	r.poll(t)
	colon(r.m, "close spec")
	if r.m.closing.forget || strings.Contains(r.m.closePrompt(), "it was not sent") {
		t.Fatalf("asked about another conversation's mark: %q", r.m.closePrompt())
	}
}
