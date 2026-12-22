package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func pollHeldFully(t *testing.T, r *answerRig) {
	t.Helper()
	cmd := r.s.heldTick()
	for i := 0; cmd != nil; i++ {
		if i > 50 {
			t.Fatal("the held messages were tried more than 50 times in one poll")
		}
		msg, ok := cmd().(heldMsg)
		if !ok {
			return
		}
		cmd = r.s.handleHeld(msg)
	}
}

func TestMessagesHeldForAgentsThatNeverRestDoNotStallMailToAnIdleAgent(t *testing.T) {
	r, now := heldRig(t)
	codexRun(t, r, 555)
	t.Setenv("FAKE_TMUX_PANEINFO", "cx\tcodex\t100\tcodex")
	p := r.h.project
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	pane := func(name, id, runtime string) CodexPane {
		return CodexPane{Name: name, Runtime: runtime, State: CodexIdle, PaneID: id, Path: p.Path, ProjectID: p.ID, ProjectName: p.Name, Found: true}
	}
	a.OpenCodePanes = []CodexPane{pane("oc", "%1", programs.ByID(programs.IDOpenCode).Runtime)}
	a.BasicPanes = []CodexPane{pane("mu", "%2", programs.ByID(programs.IDMuse).Runtime)}
	a.CodexPanes = []CodexPane{pane("cx", "%3", programs.ByID(programs.IDCodex).Runtime)}
	r.setScreens(t, "_1", openCodeScreen(t, "working2-120"))
	r.setScreens(t, "_2", museScreen(t, "working-120"))
	for i, c := range []struct{ name, pane, program string }{
		{"oc", "%1", tmuxdesk.ProgramOpenCode},
		{"mu", "%2", programs.ByID(programs.IDMuse).Program},
	} {
		e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: p.ID, Agent: c.name, Program: c.program,
			Pane: c.pane, Process: "100/555", Text: "your task", At: now.Add(time.Duration(i-10) * time.Minute).UTC()}
		if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(p.ID, c.name)] = e }); err != nil {
			t.Fatal(err)
		}
	}
	m := workspace.MailMessage{ID: workspace.NewHeldID(), Project: p.ID, To: "cx", From: "lead", Text: "run the tests", At: now.UTC(), Pane: "%3", PanePID: 100}
	if err := r.h.ws.PostMail(m); err != nil {
		t.Fatal(err)
	}
	want := MailText("lead", "run the tests")
	idle := "  gpt\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n"
	r.setScreens(t, "_3", idle, idle, "  gpt\n\n› "+want+"\n\n  ? for shortcuts\n")
	for poll := 0; poll < 6; poll++ {
		*now = now.Add(PollInterval)
		a.Polls++
		pollHeldFully(t, r)
		for _, line := range r.typed() {
			if strings.HasPrefix(line, "send-keys -t %3 Enter") {
				if poll != 0 {
					t.Errorf("the message to the idle Codex agent went in only at poll %d", poll+1)
				}
				if all, mail := r.heldFile(t), r.mailFile(t); len(all) != 2 || len(mail) != 0 {
					t.Errorf("left: held %+v, mail %+v", all, mail)
				}
				for _, line := range r.typed() {
					if strings.Contains(line, "%1") || strings.Contains(line, "%2") {
						t.Errorf("typed into a working agent: %q", line)
					}
				}
				return
			}
		}
	}
	t.Fatalf("after six polls the message to the idle Codex agent was not typed: typed %q, mail %+v, notice %q", r.typed(), r.mailFile(t), r.h.notice)
}
