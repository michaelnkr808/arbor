package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *branchRig) heldAs(t *testing.T, k programs.Kind, change func(*workspace.HeldMessage)) {
	t.Helper()
	mail := r.toldNow(t, true)
	if len(mail) != 1 {
		t.Fatalf("mail %+v", mail)
	}
	e := mail[0]
	h := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: e.Project, Agent: e.To, Program: k.Program,
		Pane: e.Pane, PID: e.PanePID, Process: "55/777", Text: MailText(e.From, e.Text), At: e.At, From: e.From}
	change(&h)
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(h.Project, h.Agent)] = h }); err != nil {
		t.Fatal(err)
	}
	if all, _ := r.h.ws.LoadHeld(); len(all) != 1 {
		t.Fatalf("held %+v", all)
	}
}

func TestAProjectMessageCutOffByAStopLeavesNoDraftAndIsToldOnceMore(t *testing.T) {
	for state, change := range map[string]func(*workspace.HeldMessage){
		"waiting": func(*workspace.HeldMessage) {},
		"stopped": func(h *workspace.HeldMessage) { h.Stopped = "again was restarted since" },
		"gone":    func(h *workspace.HeldMessage) { h.Stopped, h.Gone = "again is not listed", true },
		"in box":  func(h *workspace.HeldMessage) { h.State = workspace.HeldInBox },
	} {
		t.Run(state, func(t *testing.T) {
			eachToldAgain(t, func(t *testing.T, r *branchRig, k programs.Kind) {
				r.lead(t, "again")
				r.comesBack(t, k, false)
				r.heldAs(t, k, change)
				other := workspace.MailMessage{ID: workspace.NewHeldID(), Project: r.alpha.ID, To: "again", From: "helper", Text: "the tests pass", At: time.Now().UTC(), Pane: "%5", PanePID: 55}
				if err := r.h.ws.PostMail(other); err != nil {
					t.Fatal(err)
				}
				r.comesBack(t, k, false)
				if all, _ := r.h.ws.LoadHeld(); len(all) != 0 {
					t.Errorf("a dead draft holds the agent's place: %+v", all)
				}
				mail := r.toldNow(t, true)
				if len(mail) != 2 || mail[0].ID != other.ID || mail[1].From != workspace.MailFromArbor {
					t.Errorf("mail %+v", mail)
				}
				r.comesBack(t, k, false)
				if mail := r.toldNow(t, true); len(mail) != 0 {
					t.Errorf("told again: %+v", mail)
				}
			})
		})
	}
}

func TestAProjectMessageBeingSentIsLeftAlone(t *testing.T) {
	eachToldAgain(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		r.lead(t, "again")
		r.comesBack(t, k, false)
		r.heldAs(t, k, func(h *workspace.HeldMessage) {
			h.State, h.Sender, h.SendingAt = workspace.HeldSending, "w1", time.Now().UTC()
		})
		r.comesBack(t, k, false)
		if all, _ := r.h.ws.LoadHeld(); len(all) != 1 {
			t.Errorf("held %+v", all)
		}
		if mail := r.toldNow(t, true); len(mail) != 0 {
			t.Errorf("told while it is being told: %+v", mail)
		}
	})
}

func TestAProjectMessageStoppedLiveLetsLaterMailThrough(t *testing.T) {
	for _, id := range []string{programs.IDCodex, programs.IDGrok, programs.IDAntigravity, programs.IDMuse} {
		k := programs.ByID(id)
		for _, how := range []string{"restarted", "a day"} {
			t.Run(k.Name+" "+how, func(t *testing.T) {
				r, now := heldRig(t)
				project := r.cursor(t).ProjectID
				codexRun(t, r, 777)
				t.Setenv("FAKE_TMUX_PANEINFO", "ag\t"+k.Program+"\t100\t"+k.Program)
				a := &r.s.agents
				a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
				panes := []CodexPane{{Name: "ag", Runtime: k.Runtime, State: CodexIdle, PaneID: "%7", Path: "/w", ProjectID: project, Found: true}}
				if k.IsCodex() {
					a.CodexPanes = panes
				} else {
					a.BasicPanes = panes
				}
				a.OtherOpen = true
				path, pane, at := r.h.ws.BriefPromptPath(project, "ag"), "%7", now.Add(-25*time.Hour).UTC()
				if how == "restarted" {
					pane, at = "%8", now.UTC()
				}
				h := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: project, Agent: "ag", Program: k.Program, Pane: "%7", PID: 100,
					Process: "100/777", Text: MailText(workspace.MailFromArbor, againText(workspace.PlaceLead, path)), At: at, From: workspace.MailFromArbor}
				if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(project, "ag")] = h }); err != nil {
					t.Fatal(err)
				}
				if err := r.h.ws.KeepToldPlace(project, "ag", workspace.PlaceLead, false); err != nil {
					t.Fatal(err)
				}
				r.movePane(pane)
				r.setScreens(t, "_7", "busy\n")
				r.setScreens(t, "_8", "busy\n")
				r.tick(t)
				if place, _, _ := r.h.ws.ToldPlace(project, "ag"); place != "" {
					t.Errorf("counts as told: %q", place)
				}
				if err := r.h.ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: project, To: "ag", From: "helper", Text: "the tests pass", At: now.UTC().Add(-time.Hour), Pane: pane, PanePID: 100}); err != nil {
					t.Fatal(err)
				}
				for range 2 {
					r.tick(t)
				}
				if e := onlyHeld(t, r.heldFile(t)); e.From != "helper" || e.Stopped != "" {
					t.Errorf("held %+v, notice %q", e, r.h.notice)
				}
				if mail := r.mailFile(t); len(mail) != 0 {
					t.Errorf("mail %+v", mail)
				}
			})
		}
	}
}

func (r *answerRig) movePane(id string) {
	for _, panes := range [][]CodexPane{r.s.agents.CodexPanes, r.s.agents.BasicPanes} {
		for i := range panes {
			panes[i].PaneID = id
		}
	}
}

func TestAnUnreadProjectMessageTheMailboxDropsDoesNotCountAsTold(t *testing.T) {
	r, now := heldRig(t)
	project := r.cursor(t).ProjectID
	path := r.h.ws.BriefPromptPath(project, "ag")
	m := workspace.MailMessage{ID: workspace.NewHeldID(), Project: project, To: "ag", From: workspace.MailFromArbor, Text: againText(workspace.PlaceLead, path), At: now.Add(-25 * time.Hour).UTC(), Pane: "%7", PanePID: 4242}
	if err := r.h.ws.PostMail(m); err != nil {
		t.Fatal(err)
	}
	if err := r.h.ws.KeepToldPlace(project, "ag", workspace.PlaceLead, false); err != nil {
		t.Fatal(err)
	}
	r.tick(t)
	if place, _, _ := r.h.ws.ToldPlace(project, "ag"); place != "" || len(r.mailFile(t)) != 0 {
		t.Errorf("told %q, mail %+v", place, r.mailFile(t))
	}
}

func TestTheProjectMessageNeverSetsAnAgentToWork(t *testing.T) {
	eachToldAgain(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		for _, c := range []struct{ lead, waits string }{
			{"again", "wait for the owner before you do anything"},
			{"other", "wait for the owner or your lead before you do anything"},
		} {
			r.lead(t, c.lead)
			r.comesBack(t, k, false)
			mail := r.toldNow(t, true)
			if len(mail) != 1 {
				t.Fatalf("mail %+v", mail)
			}
			text := mail[0].Text
			if strings.Contains(strings.ToLower(text), "carry on") || !strings.Contains(text, "for your information only") || !strings.HasSuffix(text, c.waits+".") {
				t.Errorf("text %q", text)
			}
		}
	})
}

func TestALeadWhoseLongIdentityPushesItsLinesOutIsStillTold(t *testing.T) {
	long := "You are Px. " + strings.Repeat("word ", 1586) + "end"
	for _, name := range []string{"plan", "spec"} {
		eachToldProgram(t, func(t *testing.T, r *branchRig, k programs.Kind) {
			if !handsLines(k) {
				t.Skip("its lines go in a file, which holds them whole")
			}
			r.leadPromptAt(t, r.defaultLeadPrompt())
			r.lead(t, "plan")
			pos, want := startPos{}, "you are this project's lead"
			if name == "spec" {
				pos, want = startPos{specialist: true}, "you are a specialist in this project"
			}
			opts := tmuxdesk.StartOptions{Program: k.Program, Name: name, Dir: r.alpha.Path}
			first := long
			if k.FirstPrompt == programs.PromptArg {
				opts.Args, first = []string{long}, ""
			}
			msg, ok := r.s.startAgentAt(opts, r.alpha.ID, first, false, "Px", pos, nil)().(AgentStartedMsg)
			if !ok || msg.Err != nil || msg.LinesCut == "" {
				t.Fatalf("message %+v", msg)
			}
			if k.FirstPrompt == programs.PromptTyped {
				if mail := r.toldNow(t, false); len(mail) != 0 {
					t.Errorf("sent before its first message went in: %+v", mail)
				}
				msg.first.wentIn()
			}
			mail := r.toldNow(t, true)
			if len(mail) != 1 || mail[0].To != name || mail[0].Pane != "%7" || mail[0].PanePID != 4242 || !strings.Contains(mail[0].Text, want) ||
				strings.Contains(mail[0].Text, r.h.ws.LeadPromptCopyPath()) != (name == "plan") {
				t.Fatalf("mail %+v", mail)
			}
			if file := readText(t, r.h.ws.BriefPromptPath(r.alpha.ID, name)); !strings.Contains(file, r.h.ws.BriefPath(r.alpha.ID)) {
				t.Errorf("the file it is to read says %q", file)
			}
		})
	}
}

func TestAnAgentWhoseLinesWereCutIsNotToldTwice(t *testing.T) {
	long := "You are Px. " + strings.Repeat("word ", 1586) + "end"
	eachToldAgain(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		r.lead(t, "again")
		r.h.resolved = tmuxdesk.StartOptions{Program: k.Program, PromptFile: promptFileWith(t, long)}
		if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: k.Runtime, Dir: r.alpha.Path, Name: "again", ProjectID: r.alpha.ID, Role: "Px", NoConversation: true}); err != nil {
			t.Fatal(err)
		}
		if mail := r.toldNow(t, true); len(mail) != 1 {
			t.Errorf("mail %+v", mail)
		}
		r.comesBack(t, k, false)
		if mail := r.toldNow(t, true); len(mail) != 0 {
			t.Errorf("told twice: %+v", mail)
		}
	})
}

func TestAnAgentOfAnOlderArborIsToldOnlyWhatItsStartDidNotSay(t *testing.T) {
	const short, long = "You are Px.", "long"
	for name, c := range map[string]struct {
		role, prompt string
		file         func(ws *workspace.Workspace, project string) string
		lead         string
		leadPrompt   bool
		want         int
	}{
		"a reader": {role: "Px", prompt: short, lead: "other", want: 0, file: func(ws *workspace.Workspace, p string) string {
			return workspace.BriefLines(ws.BriefPath(p), "other", false)
		}},
		"a reader of another lead": {role: "Px", prompt: short, lead: "newer", want: 1, file: func(ws *workspace.Workspace, p string) string {
			return workspace.BriefLines(ws.BriefPath(p), "other", false)
		}},
		"a lead": {role: "Px", prompt: short, lead: "again", want: 0, file: func(ws *workspace.Workspace, p string) string {
			return workspace.BriefLines(ws.BriefPath(p), "again", true)
		}},
		"a lead that has a lead prompt now": {role: "Px", prompt: short, lead: "again", leadPrompt: true, want: 1, file: func(ws *workspace.Workspace, p string) string {
			return workspace.BriefLines(ws.BriefPath(p), "again", true)
		}},
		"a plain start, which got nothing": {lead: "other", want: 1, file: func(ws *workspace.Workspace, p string) string {
			return workspace.BriefLines(ws.BriefPath(p), "other", false)
		}},
		"an identity too long for the lines": {role: "Px", prompt: long, lead: "other", want: 1, file: func(ws *workspace.Workspace, p string) string {
			return workspace.BriefLines(ws.BriefPath(p), "other", false)
		}},
		"no file": {role: "Px", prompt: short, lead: "other", want: 1},
	} {
		t.Run(name, func(t *testing.T) {
			eachToldAgain(t, func(t *testing.T, r *branchRig, k programs.Kind) {
				if c.leadPrompt {
					r.leadPromptAt(t, r.defaultLeadPrompt())
				}
				r.lead(t, c.lead)
				if c.role != "" {
					prompt := c.prompt
					if prompt == long {
						prompt = strings.Repeat("word ", 1598)
					}
					r.h.resolved = tmuxdesk.StartOptions{Program: k.Program, PromptFile: promptFileWith(t, prompt)}
					r.s.agents.Started["again"] = StartedAgent{Role: c.role, At: time.Now()}
				}
				if c.file != nil {
					path := r.h.ws.BriefPromptPath(r.alpha.ID, "again")
					if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(c.file(r.h.ws, r.alpha.ID)), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				for i, want := range []int{c.want, 0} {
					r.comesBack(t, k, false)
					if mail := r.toldNow(t, true); len(mail) != want {
						t.Errorf("start %d: mail %+v, want %d", i+1, mail, want)
					}
				}
			})
		})
	}
}
