package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *answerRig) postMail(t *testing.T, project, text string, at time.Time) workspace.MailMessage {
	t.Helper()
	t.Setenv("FAKE_TMUX_OWN", "4242")
	m := workspace.MailMessage{ID: workspace.NewHeldID(), Project: project, To: "ag", From: "lead", Text: text, At: at.UTC(), Pane: "%7", PanePID: 4242}
	if err := r.h.ws.PostMail(m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (r *answerRig) mailFile(t *testing.T) []workspace.MailMessage {
	t.Helper()
	_, mail, problem := r.h.ws.LoadHeldMail()
	if problem != "" {
		t.Fatal(problem)
	}
	return mail
}

func TestMailToAnIdleAgentGoesThroughTheHeldPathMarkedAsFromItsSender(t *testing.T) {
	r, now := heldRig(t)
	project := r.cursor(t).ProjectID
	r.postMail(t, project, "please run the tests", *now)
	want := MailText("lead", "please run the tests")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude(want))
	r.tick(t)
	got := r.typed()
	if len(got) != 2 || !strings.Contains(got[0], "Message from lead") || !strings.Contains(got[0], "please run the tests") || got[1] != "send-keys -t %7 Enter" {
		t.Fatalf("typed %q, notice %q", got, r.h.notice)
	}
	if all, mail := r.heldFile(t), r.mailFile(t); len(all) != 0 || len(mail) != 0 {
		t.Errorf("left: held %+v, mail %+v", all, mail)
	}
	r.tick(t)
	if len(r.typed()) != 2 {
		t.Errorf("sent twice: %q", r.typed())
	}
}

func TestMailWaitsWhileTheAgentWorksOrHasAHeldMessage(t *testing.T) {
	r, now := heldRig(t)
	project := r.cursor(t).ProjectID
	r.hold(t, "mine first")
	r.postMail(t, project, "from the lead", *now)
	r.setScreens(t, "_7", workingClaudeScreen)
	r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); e.Text != "mine first" {
		t.Errorf("held %+v", e)
	}
	if mail := r.mailFile(t); len(mail) != 1 {
		t.Errorf("mail %+v", mail)
	}
	r.s.agents.Answer.Held.All = nil
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { clear(all) }); err != nil {
		t.Fatal(err)
	}
	alpha, _, err := r.h.ws.ProjectByID(project)
	if err != nil {
		t.Fatal(err)
	}
	place(r.s, map[string]workspace.Project{"s1": alpha}, claudecode.Session{ID: "s1", Name: "s1", Kind: claudecode.KindInteractive, PID: 4242, State: claudecode.StateWorking, Started: time.Now()})
	r.tick(t)
	if all, mail := r.heldFile(t), r.mailFile(t); len(all) != 0 || len(mail) != 1 || len(r.typed()) != 0 {
		t.Errorf("while working: held %+v, mail %+v, typed %q", all, mail, r.typed())
	}
}

func TestMailOlderThanADayIsDroppedAndSaid(t *testing.T) {
	r, now := heldRig(t)
	r.postMail(t, r.cursor(t).ProjectID, "too late", now.Add(-25*time.Hour))
	r.tick(t)
	if mail := r.mailFile(t); len(mail) != 0 || len(r.typed()) != 0 {
		t.Errorf("mail %+v typed %q", mail, r.typed())
	}
	if !strings.Contains(r.h.notice, "message from lead to ") || !strings.Contains(r.h.notice, "older than a day") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestMailForAnAgentRestartedSinceItWasSentIsDroppedAndSaid(t *testing.T) {
	r, now := heldRig(t)
	r.postMail(t, r.cursor(t).ProjectID, "for the old run", *now)
	t.Setenv("FAKE_TMUX_OWN", "5151")
	r.setScreens(t, "_7", idleClaudeScreen)
	r.tick(t)
	if all, mail := r.heldFile(t), r.mailFile(t); len(all) != 0 || len(mail) != 0 || len(r.typed()) != 0 {
		t.Errorf("held %+v mail %+v typed %q", all, mail, r.typed())
	}
	if !strings.Contains(r.h.notice, "was not delivered: ") || !strings.Contains(r.h.notice, "was restarted since it was sent") {
		t.Errorf("notice %q", r.h.notice)
	}
	m := r.postMail(t, r.cursor(t).ProjectID, "for another pane", *now)
	if _, err := r.h.ws.ChangeHeldMail(func(_ map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) {
		for i := range *mail {
			if (*mail)[i].ID == m.ID {
				(*mail)[i].Pane = "%70"
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	r.s.agents.Answer.Held.tried = map[string]time.Time{}
	r.tick(t)
	if mail := r.mailFile(t); len(mail) != 0 || len(r.typed()) != 0 || !strings.Contains(r.h.notice, "was restarted since it was sent") {
		t.Errorf("mail %+v typed %q notice %q", mail, r.typed(), r.h.notice)
	}
}

func TestROnAnAgentWhoseWaitingMessageIsFromAnotherAgentSaysSo(t *testing.T) {
	r, _ := heldRig(t)
	row := r.cursor(t)
	e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: row.ProjectID, Agent: "ag", Shown: "s1",
		Program: "claude", Pane: "%7", PID: 4242, Text: MailText("lead", "run the tests"), At: r.s.now().UTC(), From: "lead"}
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(e.Project, e.Agent)] = e }); err != nil {
		t.Fatal(err)
	}
	r.reread(t)
	r.setScreens(t, "_7", workingClaudeScreen)
	if cmd, _ := r.key("r"); cmd != nil {
		r.run(t, cmd)
	}
	head := r.s.ReplyLines()
	if len(head) < 2 || !strings.Contains(head[1], "a message from lead (arbor send), not yours") {
		t.Errorf("header %q", head)
	}
}
