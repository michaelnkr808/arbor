package agentsview

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *answerRig) runAll(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for n := 0; len(queue) > 0 && n < 40; n++ {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case heldMsg:
			queue = append(queue, r.s.handleHeld(msg))
			r.s.agents.Answer.Held.reading = msg.kind == heldTried
		}
	}
	r.s.agents.Answer.Held.reading = false
}

func passesIn(t *testing.T, r *answerRig, project string) []workspace.Delivered {
	t.Helper()
	got, err := r.h.ws.ReadDelivered(project)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestArborSendIsRecordedOnlyOnceItWasReallyDelivered(t *testing.T) {
	r, now := heldRig(t)
	project := r.cursor(t).ProjectID
	m := r.postMail(t, project, "please run the tests", *now)
	r.setScreens(t, "_7", workingClaudeScreen)
	r.runAll(t, r.s.heldTick())
	if got := passesIn(t, r, project); len(got) != 0 {
		t.Fatalf("recorded before it was delivered: %+v", got)
	}
	want := MailText("lead", "please run the tests")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude(want))
	r.s.agents.Answer.Held.tried = map[string]time.Time{}
	r.runAll(t, r.s.heldTick())
	if len(r.typed()) != 2 {
		t.Fatalf("typed %q", r.typed())
	}
	got := passesIn(t, r, project)
	if len(got) != 1 || got[0].From != "lead" || got[0].To != "ag" || got[0].At.Before(m.At.Add(-time.Second)) {
		t.Fatalf("recorded %+v", got)
	}
	b, _ := os.ReadFile(r.h.ws.DeliveredPath(project))
	if strings.Contains(string(b), "run the tests") {
		t.Errorf("the message's text stayed on disk: %s", b)
	}
}

func TestAMessageOfYourOwnIsNotRecordedAsAPass(t *testing.T) {
	r, _ := heldRig(t)
	project := r.cursor(t).ProjectID
	r.hold(t, "look at the tests")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("look at the tests"))
	r.runAll(t, r.s.heldTick())
	if len(r.typed()) != 2 {
		t.Fatalf("typed %q", r.typed())
	}
	if got := passesIn(t, r, project); len(got) != 0 {
		t.Errorf("recorded %+v", got)
	}
}

func TestARecordThatCannotBeWrittenNeverStopsTheMessage(t *testing.T) {
	r, now := heldRig(t)
	project := r.cursor(t).ProjectID
	r.postMail(t, project, "please run the tests", *now)
	if err := os.MkdirAll(r.h.ws.DeliveredPath(project), 0o700); err != nil {
		t.Fatal(err)
	}
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude(MailText("lead", "please run the tests")))
	r.runAll(t, r.s.heldTick())
	if len(r.typed()) != 2 || len(r.heldFile(t)) != 0 || len(r.mailFile(t)) != 0 {
		t.Errorf("typed %q, held %+v, mail %+v", r.typed(), r.heldFile(t), r.mailFile(t))
	}
	if strings.Contains(r.h.notice, workspace.DeliveredFile) {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestDeliveredMessagesArePassesOnBothSidesForEveryProgram(t *testing.T) {
	for _, k := range programs.All() {
		r, _ := heldRig(t)
		project := r.cursor(t).ProjectID
		p := r.h.project
		a := &r.s.agents
		if k.ID != programs.IDClaudeCode {
			a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
			pane := CodexPane{Name: "ag", Runtime: k.Runtime, State: CodexIdle, PaneID: "%7", Path: p.Path, ProjectID: project, ProjectName: p.Name, Found: true}
			switch {
			case k.IsCodex():
				a.CodexPanes = []CodexPane{pane}
			case k.IsOpenCode():
				a.OpenCodePanes = []CodexPane{pane}
			default:
				a.BasicPanes = []CodexPane{pane}
			}
		}
		at := time.Now().UTC()
		for i, d := range []workspace.Delivered{{From: "lead", To: "ag"}, {From: "ag", To: "tester"}, {From: "lead", To: "tester"}} {
			d.ID, d.At = workspace.NewHeldID(), at.Add(time.Duration(i)*time.Second)
			r.runAll(t, func() tea.Msg {
				return heldMsg{kind: heldTried, sent: true, key: "none", pass: d, passIn: project}
			})
		}
		_, agents := r.s.PipelineFacts()
		found := false
		for _, pa := range agents {
			if pa.Row.TmuxName != "ag" {
				continue
			}
			found = true
			var in, out int
			for _, h := range pa.Passes {
				if h.Text != "" {
					t.Errorf("%s: a pass shows words: %q", k.Name, h.Text)
				}
				if h.Out && h.Other == "tester" {
					out++
				}
				if !h.Out && h.Other == "lead" {
					in++
				}
			}
			if in != 1 || out != 1 || len(pa.Passes) != 2 {
				t.Errorf("%s: passes %+v", k.Name, pa.Passes)
			}
		}
		if !found {
			t.Errorf("%s: no agent on the page: %+v", k.Name, agents)
		}
	}
}
