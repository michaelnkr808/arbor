package agentsview

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *answerRig) leadWrites(t *testing.T, project, text string) {
	t.Helper()
	if err := r.h.ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: project, To: "ag", From: "lead", Text: text, At: r.s.now().UTC(), Pane: "%7", PanePID: 100}); err != nil {
		t.Fatal(err)
	}
}

func (r *answerRig) looks(t *testing.T, n int) {
	t.Helper()
	for range n {
		r.s.agents.Answer.Held.tried = map[string]time.Time{}
		r.tick(t)
		r.s.agents.Answer.Held.reading = false
	}
}

func (r *answerRig) firstThenMail(t *testing.T, first, mail string) {
	t.Helper()
	got := strings.Join(r.typed(), "\n")
	at, then := strings.Index(got, first), strings.Index(got, MailText("lead", mail))
	if at < 0 || then < at || strings.Count(got, first) != 1 || strings.Count(got, mail) != 1 {
		t.Errorf("typed %q, held %+v, mail %+v, notice %q", got, r.heldFile(t), r.mailFile(t), r.h.notice)
	}
}

func TestAFirstMessageGoesInBeforeAnotherAgentsHeldMessage(t *testing.T) {
	r, project := slowCodex(t, tmuxdesk.ErrComposerNotShown)
	r.leadWrites(t, project, "use the new parser")
	r.setScreens(t, "_7", codexUpdateQuestion)
	r.looks(t, 1)
	held := onlyHeld(t, r.heldFile(t))
	if held.From != "lead" {
		t.Fatalf("held %+v", held)
	}
	other := r.s.sendHeld(workspace.HeldKey(project, "ag"), held, answerTarget{Name: "ag", Program: held.Program, Pane: tmuxdesk.Target{PaneID: "%7", Session: "ag"}}, nil)
	if err := r.typesFirst(project, "You are Px."); !FirstHeld(err) {
		t.Fatalf("err %v", err)
	}
	if e, mail := onlyHeld(t, r.heldFile(t)), r.mailFile(t); !e.First || len(mail) != 1 || mail[0].Text != "use the new parser" || mail[0].PanePID != 100 || !mail[0].At.Equal(held.At) {
		t.Fatalf("held %+v, mail %+v", e, mail)
	}
	r.setScreens(t, "_7", codexIdleBox)
	if msg := other().(heldMsg); msg.sent || len(r.typed()) != 0 {
		t.Fatalf("a window that saw it held before typed %q", r.typed())
	}
	r.looks(t, 6)
	r.firstThenMail(t, "You are Px. ", "use the new parser")
	if mail := r.mailFile(t); len(mail) != 0 {
		t.Errorf("mail %+v", mail)
	}
}

func TestAnotherAgentsMessageWaitsForAFirstMessageThatIsGoingIn(t *testing.T) {
	for name, held := range map[string]bool{"in the mailbox": false, "held already": true} {
		t.Run(name, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				note := workspace.StartNote{Token: strings.Repeat("ab", 16), Project: r.project.ID, Session: "ag", At: *r.now, First: &workspace.StartFirst{Text: "You are Px."}}
				r.mail(t, "lead", "use the new parser", "%7", 100, *r.now)
				if held {
					r.s.agents.Answer.Held.active = func(context.Context) (map[string]bool, error) { return map[string]bool{"%7": true}, nil }
					r.polls(t, 1, 30*time.Second)
					if e := onlyHeld(t, r.heldFile(t)); e.From != "lead" {
						t.Fatalf("held %+v", e)
					}
					r.s.agents.Answer.Held.active = func(context.Context) (map[string]bool, error) { return map[string]bool{}, nil }
				}
				if err := r.h.ws.PutStartNote(note); err != nil {
					t.Fatal(err)
				}
				r.polls(t, 4, 30*time.Second)
				if mail := r.mailFile(t); r.pasted() != 0 || len(r.heldFile(t)) != 0 || len(mail) != 1 || mail[0].Text != "use the new parser" {
					t.Fatalf("typed %q, held %+v, mail %+v", r.text(), r.heldFile(t), mail)
				}
				if err := r.h.ws.SettleStartFirst(note.Token); err != nil {
					t.Fatal(err)
				}
				r.polls(t, 4, 30*time.Second)
				if r.pasted() != 1 || !strings.Contains(r.text(), "use the new parser") {
					t.Errorf("typed %d times, %q, notice %q", r.pasted(), r.text(), r.h.notice)
				}
			})
		})
	}
}

func TestATaskThatIsAlsoTheFirstMessageDoesNotWaitForItself(t *testing.T) {
	r, project := slowCodex(t, nil)
	task := workspace.WorkerTaskText("lead", "fix the login page")
	if err := r.h.ws.PutStartNote(workspace.StartNote{Token: strings.Repeat("ab", 16), Project: project, Session: "ag", At: time.Now(), First: &workspace.StartFirst{Text: task, Going: true}}); err != nil {
		t.Fatal(err)
	}
	r.leadWrites(t, project, task)
	r.setScreens(t, "_7", codexIdleBox)
	r.looks(t, 4)
	if got := strings.Join(r.typed(), "\n"); strings.Count(got, "fix the login page") != 1 {
		t.Errorf("typed %q, mail %+v", got, r.mailFile(t))
	}
}

func TestAFirstMessageArborQuitBeforeTypingStillGoesFirst(t *testing.T) {
	r, project := slowCodex(t, nil)
	note := workspace.StartNote{Token: strings.Repeat("ab", 16), Project: project, Session: "ag", At: time.Now(), First: &workspace.StartFirst{Text: "You are Px."}}
	if err := r.h.ws.PutStartNote(note); err != nil {
		t.Fatal(err)
	}
	if _, took := r.s.takeNote(note, "ag"); !took {
		t.Fatal("not taken")
	}
	r.leadWrites(t, project, "use the new parser")
	r.selectFirst(t)
	r.setScreens(t, "_7", codexIdleBox)
	r.looks(t, 3)
	if line := r.s.HeldLine(r.cursor(t)); len(r.typed()) != 0 || !strings.Contains(line, "r opens it, and you send it; 1 message to it can't go in before this one is sent or dropped") {
		t.Fatalf("typed %q, row %q", r.typed(), line)
	}
	r.key("r")
	if r.value() != "You are Px." {
		t.Fatalf("r opens %q, notice %q", r.value(), r.h.notice)
	}
	cmd, _ := r.key("enter")
	r.runHeld(t, cmd)
	r.s.starts.owed = nil
	r.looks(t, 6)
	r.firstThenMail(t, "You are Px.", "use the new parser")
}

func TestAFirstMessageBehindThePersonsIsKeptAndTheLineSaysSo(t *testing.T) {
	r := newCutStart(t, programs.ByID(programs.IDCodex))
	n := r.stopped(t, "keen")
	key := workspace.HeldKey(r.alpha.ID, "keen")
	mine := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: r.alpha.ID, Agent: "keen", Program: r.k.Program, Pane: "%7", Process: "100/555", Text: "mine", At: time.Now().UTC()}
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[key] = mine }); err != nil {
		t.Fatal(err)
	}
	r.s.SetCodexPromptTyper(func(ctx context.Context, _, _ string) error {
		return tmuxdesk.ErrComposerNotShown
	})
	out, err := r.s.StartCodexFresh(context.Background(), r.alpha.Path, "keen", false, "", "Read your brief.")
	if err != nil {
		t.Fatal(err)
	}
	r.s.HandlePromptSent(PromptSentMsg{Name: "keen", Err: out.PromptErr, Own: true})
	if want := "keen can't take its first message yet: a message you wrote waits for it already; Arbor keeps this one and does not type it by itself: once the other is sent or dropped, r opens it"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
	panes, err := r.s.desk.MarkedPanes(context.Background())
	if err != nil || len(panes.Panes) != 1 {
		t.Fatalf("%v, panes %+v", err, panes.Panes)
	}
	for _, p := range panes.Panes {
		n.Paused, n.Process.TmuxPane, n.Process.TmuxPID = false, p.Pane, p.PID
	}
	r.heal(t)
	owed, held := r.kept(t)
	if e := onlyHeld(t, held); owed != 1 || e.ID != mine.ID || r.notes(t) != 0 {
		t.Fatalf("%d owed, held %+v, %d notes", owed, e, r.notes(t))
	}
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { clear(all) }); err != nil {
		t.Fatal(err)
	}
	r.reopen(t)
	r.heal(t)
	if b := r.box(t, r.s); !strings.Contains(b.Input.Value(), "Read your brief.") || strings.Contains(b.HoldNote, "can't tell") {
		t.Fatalf("r opens %q under %q", b.Input.Value(), b.HoldNote)
	}
	r.press(t, r.s, tea.KeyEnter)
	if owed, held := r.kept(t); owed != 0 || !strings.Contains(onlyHeld(t, held).Text, "Read your brief.") {
		t.Errorf("%d owed, held %+v", owed, held)
	}
}

func TestAFirstMessageSaysWhatWaitsAheadOfIt(t *testing.T) {
	for want, change := range map[string]func(e *workspace.HeldMessage){
		"a message you wrote waits for it already": func(*workspace.HeldMessage) {},
		"another message is being typed into it now": func(e *workspace.HeldMessage) {
			e.From, e.State, e.Sender, e.SendingAt = "lead", workspace.HeldSending, "w2", time.Now()
		},
		"an earlier message may still be in its input box": func(e *workspace.HeldMessage) { e.From, e.State = "lead", workspace.HeldInBox },
		"an earlier first message waits for it already":    func(e *workspace.HeldMessage) { e.First, e.Process = true, "100/777" },
	} {
		r, project := slowCodex(t, tmuxdesk.ErrComposerNotShown)
		e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: project, Agent: "ag", Program: tmuxdesk.ProgramCodex, Pane: "%7", Process: "100/555", Text: "old", At: time.Now().UTC()}
		change(&e)
		if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(project, "ag")] = e }); err != nil {
			t.Fatal(err)
		}
		err := r.typesFirst(project, "You are Px.")
		if err == nil || FirstHeld(err) || errors.Is(err, tmuxdesk.ErrComposerNotShown) || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("err %v, want %q", err, want)
		}
		if held := onlyHeld(t, r.heldFile(t)); held.ID != e.ID || len(r.mailFile(t)) != 0 || !slices.Equal(r.typed(), nil) {
			t.Errorf("%s: held %+v, typed %q", want, held, r.typed())
		}
	}
}

func TestAFirstMessageWhoseTypingWasCalledOffIsOfferedAtOnce(t *testing.T) {
	r := newCutStart(t, programs.ByID(programs.IDCodex))
	n := r.stopped(t, "keen")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.s.SetCodexPromptTyper(func(context.Context, string, string) error {
		cancel()
		return ctx.Err()
	})
	if _, err := r.s.StartCodexFresh(ctx, r.alpha.Path, "keen", false, "", "Read your brief."); err != nil {
		t.Fatal(err)
	}
	panes, err := r.s.desk.MarkedPanes(context.Background())
	if err != nil || len(panes.Panes) != 1 {
		t.Fatalf("%v, panes %+v", err, panes.Panes)
	}
	for _, p := range panes.Panes {
		n.Paused, n.Process.TmuxPane, n.Process.TmuxPID = false, p.Pane, p.PID
	}
	r.heal(t)
	if b := r.box(t, r.s); !strings.Contains(b.Input.Value(), "Read your brief.") {
		t.Errorf("r opens %q", b.Input.Value())
	}
}
