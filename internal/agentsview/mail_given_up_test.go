package agentsview

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *mailRig) hold(t *testing.T, from, state, text string) {
	t.Helper()
	e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: state, Project: r.project.ID, Agent: "ag", Program: r.k.Program, Pane: "%3", PID: 90,
		Process: "90/90", Conversation: "before", Text: text, At: r.now.Add(-time.Minute).UTC(), From: from}
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(e.Project, e.Agent)] = e }); err != nil {
		t.Fatal(err)
	}
}

func (r *mailRig) told(t *testing.T, name string) []workspace.MailMessage {
	t.Helper()
	var out []workspace.MailMessage
	for _, mail := range r.mailFile(t) {
		if mail.To == name && mail.From == workspace.MailFromArbor {
			out = append(out, mail)
		}
	}
	return out
}

func (r *mailRig) working(on bool) {
	a := &r.s.agents
	state, claude := CodexIdle, claudecode.StateIdle
	if on {
		state, claude = CodexWorking, claudecode.StateWorking
	}
	for i := range a.Sessions {
		if a.Sessions[i].Name == "ag" {
			a.Sessions[i].State = claude
		}
	}
	for _, panes := range [][]CodexPane{a.CodexPanes, a.OpenCodePanes, a.BasicPanes} {
		for i := range panes {
			if panes[i].Name == "ag" {
				panes[i].State = state
			}
		}
	}
}

func (r *mailRig) leadRecord(t *testing.T, since time.Time) {
	t.Helper()
	n, err := r.h.tree.AddAgentNode(tree.RootID, "lead", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Kept, n.AgentRuntime = true, r.k.Runtime
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Session: "lead", ID: "%8", First: tracking.Proc{PID: 100}}, At: since})
	n.Process.Since = since.UnixMilli()
}

func TestMailBehindAHeldMessageOfAnEndedAgentIsGivenUp(t *testing.T) {
	for name, c := range map[string]struct{ from, state string }{
		"behind yours":             {"", workspace.HeldWaiting},
		"behind one left in a box": {"lead", workspace.HeldInBox},
	} {
		t.Run(name, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				r.hold(t, c.from, c.state, "the one in front")
				r.mail(t, "lead", "run the tests", "%7", 100, *r.now)
				r.node.EndedByYou = true
				r.lists("lead")
				r.polls(t, 8, time.Minute)
				if told := r.told(t, "lead"); len(told) != 1 || !strings.Contains(told[0].Text, "ended or was deleted") {
					t.Errorf("told %+v, mail %+v, notice %q", told, r.mailFile(t), r.h.notice)
				}
				if held := r.heldFile(t); len(held) != 1 || r.pasted() != 0 {
					t.Errorf("held %+v, pasted %d", held, r.pasted())
				}
			})
		})
	}
}

func TestMailBehindAHeldMessageOfALivingAgentWaits(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.hold(t, "lead", workspace.HeldInBox, "the one in front")
		r.mail(t, "lead", "run the tests", "%7", 100, *r.now)
		r.polls(t, 8, time.Hour)
		if mail := r.mailFile(t); len(mail) != 1 || mail[0].To != "ag" || r.pasted() != 0 {
			t.Errorf("mail %+v, pasted %d", mail, r.pasted())
		}
	})
}

func TestHeldMailOfAnEarlierAgentOfTheNameMakesRoomForTheNextOne(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.hold(t, "lead", workspace.HeldWaiting, MailText("lead", "for the earlier one"))
		r.node.Process.Since = r.now.UnixMilli()
		r.mail(t, "lead", "for the new one", "%7", 100, *r.now)
		r.polls(t, 8, time.Minute)
		if told := r.told(t, "lead"); len(told) != 1 || !strings.Contains(told[0].Text, "your message to ag was not delivered: ") {
			t.Errorf("told %+v, held %+v, notice %q", told, r.heldFile(t), r.h.notice)
		}
		if r.pasted() != 1 || !strings.Contains(r.text(), "for the new one") {
			t.Errorf("pasted %d, held %+v, mail %+v", r.pasted(), r.heldFile(t), r.mailFile(t))
		}
	})
}

func TestYourOwnHeldMessageForAnEarlierAgentStaysADraft(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.hold(t, "", workspace.HeldWaiting, "mine")
		r.polls(t, 8, time.Minute)
		if e := onlyHeld(t, r.heldFile(t)); e.Stopped == "" || e.Gone || e.Text != "mine" || r.pasted() != 0 {
			t.Errorf("held %+v, pasted %d", e, r.pasted())
		}
	})
}

func TestOnlyTheRunThatSentAMessageIsToldItWasLost(t *testing.T) {
	for name, c := range map[string]struct {
		record time.Duration
		began  time.Duration
		told   int
	}{
		"a new agent by its record":       {30 * time.Second, 30 * time.Second, 0},
		"a new agent without a record":    {0, 30 * time.Second, 0},
		"the same agent, started again":   {-time.Hour, 30 * time.Second, 1},
		"the same agent without a record": {0, -time.Hour, 1},
	} {
		t.Run(name, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				sent := *r.now
				r.mail(t, "lead", "run the tests", "%7", 100, sent)
				if c.record != 0 {
					r.leadRecord(t, sent.Add(c.record))
				}
				r.node.EndedByYou = true
				r.began = sent.Add(c.began)
				r.lists("lead")
				for _, panes := range [][]CodexPane{r.s.agents.CodexPanes, r.s.agents.OpenCodePanes, r.s.agents.BasicPanes} {
					for i := range panes {
						panes[i].Created = r.began
					}
				}
				r.polls(t, 8, time.Minute)
				if told := r.told(t, "lead"); len(told) != c.told {
					t.Errorf("told %+v, notice %q", told, r.h.notice)
				}
				if !strings.Contains(r.h.notice, "The message from lead to ag was not delivered") {
					t.Errorf("the person sees %q", r.h.notice)
				}
			})
		})
	}
}

func TestTheWaitForARestartedAgentStartsAgainOnceItWasSeen(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprint("held ", held), func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				if held {
					r.hold(t, "lead", workspace.HeldWaiting, MailText("lead", "run the tests"))
				} else {
					r.mail(t, "lead", "run the tests", "%3", 90, *r.now)
				}
				r.node.Process.TmuxPane, r.node.Process.TmuxPID = "%5", 95
				r.polls(t, 1, 6*time.Second)
				r.node.Process.TmuxPane, r.node.Process.TmuxPID = "%7", 100
				r.working(true)
				r.polls(t, 10, time.Minute)
				r.working(false)
				r.node.Process.TmuxPane, r.node.Process.TmuxPID = "%9", 110
				r.polls(t, 1, 6*time.Second)
				r.node.Process.TmuxPane, r.node.Process.TmuxPID = "%7", 100
				r.polls(t, 5, 10*time.Second)
				if r.pasted() != 1 || len(r.told(t, "lead")) != 0 {
					t.Errorf("pasted %d, mail %+v, held %+v, notice %q", r.pasted(), r.mailFile(t), r.heldFile(t), r.h.notice)
				}
			})
		})
	}
}

func TestThePersonSeesThatASenderWithAFullMailboxWasNotTold(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		for i := range 10 {
			if err := r.h.ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: r.project.ID, To: "lead", From: "other", Text: fmt.Sprint("n", i), At: r.now.UTC(), Pane: "%8", PanePID: 100}); err != nil {
				t.Fatal(err)
			}
		}
		r.mail(t, "lead", "run the tests", "%7", 100, *r.now)
		r.node.EndedByYou = true
		r.lists("lead")
		r.polls(t, 8, time.Minute)
		if !strings.Contains(r.h.notice, "The message from lead to ag was not delivered") || !strings.Contains(r.h.notice, "(lead was not told: ") {
			t.Errorf("the person sees %q", r.h.notice)
		}
	})
}

func (r *mailRig) folder(t *testing.T, text string, old time.Duration, names ...string) {
	t.Helper()
	dir := filepath.Join(r.h.ws.MailDropRoot(), "cx1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.LeaveMailDrop(dir, workspace.MailDrop{Project: r.project.ID, To: "ag", Text: text, At: r.now.Add(-old).UTC()}); err != nil {
		t.Fatal(err)
	}
	r.lists(names...)
	r.s.agents.CodexPanes = append(r.s.agents.CodexPanes, CodexPane{Name: "cx1", State: CodexWorking, Path: r.project.Path, PaneID: "%31", ProjectID: r.project.ID, ProjectName: r.project.Name, Found: true})
	for range 3 {
		runDrops(t, r.s, r.s.mailDropTick())
	}
}

func TestACodexSenderIsToldOnceWhenItsMailFolderMessageIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		text  string
		old   time.Duration
		names []string
		want  string
	}{
		"not running": {"the tests pass", 5 * time.Minute, []string{"lead"}, ""},
		"too long":    {strings.Repeat("a", 10001), 0, []string{"ag", "lead"}, "too long"},
		"too old":     {"the tests pass", 25 * time.Hour, []string{"ag", "lead"}, "older than a day"},
	} {
		t.Run(name, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				r.folder(t, c.text, c.old, c.names...)
				if name == "not running" {
					if mail := r.mailFile(t); len(mail) != 0 {
						t.Fatalf("given up at once: %+v", mail)
					}
					*r.now = r.now.Add(4 * time.Minute)
					runDrops(t, r.s, r.s.mailDropTick())
				}
				told := r.told(t, "cx1")
				if len(told) != 1 || len(r.mailFile(t)) != 1 || told[0].Pane != "%31" || !strings.Contains(told[0].Text, "your message to ag was not delivered: ") || !strings.Contains(told[0].Text, c.want) {
					t.Fatalf("mail %+v, notice %q", r.mailFile(t), r.h.notice)
				}
				if !strings.Contains(r.h.notice, "A message from cx1 was not sent: ") || !strings.Contains(r.h.notice, "Its text is in ") {
					t.Errorf("the person sees %q", r.h.notice)
				}
				_, path, _ := strings.Cut(told[0].Text, "Arbor kept its text in ")
				if kept, err := os.ReadFile(strings.TrimSuffix(path, ".")); err != nil || !strings.Contains(string(kept), c.text) {
					t.Errorf("the kept text: %v", err)
				}
				r.lists("lead")
				r.polls(t, 6, 5*time.Hour)
				if mail := r.mailFile(t); len(mail) != 0 {
					t.Errorf("a notice about a notice: %+v", mail)
				}
			})
		})
	}
}

func TestACodexSenderIsToldWhenTheTextOfItsRefusedMessageCantBeKept(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		if err := os.Symlink(t.TempDir(), filepath.Join(r.h.ws.Home(), "undelivered")); err != nil {
			t.Fatal(err)
		}
		r.folder(t, "the tests pass", 25*time.Hour, "ag", "lead")
		told := r.told(t, "cx1")
		if len(told) != 1 || !strings.Contains(told[0].Text, "older than a day") || strings.Contains(told[0].Text, "kept its text") {
			t.Errorf("mail %+v, notice %q", r.mailFile(t), r.h.notice)
		}
	})
}
