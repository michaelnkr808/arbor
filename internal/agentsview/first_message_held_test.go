package agentsview

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const codexIdleBox = "  gpt\n\n› \x1b[2mAsk Codex to do anything\x1b[0m\n\n  ? for shortcuts\n"

func slowCodex(t *testing.T, why error) (*answerRig, string) {
	t.Helper()
	r, _ := heldRig(t)
	t.Setenv("FAKE_TMUX_SHOWS_PASTE", "1")
	project := r.cursor(t).ProjectID
	codexRun(t, r, 777)
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	a.CodexPanes = []CodexPane{{Name: "ag", Runtime: programs.ByID(programs.IDCodex).Runtime, State: CodexIdle, PaneID: "%7", Path: "/w", ProjectID: project, Found: true}}
	if err := r.h.ws.SetProjectLead(project, "ag"); err != nil {
		t.Fatal(err)
	}
	r.s.SetCodexPromptTyper(func(context.Context, string, string) error { return why })
	return r, project
}

func (r *answerRig) typesFirst(project, identity string) error {
	opts := tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, Name: "ag", Dir: r.h.project.Path}
	text, _, cut := r.s.typedBriefedAt(opts, identity, project, startPos{}, true)
	f := NewFirstMessage(text)
	f.lines = identity == ""
	r.s.noteTold(f, true, opts, project, tmuxdesk.Started{Name: "ag", Pane: "%7", PID: 100}, startPos{}, cut)
	return r.s.typeFirst(context.Background(), f, "ag")
}

func TestAFirstMessageCodexIsTooSlowForIsKeptAndTypedLater(t *testing.T) {
	for _, why := range []error{tmuxdesk.ErrComposerNotShown, tmuxdesk.ErrBoxNotEmpty, tmuxdesk.ErrPaneInMode} {
		r, project := slowCodex(t, why)
		if err := r.typesFirst(project, "You are Px."); !FirstHeld(err) || !errors.Is(err, why) {
			t.Fatalf("%v: err %v", why, err)
		}
		e := onlyHeld(t, r.heldFile(t))
		if !e.First || !strings.HasPrefix(e.Text, "You are Px. ") || !strings.Contains(e.Text, "You are this project's lead") {
			t.Errorf("held %+v", e)
		}
		if place, _, _ := r.h.ws.ToldPlace(project, "ag"); place != "" {
			t.Errorf("told %q before it went in", place)
		}
		r.setScreens(t, "_7", codexIdleBox)
		r.tick(t)
		if got := strings.Join(r.typed(), "\n"); !strings.Contains(got, "You are Px. ") || strings.Contains(got, "Message from") {
			t.Errorf("typed %q, notice %q", got, r.h.notice)
		}
		if place, _, _ := r.h.ws.ToldPlace(project, "ag"); place != workspace.PlaceLead || len(r.heldFile(t)) != 0 || len(r.mailFile(t)) != 0 {
			t.Errorf("told %q, held %+v, mail %+v", place, r.heldFile(t), r.mailFile(t))
		}
	}
}

func TestAKeptFirstMessageWhoseLinesWereCutIsFollowedByTheProjectMessage(t *testing.T) {
	r, project := slowCodex(t, tmuxdesk.ErrComposerNotShown)
	if err := r.typesFirst(project, "You are Px. "+strings.Repeat("word ", 1590)); !FirstHeld(err) {
		t.Fatalf("err %v", err)
	}
	r.setScreens(t, "_7", codexIdleBox)
	r.tick(t)
	if mail := r.mailFile(t); len(mail) != 1 || !strings.Contains(mail[0].Text, "you are this project's lead") {
		t.Errorf("mail %+v, notice %q", mail, r.h.notice)
	}
}

func TestProjectLinesAloneThatCodexIsTooSlowForComeAsTheProjectMessage(t *testing.T) {
	r, project := slowCodex(t, tmuxdesk.ErrBoxNotEmpty)
	if err := r.typesFirst(project, ""); !FirstHeld(err) {
		t.Fatalf("err %v", err)
	}
	if mail := r.mailFile(t); len(mail) != 1 || !strings.Contains(mail[0].Text, "for your information only") || len(r.heldFile(t)) != 0 {
		t.Errorf("mail %+v, held %+v", mail, r.heldFile(t))
	}
}

func TestAKeptFirstMessageNeverReplacesThePersonsButDoesReplaceAnOldOne(t *testing.T) {
	for name, first := range map[string]bool{"the person's": false, "an old start's": true} {
		r, project := slowCodex(t, tmuxdesk.ErrComposerNotShown)
		old := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: project, Agent: "ag", Program: tmuxdesk.ProgramCodex, Pane: "%7", Process: "100/555", Text: "old", At: time.Now().UTC(), First: first}
		if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(project, "ag")] = old }); err != nil {
			t.Fatal(err)
		}
		if err := r.typesFirst(project, "You are Px."); FirstHeld(err) != first {
			t.Errorf("%s: err %v", name, err)
		}
		if e := onlyHeld(t, r.heldFile(t)); (e.Text == "old") == first {
			t.Errorf("%s: held %+v", name, e)
		}
	}
}

func TestALeadPromptWithNoTextIsNoReasonToTellAResumedLeadAgain(t *testing.T) {
	for _, way := range []string{"empty", "unreadable"} {
		t.Run(way, func(t *testing.T) {
			eachToldAgain(t, func(t *testing.T, r *branchRig, k programs.Kind) {
				path := r.defaultLeadPrompt()
				r.leadPromptAt(t, path)
				var err error
				if way == "empty" {
					err = os.WriteFile(path, []byte("\n"), 0o600)
				} else if err = os.Remove(path); err == nil {
					err = os.Mkdir(path, 0o700)
				}
				if err != nil {
					t.Fatal(err)
				}
				r.lead(t, "again")
				for i, want := range []int{1, 0, 0} {
					r.comesBack(t, k, false)
					if mail := r.toldNow(t, true); len(mail) != want {
						t.Errorf("start %d: %d messages, want %d", i+1, len(mail), want)
					}
				}
				if err := os.RemoveAll(path); err != nil {
					t.Fatal(err)
				}
				r.leadPromptAt(t, path)
				for i, want := range []int{1, 0} {
					r.comesBack(t, k, false)
					if mail := r.toldNow(t, true); len(mail) != want {
						t.Errorf("start %d with a lead prompt: %d messages, want %d", i+1, len(mail), want)
					}
				}
			})
		})
	}
}

func TestAnAgentThatSharedItsNameLeavesTheOtherOnesProjectMessage(t *testing.T) {
	for _, shared := range []bool{false, true} {
		eachToldAgain(t, func(t *testing.T, r *branchRig, k programs.Kind) {
			r.lead(t, "boss")
			if err := r.h.ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: r.alpha.ID, To: "again", From: workspace.MailFromArbor,
				Text: againText(workspace.PlaceMember, r.h.ws.BriefPromptPath(r.alpha.ID, "again")), At: time.Now().UTC(), Pane: "%9", PanePID: 99}); err != nil {
				t.Fatal(err)
			}
			if err := r.h.ws.KeepToldPlace(r.alpha.ID, "again", workspace.PlaceMember, false); err != nil {
				t.Fatal(err)
			}
			holders := []tracking.NameHolder{{Project: r.alpha.ID, Node: "n1"}}
			if shared {
				holders = append(holders, tracking.NameHolder{Project: r.alpha.ID, Node: "n2"})
			}
			r.s.agents.restore.names.Set(tracking.NameBook{"again": holders})
			r.s.tellAgain(tmuxdesk.StartOptions{Program: k.Program, Resume: againConversation, ProjectID: r.alpha.ID, Dir: r.alpha.Path}, tmuxdesk.Started{Name: "again-2", Pane: "%5", PID: 55}, "again")
			to := map[string]int{}
			for _, e := range r.toldNow(t, true) {
				to[e.To]++
			}
			other := 0
			if shared {
				other = 1
			}
			if to["again"] != other || to["again-2"] != 1 {
				t.Errorf("shared %v: messages %v", shared, to)
			}
		})
	}
}
