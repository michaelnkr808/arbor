package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type mailRig struct {
	*answerRig
	k       programs.Kind
	now     *time.Time
	project workspace.Project
	node    *tree.Node
	loaded  string
	began   time.Time
}

func eachMailRig(t *testing.T, run func(t *testing.T, r *mailRig)) {
	t.Helper()
	idle := map[string][]string{
		programs.IDClaudeCode:  {idleClaudeScreen},
		programs.IDCodex:       {"  gpt\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n"},
		programs.IDOpenCode:    {openCodeScreen(t, "idle-120"), openCodeStyled(t, "session-idle-120")},
		programs.IDGrok:        {grokRealScreen(t, "idle-empty")},
		programs.IDAntigravity: {agyIdleBox(t)},
		programs.IDMuse:        {museScreen(t, "home-empty-120")},
	}
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			a, now := heldRig(t)
			*now = now.Add(-60 * time.Hour)
			r := &mailRig{answerRig: a, k: k, now: now, project: a.h.project, loaded: filepath.Join(t.TempDir(), "loaded"), began: now.Add(-time.Hour)}
			codexRun(t, a, 777)
			t.Setenv("FAKE_TMUX_PANEINFO", "ag\t"+k.Program+"\t100\t"+k.Program)
			t.Setenv("FAKE_TMUX_STDIN", r.loaded)
			n, err := a.h.tree.AddAgentNode(tree.RootID, "ag", tree.NodeAgent, "")
			if err != nil {
				t.Fatal(err)
			}
			n.Kept, n.AgentRuntime = true, k.Runtime
			n.Process.TmuxSession = "ag"
			tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Session: "ag", ID: "%3", First: tracking.Proc{PID: 90}}, At: now.Add(-time.Hour)})
			tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Session: "ag", ID: "%7", First: tracking.Proc{PID: 100}}, At: *now})
			r.node = n
			r.lists("ag", "lead")
			r.setScreens(t, "_7", idle[k.ID]...)
			run(t, r)
		})
	}
}

func (r *mailRig) lists(names ...string) {
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes, a.Groups = nil, map[string]string{}, map[string]string{}, map[string]SessionGroup{}
	a.CodexPanes, a.OpenCodePanes, a.BasicPanes = nil, nil, nil
	panes := map[string]string{"ag": "%7", "lead": "%8"}
	pids := map[string]int{"ag": 4242, "lead": 4343}
	states := map[string]CodexState{"ag": CodexIdle, "lead": CodexWorking}
	claude := map[string]claudecode.State{"ag": claudecode.StateIdle, "lead": claudecode.StateWorking}
	for _, name := range names {
		pane := CodexPane{Name: name, Runtime: r.k.Runtime, State: states[name], PaneID: panes[name], Path: r.project.Path, ProjectID: r.project.ID, ProjectName: r.project.Name, Found: true}
		switch {
		case r.k.IsClaudeCode():
			a.Sessions = append(a.Sessions, claudecode.Session{ID: "s-" + name, SessionID: "conv-" + name, Name: name, Kind: claudecode.KindInteractive, PID: pids[name], State: claude[name], Started: r.began})
			a.TmuxNames["s-"+name], a.TmuxPanes["s-"+name] = name, panes[name]
			a.Groups["s-"+name] = SessionGroup{ProjectID: r.project.ID, ProjectName: r.project.Name, Found: true}
		case r.k.IsCodex():
			a.CodexPanes = append(a.CodexPanes, pane)
		case r.k.IsOpenCode():
			a.OpenCodePanes = append(a.OpenCodePanes, pane)
		default:
			a.BasicPanes = append(a.BasicPanes, pane)
		}
	}
}

func (r *mailRig) mail(t *testing.T, from, text, pane string, pid int, at time.Time) {
	t.Helper()
	if err := r.h.ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: r.project.ID, To: "ag", From: from, Text: text, At: at.UTC(), Pane: pane, PanePID: pid}); err != nil {
		t.Fatal(err)
	}
}

func (r *mailRig) polls(t *testing.T, n int, step time.Duration) {
	t.Helper()
	for range n {
		*r.now = r.now.Add(step)
		r.s.agents.Polls++
		r.tick(t)
		r.s.agents.Answer.Held.reading = false
	}
}

func (r *mailRig) pasted() int {
	n := 0
	for _, call := range r.calls() {
		if strings.HasPrefix(call, "set-buffer") || strings.HasPrefix(call, "load-buffer") {
			n++
		}
	}
	return n
}

func (r *mailRig) text() string {
	text, _ := os.ReadFile(r.loaded)
	for _, call := range r.calls() {
		if strings.HasPrefix(call, "set-buffer") {
			text = []byte(call)
		}
	}
	return string(text)
}

func (r *mailRig) notices(t *testing.T, want string) {
	t.Helper()
	mail := r.mailFile(t)
	if len(mail) != 1 || mail[0].To != "lead" || mail[0].From != workspace.MailFromArbor || !strings.Contains(mail[0].Text, "your message to ag was not delivered: ") || !strings.Contains(mail[0].Text, want) {
		t.Fatalf("mail %+v, held %+v, notice %q", mail, r.heldFile(t), r.h.notice)
	}
	if !strings.Contains(r.h.notice, "The message from lead to ") || !strings.Contains(r.h.notice, want) {
		t.Errorf("the person sees %q", r.h.notice)
	}
}

func TestMailSentRightBeforeArborRestartsTheAgentIsTypedOnce(t *testing.T) {
	for name, was := range map[string]struct {
		pane string
		pid  int
	}{"in a new pane": {"%3", 90}, "in the same pane": {"%7", 90}} {
		t.Run(name, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				r.mail(t, "lead", "run the tests", was.pane, was.pid, r.now.Add(-time.Minute))
				r.polls(t, 1, 0)
				if r.pasted() != 1 || !strings.Contains(r.text(), "run the tests") {
					t.Fatalf("typed %q, mail %+v, held %+v, notice %q", r.calls(), r.mailFile(t), r.heldFile(t), r.h.notice)
				}
				r.polls(t, 4, time.Minute)
				if r.pasted() != 1 {
					t.Errorf("pasted %d times", r.pasted())
				}
				for _, mail := range r.mailFile(t) {
					t.Errorf("a second message: %+v", mail)
				}
			})
		})
	}
}

func TestMailHeldForTheRunBeforeARestartIsTypedOnceIntoTheNewOne(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		for _, c := range []struct {
			state   string
			stopped string
			pastes  int
		}{{workspace.HeldWaiting, "", 1}, {workspace.HeldWaiting, "ag is not listed", 1}, {workspace.HeldSending, "", 0}, {workspace.HeldInBox, "", 0}} {
			before := r.pasted()
			e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: c.state, Project: r.project.ID, Agent: "ag", Program: r.k.Program, Pane: "%3", PID: 90,
				Process: "90/90", Conversation: "before", Text: MailText("lead", "run the tests"), At: r.now.Add(-time.Minute).UTC(), From: "lead", Stopped: c.stopped, Gone: c.stopped != ""}
			if c.state == workspace.HeldSending {
				e.Sender, e.SendingAt = "another", r.now.UTC()
			}
			if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
				clear(all)
				all[workspace.HeldKey(e.Project, e.Agent)] = e
			}); err != nil {
				t.Fatal(err)
			}
			r.s.agents.Answer.Held.tried = map[string]time.Time{}
			for _, f := range []string{"_7.count"} {
				_ = os.Remove(filepath.Join(r.dir, f))
			}
			r.polls(t, 6, time.Minute)
			if got := r.pasted() - before; got != c.pastes {
				t.Errorf("%s %q: pasted %d times, held %+v, notice %q", c.state, c.stopped, got, r.heldFile(t), r.h.notice)
			}
		}
	})
}

func TestMailWaitsForTheRecordOfARestartAndForAPausedAgent(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.node.Process.TmuxPane, r.node.Process.TmuxPID = "%3", 90
		r.mail(t, "lead", "run the tests", "%3", 90, *r.now)
		r.polls(t, 2, 10*time.Second)
		if mail := r.mailFile(t); len(mail) != 1 || r.pasted() != 0 {
			t.Fatalf("before the record knows the new run: mail %+v, notice %q", mail, r.h.notice)
		}
		r.node.Paused = true
		r.lists("lead")
		r.polls(t, 10, time.Hour)
		if mail := r.mailFile(t); len(mail) != 1 || mail[0].To != "ag" {
			t.Fatalf("paused: mail %+v, notice %q", mail, r.h.notice)
		}
		r.node.Paused = false
		r.node.Process.TmuxPane, r.node.Process.TmuxPID = "%7", 100
		r.lists("ag", "lead")
		r.polls(t, 2, time.Minute)
		if r.pasted() != 1 {
			t.Errorf("back: pasted %d times, mail %+v, held %+v, notice %q", r.pasted(), r.mailFile(t), r.heldFile(t), r.h.notice)
		}
	})
}

func TestMailIsNotTypedIntoAnotherAgentOfTheSameName(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.mail(t, "lead", "run the tests", "%3", 90, r.now.Add(-time.Minute))
		r.node.Process.Since = r.now.UnixMilli()
		r.polls(t, 1, 0)
		r.notices(t, "was restarted since it was sent")
		if r.pasted() != 0 {
			t.Errorf("typed %q", r.calls())
		}
	})
}

func TestTheSenderOfMailThatCanNeverArriveIsToldOnce(t *testing.T) {
	for name, c := range map[string]struct {
		away func(r *mailRig)
		step time.Duration
		want string
	}{
		"deleted": {func(r *mailRig) { r.node.EndedByYou = true }, time.Minute, "ended or was deleted"},
		"ended":   {func(r *mailRig) { r.node.Status = tree.StatusKilled }, time.Minute, "ended or was deleted"},
		"too old": {func(r *mailRig) { r.node.Paused = true }, 5 * time.Hour, "older than a day"},
	} {
		t.Run(name, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				r.mail(t, "lead", "run the tests", "%7", 100, *r.now)
				c.away(r)
				r.lists("lead")
				r.polls(t, 1, time.Second)
				if mail := r.mailFile(t); len(mail) != 1 || mail[0].To != "ag" {
					t.Fatalf("at once: %+v", mail)
				}
				r.polls(t, 5, c.step)
				r.notices(t, c.want)
				r.lists()
				r.polls(t, 6, 5*time.Hour)
				if mail := r.mailFile(t); len(mail) != 0 {
					t.Errorf("a notice about a notice: %+v", mail)
				}
			})
		})
	}
}

func TestHeldMailOfAnEndedAgentGoesAndItsSenderIsTold(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: r.project.ID, Agent: "ag", Program: r.k.Program, Pane: "%7", PID: 100,
			Process: "100/777", Text: MailText("lead", "run the tests"), At: r.now.UTC(), From: "lead"}
		if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(e.Project, e.Agent)] = e }); err != nil {
			t.Fatal(err)
		}
		r.node.EndedByYou = true
		r.lists("lead")
		r.polls(t, 6, time.Minute)
		r.notices(t, "ended or was deleted")
		if held := r.heldFile(t); len(held) != 0 {
			t.Errorf("held %+v", held)
		}
	})
}

func TestAMailFolderMessageForAnAgentBeingRestartedIsKept(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		dir := filepath.Join(r.h.ws.MailDropRoot(), "cx1")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		sender := CodexPane{Name: "cx1", State: CodexIdle, Path: r.project.Path, PaneID: "%31", ProjectID: r.project.ID, ProjectName: r.project.Name, Found: true}
		r.lists("lead")
		r.s.agents.CodexPanes = append(r.s.agents.CodexPanes, sender)
		r.dropMail(t, dir, r.project.ID, "ag", "the tests pass")
		runDrops(t, r.s, r.s.mailDropTick())
		if left, _ := os.ReadDir(dir); len(left) != 1 {
			t.Fatalf("left %v, notice %q", left, r.h.notice)
		}
		r.lists("ag", "lead")
		r.s.agents.CodexPanes = append(r.s.agents.CodexPanes, sender)
		runDrops(t, r.s, r.s.mailDropTick())
		if mail := r.mailFile(t); len(mail) != 1 || mail[0].Text != "the tests pass" || mail[0].Pane != "%7" {
			t.Errorf("mail %+v, notice %q", mail, r.h.notice)
		}
	})
}

func TestMailWaitsWhileAnotherWindowHoldsTheProject(t *testing.T) {
	for name, pane := range map[string]string{"in a new pane": "%3", "in the same pane": "%7"} {
		t.Run(name, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				r.mail(t, "lead", "run the tests", pane, 90, r.now.Add(-time.Minute))
				own := r.h.project
				r.h.project = workspace.Project{ID: "another"}
				r.h.others = []ProjectTree{{ID: own.ID, Tree: r.h.tree, Held: true}}
				r.polls(t, 6, time.Minute)
				if mail := r.mailFile(t); len(mail) != 1 || mail[0].To != "ag" || r.pasted() != 0 {
					t.Fatalf("mail %+v, held %+v, notice %q", mail, r.heldFile(t), r.h.notice)
				}
				r.h.project, r.h.others = own, nil
				r.polls(t, 3, time.Minute)
				if r.pasted() != 1 {
					t.Errorf("pasted %d times, notice %q", r.pasted(), r.h.notice)
				}
			})
		})
	}
}
