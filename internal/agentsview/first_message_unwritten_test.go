package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/unix"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	journalLock = workspace.StartJournalFile + ".lock"
	heldLock    = "held.lock"
)

func locks(t *testing.T, ws *workspace.Workspace, name string) (free func()) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(ws.Home(), name), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return func() { f.Close() }
}

func (r *cutStart) records(t *testing.T, name string) tmuxdesk.MarkedPane {
	t.Helper()
	panes, err := r.s.desk.MarkedPanes(context.Background())
	if err != nil || len(panes.Panes) != 1 {
		t.Fatalf("%v, panes %+v", err, panes.Panes)
	}
	n := agentNodeNamed(r.h.tree, name)
	for _, p := range panes.Panes {
		n.Paused, n.Process.TmuxPane, n.Process.TmuxPID = false, p.Pane, p.PID
		return p
	}
	return tmuxdesk.MarkedPane{}
}

func (r *cutStart) mailWaits(t *testing.T, p tmuxdesk.MarkedPane) {
	t.Helper()
	if err := r.h.ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: r.alpha.ID, To: "keen", From: "lead", Text: "use the new parser", At: time.Now().UTC(), Pane: p.Pane, PanePID: p.PID}); err != nil {
		t.Fatal(err)
	}
	r.rereads(t)
}

func (r *cutStart) rereads(t *testing.T) {
	t.Helper()
	all, mail, problem := r.h.ws.LoadHeldMail()
	if problem != "" {
		t.Fatal(problem)
	}
	r.s.agents.Answer.Held.All, r.s.agents.Answer.Held.Mail = all, mail
}

func (r *cutStart) closesWith(t *testing.T, ctx context.Context, typer func() error) CodexFresh {
	t.Helper()
	r.stopped(t, "keen")
	r.s.SetCodexPromptTyper(func(ctx context.Context, _, _ string) error { return typer() })
	out, err := r.s.StartCodexFresh(ctx, r.alpha.Path, "keen", false, "", "Read your brief.")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAFirstMessageThatWentInBlocksNoMailOnceItCanBeWrittenDown(t *testing.T) {
	r := newCutStart(t, programs.ByID(programs.IDCodex))
	var free func()
	if out := r.closesWith(t, context.Background(), func() error { free = locks(t, r.h.ws, journalLock); return nil }); out.PromptErr != nil {
		t.Fatal(out.PromptErr)
	}
	r.mailWaits(t, r.records(t, "keen"))
	r.heal(t)
	if line := r.s.HeldLine(r.row()); !r.h.ws.OwesFirst(r.alpha.ID, "keen", "", time.Time{}) || !strings.Contains(line, "its first message went in, but Arbor can't write that") || !strings.Contains(line, "1 message to it can't go in before that") {
		t.Fatalf("the row says %q", line)
	}
	free()
	r.heal(t)
	if held, _ := r.s.HeldOf(r.row()); r.h.ws.OwesFirst(r.alpha.ID, "keen", "", time.Time{}) || held || r.s.HeldLine(r.row()) != "" {
		t.Errorf("still in the way; the row says %q", r.s.HeldLine(r.row()))
	}
}

func TestAnotherWindowShowsThatAFirstMessageIsNotInYet(t *testing.T) {
	r := newCutStart(t, programs.ByID(programs.IDCodex))
	r.closesWith(t, context.Background(), func() error {
		r.mailWaits(t, r.records(t, "keen"))
		mine := r.s
		r.open()
		r.rereads(t)
		r.heal(t)
		if line := r.s.HeldLine(r.row()); !strings.Contains(line, "its first message is not in yet; 1 message to it can't go in before that") {
			t.Errorf("the row says %q", line)
		}
		r.s = mine
		return nil
	})
}

func TestAFirstMessageThatCannotBeHeldIsKeptForR(t *testing.T) {
	for name, both := range map[string]bool{"held.json": false, "held.json and the journal": true} {
		t.Run(name, func(t *testing.T) {
			r := newCutStart(t, programs.ByID(programs.IDCodex))
			free := []func(){}
			out := r.closesWith(t, context.Background(), func() error {
				if notes, err := r.h.ws.StartNotes(); err != nil || len(notes) != 1 {
					t.Fatalf("%v, notes %+v", err, notes)
				} else {
					for token := range notes {
						if err := r.h.ws.MarkStartFirst(token); err != nil {
							t.Fatal(err)
						}
					}
				}
				free = append(free, locks(t, r.h.ws, heldLock))
				if both {
					free = append(free, locks(t, r.h.ws, journalLock))
				}
				return tmuxdesk.ErrComposerNotShown
			})
			r.s.HandlePromptSent(PromptSentMsg{Name: "keen", Err: out.PromptErr, Own: true})
			if !strings.HasPrefix(r.h.notice, "keen can't take its first message yet: Arbor could not hold it (held.json is being changed") || !strings.HasSuffix(r.h.notice, "Arbor keeps it and does not type it by itself: r opens it") {
				t.Errorf("notice %q", r.h.notice)
			}
			for _, f := range free {
				f()
			}
			r.records(t, "keen")
			r.heal(t)
			if b := r.box(t, r.s); !strings.Contains(b.Input.Value(), "Read your brief.") || strings.Contains(b.HoldNote, "can't tell") {
				t.Errorf("r opens %q under %q", b.Input.Value(), b.HoldNote)
			}
		})
	}
}

func TestAFirstMessageThatWentInAsTheStartWasCalledOffIsNotOffered(t *testing.T) {
	r := newCutStart(t, programs.ByID(programs.IDCodex))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.closesWith(t, ctx, func() error { cancel(); return nil })
	r.records(t, "keen")
	r.heal(t)
	if held, _ := r.s.HeldOf(r.row()); held || r.h.ws.OwesFirst(r.alpha.ID, "keen", "", time.Time{}) {
		t.Errorf("the row says %q", r.s.HeldLine(r.row()))
	}
}

func TestAFirstMessageKeptBeforeACrashIsInOnePlace(t *testing.T) {
	r := newCutStart(t, programs.ByID(programs.IDCodex))
	var free func()
	out := r.closesWith(t, context.Background(), func() error { free = locks(t, r.h.ws, journalLock); return tmuxdesk.ErrComposerNotShown })
	if !FirstHeld(out.PromptErr) {
		t.Fatal(out.PromptErr)
	}
	free()
	r.records(t, "keen")
	r.reopen(t)
	r.heal(t)
	owed, held := r.kept(t)
	if e := onlyHeld(t, held); owed != 0 || len(r.s.starts.owed) != 0 || !e.First || strings.Contains(r.h.notice, "without its first message") {
		t.Errorf("%d owed, held %+v, notice %q", owed, e, r.h.notice)
	}
}

func TestAnOwedFirstMessageThatWasSentIsInOnePlace(t *testing.T) {
	r := newCutStart(t, programs.ByID(programs.IDCodex))
	r.s.takeCutStarts(r.cutWith(t, NewFirstMessage(owedText)))
	r.box(t, r.s)
	cmd, _ := r.s.holdKey(tea.KeyMsg{Type: tea.KeyEnter})
	free := locks(t, r.h.ws, journalLock)
	r.s.handleHeld(cmd().(heldMsg))
	free()
	r.heal(t)
	if owed, held := r.kept(t); owed != 0 || onlyHeld(t, held).Text != owedText || len(r.s.starts.owed) != 0 {
		t.Errorf("%d owed, held %+v", owed, held)
	}
}

func TestAHeldFirstMessageIsTypedOnlyOnceItsNoteIsSettled(t *testing.T) {
	r, project := slowCodex(t, tmuxdesk.ErrComposerNotShown)
	if err := r.typesFirst(project, "You are Px."); !FirstHeld(err) {
		t.Fatal(err)
	}
	e := onlyHeld(t, r.heldFile(t))
	note := workspace.StartNote{Token: e.ID + strings.Repeat("0", 16), Project: project, Session: "ag", At: time.Now(), Taken: true, First: &workspace.StartFirst{Text: "You are Px."}}
	if err := r.h.ws.PutStartNote(note); err != nil {
		t.Fatal(err)
	}
	free := locks(t, r.h.ws, journalLock)
	r.selectFirst(t)
	r.setScreens(t, "_7", codexIdleBox)
	r.looks(t, 1)
	if line := r.s.HeldLine(r.cursor(t)); len(r.typed()) != 0 || !strings.Contains(line, "Arbor can't write its start journal") {
		t.Fatalf("typed %q, row %q", r.typed(), line)
	}
	free()
	r.looks(t, 2)
	if got := strings.Join(r.typed(), "\n"); strings.Count(got, "You are Px. ") != 1 || r.h.ws.OwesFirst(project, "ag", "", time.Time{}) {
		t.Errorf("typed %q", got)
	}
}

func TestAWorkersTaskThatCannotBeQueuedIsKeptAsNotTyped(t *testing.T) {
	r := newCutStart(t, programs.ByID(programs.IDClaudeCode))
	worker := &WorkerStarted{Parent: "boss", Task: "fix the login page", Kickoff: true}
	f := firstMessageOf("", worker)
	r.stopped(t, "keen")
	if err := r.fresh(WithFirstMessage(context.Background(), f), "keen"); err != nil {
		t.Fatal(err)
	}
	p := r.records(t, "keen")
	free := locks(t, r.h.ws, heldLock)
	said := r.s.finishWorker(AgentStartedMsg{Name: "keen", ProjectID: r.alpha.ID, Pane: p.Pane, PID: p.PID, Worker: worker, first: f})().(SpecialistMarkedMsg)
	free()
	if !strings.Contains(said.Note, "its task was not queued as its first message (") || !strings.Contains(said.Note, "): Arbor keeps it, and r opens it") {
		t.Errorf("note %q", said.Note)
	}
	r.heal(t)
	if b := r.box(t, r.s); !strings.Contains(b.Input.Value(), "fix the login page") || !strings.Contains(b.HoldNote, "it started without its first message") {
		t.Errorf("r opens %q under %q", b.Input.Value(), b.HoldNote)
	}
}

func TestProjectLinesAloneGoInBeforeAnotherAgentsMessage(t *testing.T) {
	for name, held := range map[string]bool{"in the mailbox": false, "held already": true} {
		t.Run(name, func(t *testing.T) {
			r, project := slowCodex(t, tmuxdesk.ErrComposerNotShown)
			r.leadWrites(t, project, "use the new parser")
			r.setScreens(t, "_7", codexUpdateQuestion)
			if held {
				r.looks(t, 1)
				if e := onlyHeld(t, r.heldFile(t)); e.From != "lead" {
					t.Fatalf("held %+v", e)
				}
			}
			if err := r.typesFirst(project, ""); !FirstHeld(err) {
				t.Fatal(err)
			}
			r.setScreens(t, "_7", codexIdleBox)
			r.looks(t, 1)
			if got := strings.Join(r.typed(), "\n"); !strings.Contains(got, "for your information only") || strings.Contains(got, "use the new parser") {
				t.Errorf("typed %q", got)
			}
			if mail := r.mailFile(t); len(mail) != 1 || mail[0].Text != "use the new parser" {
				t.Errorf("mail %+v", mail)
			}
		})
	}
}
