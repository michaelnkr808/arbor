package agentsview

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *mailRig) holdsFirst(t *testing.T, change func(e *workspace.HeldMessage)) workspace.HeldMessage {
	t.Helper()
	e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: r.project.ID, Agent: "ag", Program: r.k.Program, Pane: "%7", PID: 100,
		Process: "100/777", Text: "You are Px.", At: r.now.UTC(), First: true}
	change(&e)
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(e.Project, e.Agent)] = e }); err != nil {
		t.Fatal(err)
	}
	return e
}

func (r *mailRig) onlyNote(t *testing.T) workspace.StartNote {
	t.Helper()
	notes, err := r.h.ws.StartNotes()
	if err != nil || len(notes) != 1 {
		t.Fatalf("%v, notes %+v, held %+v, typed %q", err, notes, r.heldFile(t), r.text())
	}
	for _, n := range notes {
		if n.First != nil {
			return n
		}
	}
	t.Fatalf("notes %+v", notes)
	return workspace.StartNote{}
}

func TestAnEditedFirstMessageStepsAsideWithItsMark(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.holdsFirst(t, func(e *workspace.HeldMessage) { e.Stopped, e.Edited = "ag was restarted since", true })
		r.mail(t, "lead", "use the new parser", "%7", 100, *r.now)
		r.turnEnded(t, r.now.Add(time.Second))
		r.polls(t, 6, 30*time.Second)
		if n := r.onlyNote(t); !n.First.Edited || n.First.Going {
			t.Errorf("note %+v", n.First)
		}
	})
}

func TestAFirstMessageThatMayBeInTheBoxStepsAsideToo(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.holdsFirst(t, func(e *workspace.HeldMessage) { e.State = workspace.HeldInBox })
		r.mail(t, "lead", "use the new parser", "%7", 100, *r.now)
		r.polls(t, 4, 30*time.Second)
		if e := onlyHeld(t, r.heldFile(t)); r.pasted() != 0 || !e.First {
			t.Fatalf("it has not worked since: typed %q, held %+v", r.text(), e)
		}
		r.turnEnded(t, *r.now)
		r.polls(t, 6, 30*time.Second)
		if r.pasted() != 1 || !strings.Contains(r.text(), "use the new parser") {
			t.Errorf("typed %d times, %q, notice %q", r.pasted(), r.text(), r.h.notice)
		}
		n := r.onlyNote(t)
		r.s.starts.owed = []workspace.StartNote{n}
		if line := r.s.HeldLine(r.agRow(t)); !n.First.Going || !strings.Contains(line, "first message may not be in: r offers it once this one is gone") {
			t.Errorf("note %+v, row %q", n.First, line)
		}
	})
}

func TestTheRowSaysAFirstMessageIsOwedWhileAnotherMessageIsHeld(t *testing.T) {
	for going, says := range map[bool]string{false: "first message not in: r offers it once", true: "first message may not be in: r offers it"} {
		t.Run(says, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				r.owes(t, true)
				r.s.starts.owed[0].First.Going = going
				r.turnEnded(t, r.now.Add(time.Second))
				r.mail(t, "lead", "use the new parser", "%7", 100, *r.now)
				r.s.agents.Answer.Held.active = func(context.Context) (map[string]bool, error) { return map[string]bool{"%7": true}, nil }
				r.polls(t, 4, 30*time.Second)
				if e := onlyHeld(t, r.heldFile(t)); e.From != "lead" {
					t.Fatalf("held %+v", e)
				}
				for _, line := range []string{r.s.HeldLine(r.agRow(t)), r.s.HeldShort(r.agRow(t))} {
					if !strings.Contains(ansi.Truncate(line, 44, ""), says) || !strings.Contains(line, "once this one is gone · ") || !strings.Contains(line, "Message from lead") || !strings.Contains(line, "you are in ag's pane") {
						t.Errorf("row %q", line)
					}
				}
				if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { clear(all) }); err != nil {
					t.Fatal(err)
				}
				r.polls(t, 2, 30*time.Second)
				if line := r.s.HeldLine(r.agRow(t)); strings.Contains(line, "once this one is gone") || !strings.Contains(line, "; r opens it, and you send it") {
					t.Errorf("row %q, held %+v", line, r.heldFile(t))
				}
			})
		})
	}
}

func TestTheShortRowKeepsTheOwedFirstMessageWhilePanesCannotBeRead(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.owes(t, true)
		r.holdsFirst(t, func(e *workspace.HeldMessage) {
			e.First, e.From, e.Text = false, "lead", MailText("lead", "use the new parser")
		})
		r.s.agents.Answer.Held.All, _ = r.h.ws.LoadHeld()
		r.s.agents.PanesUnread, r.s.agents.ClaudeUnknown = true, true
		line := r.s.HeldShort(r.agRow(t))
		if _, why := r.s.listUnreadWords(r.k.Program); why == "" || !strings.Contains(line, "gone · waits: "+why) {
			t.Errorf("row %q", line)
		}
		if !strings.Contains(ansi.Truncate(line, 44, ""), "first message not in: r offers it once") {
			t.Errorf("row %q", line)
		}
	})
}

func TestALaterStartSparesTheSameFirstMessagesOwedAndHeld(t *testing.T) {
	task := workspace.WorkerTaskText("boss", "fix the login page")
	for name, c := range map[string]struct {
		text   string
		edited bool
		newer  string
		stays  bool
	}{
		"as Arbor wrote it": {"You are Px.", false, "Read your brief.", false},
		"edited":            {"You are Px, slowly.", true, "Read your brief.", true},
		"a task":            {task, false, "Read your brief.", true},
		"a task by a task":  {task, false, workspace.WorkerTaskText("boss", "fix the menu"), false},
	} {
		t.Run(name, func(t *testing.T) {
			eachCutStart(t, func(t *testing.T, r *cutStart) {
				r.stopped(t, "keen")
				key := workspace.HeldKey(r.alpha.ID, "keen")
				e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: r.alpha.ID, Agent: "keen", Program: r.k.Program, Pane: "%7", PID: 100, Process: "100/555", Text: c.text, At: time.Now().UTC(), First: true, Edited: c.edited}
				if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[key] = e }); err != nil {
					t.Fatal(err)
				}
				r.s.dropOlderFirst([]string{r.alpha.ID}, []string{"keen"}, c.newer)
				r.oweEdited(t, c.text, c.edited)
				if err := r.fresh(WithFirstMessage(context.Background(), NewFirstMessage(c.newer)), "keen"); err != nil {
					t.Fatal(err)
				}
				held, _ := r.h.ws.LoadHeld()
				if _, there := held[key]; there != c.stays {
					t.Errorf("held: there %v, want %v", there, c.stays)
				}
				owed := false
				for _, text := range r.owedIn(t) {
					owed = owed || text == "keen: "+c.text
				}
				if owed != c.stays {
					t.Errorf("owed: there %v, want %v", owed, c.stays)
				}
			})
		})
	}
}

func (r *cutStart) oweEdited(t *testing.T, text string, edited bool) {
	t.Helper()
	note := workspace.StartNote{Token: strings.Repeat("ef", 16), Project: r.alpha.ID, Program: r.k.Program, Name: "keen", Session: "keen", Dir: r.alpha.Path, At: time.Now(), Taken: true, First: &workspace.StartFirst{Text: text, Edited: edited}}
	if err := r.h.ws.PutStartNote(note); err != nil {
		t.Fatal(err)
	}
}

func TestHoldingAnOwedFirstMessageAgainUnchangedKeepsTheEditedMark(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		r.stopped(t, "keen")
		if err := r.fresh(context.Background(), "keen"); err != nil {
			t.Fatal(err)
		}
		r.records(t, "keen")
		r.oweEdited(t, "You are Px, slowly.", true)
		r.heal(t)
		r.box(t, r.s)
		if msg := r.press(t, r.s, tea.KeyEnter); msg.err != nil {
			t.Fatal(msg.err)
		}
		typed := r.k.FirstPrompt == programs.PromptTyped
		_, held := r.kept(t)
		if e := onlyHeld(t, held); e.First != typed || e.Edited != typed {
			t.Errorf("held %+v", e)
		}
	})
}

func TestAStopBetweenTheTwoWritesOfAStepAsideLeavesOneText(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		e := r.holdsFirst(t, func(e *workspace.HeldMessage) { e.Stopped = "ag was restarted since" })
		n := workspace.StartNote{Token: workspace.AsideToken(e.ID), Project: e.Project, Program: e.Program, Name: "ag", Session: "ag", At: e.At, Taken: true, First: &workspace.StartFirst{Text: e.Text}}
		if err := r.h.ws.PutStartNote(n); err != nil {
			t.Fatal(err)
		}
		r.s.takeCutStarts(startsLook{read: true, owed: []workspace.StartNote{n}})
		if notes, _ := r.h.ws.StartNotes(); len(notes) != 0 || len(r.s.starts.owed) != 0 || onlyHeld(t, r.heldFile(t)).ID != e.ID {
			t.Errorf("notes %+v, owed %+v, held %+v", notes, r.s.starts.owed, r.heldFile(t))
		}
	})
}

func TestATaskInTheMailboxDoesNotWaitBehindItself(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		task := workspace.WorkerTaskText("lead", "fix the login page")
		n := workspace.StartNote{Token: strings.Repeat("ab", 16), Project: r.project.ID, Session: "ag", At: *r.now, First: &workspace.StartFirst{Text: task}}
		r.s.starts.going = []workspace.StartNote{n}
		r.s.starts.firstDone(n.Token)
		r.mail(t, "lead", task, "%7", 100, *r.now)
		_, r.s.agents.Answer.Held.Mail, _ = r.h.ws.LoadHeldMail()
		if line := r.s.HeldLine(r.agRow(t)); line != "" {
			t.Errorf("row %q", line)
		}
		r.mail(t, "lead", "use the new parser", "%7", 100, *r.now)
		_, r.s.agents.Answer.Held.Mail, _ = r.h.ws.LoadHeldMail()
		if line := r.s.HeldLine(r.agRow(t)); !strings.Contains(line, "; 1 message to it can't go in before that") {
			t.Errorf("row %q", line)
		}
	})
}
