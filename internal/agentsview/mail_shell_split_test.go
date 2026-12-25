package agentsview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func agentStandIn(t *testing.T, program string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), program)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nsleep 600\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func (r *unlistedRig) mails(t *testing.T, text string, pane int) {
	t.Helper()
	r.now = r.now.Add(time.Second)
	m := workspace.MailMessage{ID: workspace.NewHeldID(), Project: r.alpha.ID, To: "again", From: "helper", Text: text, At: r.now.UTC(), Pane: fmt.Sprintf("%%%d", pane), PanePID: 1000 + pane}
	if err := r.h.ws.PostMail(m); err != nil {
		t.Fatal(err)
	}
}

func TestMailForAShellSplitIsDroppedAndTheNextOneGoesIn(t *testing.T) {
	eachUnlisted(t, func(t *testing.T, r *unlistedRig) {
		r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) { return map[int]int{1009: 1}, nil }
		if err := os.WriteFile(filepath.Join(r.panes, "%9"), []byte("1009 again bash\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		r.mails(t, "for the shell", 9)
		r.polls(t, 1)
		if held, mail := r.waiting(t); len(held)+len(mail) != 0 || !strings.Contains(r.h.notice, "was not delivered") {
			t.Errorf("held %+v, mail %+v, notice %q", held, mail, r.h.notice)
		}
		r.mails(t, "for the shell again", 9)
		r.mails(t, "for the agent", r.pane)
		r.polls(t, 2)
		held, mail := r.waiting(t)
		if len(held) != 1 || len(mail) != 0 || !strings.Contains(held[0].Text, "for the agent") {
			t.Errorf("held %+v, mail %+v, notice %q", held, mail, r.h.notice)
		}
	})
}

func TestMailForTheListedRunDoesNotWaitBehindMailForAnotherPane(t *testing.T) {
	eachUnlisted(t, func(t *testing.T, r *unlistedRig) {
		r.runs(t, 9, "again")
		r.mails(t, "for the new run", 9)
		r.mails(t, "for the listed run", r.pane)
		r.polls(t, 2)
		held, mail := r.waiting(t)
		if len(held) != 1 || len(mail) != 1 || !strings.Contains(held[0].Text, "for the listed run") || mail[0].Text != "for the new run" {
			t.Errorf("held %+v, mail %+v, notice %q", held, mail, r.h.notice)
		}
	})
}

func TestOnlyAPaneThatRunsAnAgentIsWaitedFor(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			r, now := heldRig(t)
			bin, socket, run := wTmux(t)
			d := r.s.desk
			d.TmuxBin, d.Socket, d.ReadProcessTable, d.ReadArgv = bin, socket, tmuxdesk.New().ReadProcessTable, tmuxdesk.New().ReadArgv
			project := r.cursor(t).ProjectID
			stand := agentStandIn(t, k.Program)
			listed := run("new-session", "-d", "-s", "ag", "-P", "-F", "#{pane_id}", stand)
			for name, c := range map[string]struct {
				command []string
				waits   bool
			}{
				"a shell":               {[]string{"/bin/sh"}, false},
				"another program":       {[]string{"sleep", "600"}, false},
				"the agent":             {[]string{stand}, true},
				"the agent below shell": {[]string{"/bin/sh", "-c", stand + "; true"}, true},
			} {
				m := workspace.MailMessage{ID: workspace.NewHeldID(), Project: project, To: "ag", From: "lead", Text: name, At: now.UTC()}
				if _, err := fmt.Sscanf(run(append([]string{"split-window", "-t", "=ag:", "-P", "-F", "#{pane_id} #{pane_pid}"}, c.command...)...), "%s %d", &m.Pane, &m.PanePID); err != nil {
					t.Fatal(err)
				}
				if err := r.h.ws.PostMail(m); err != nil {
					t.Fatal(err)
				}
				time.Sleep(300 * time.Millisecond)
				target := answerTarget{Name: "ag", Program: k.Program, Pane: tmuxdesk.Target{Session: "ag", PaneID: listed}}
				msg := r.s.dropOldMail(workspace.HeldKey(project, "ag"), m, target)().(heldMsg)
				if waits := msg.refused == "" && !msg.sent; msg.err != nil || waits != c.waits {
					t.Errorf("%s: waits %v, message %+v", name, waits, msg)
				}
				run("kill-pane", "-t", m.Pane)
			}
		})
	}
}

func TestAProjectMessagesArrivalIsNotedBeforeItIsRemoved(t *testing.T) {
	eachUnlisted(t, func(t *testing.T, r *unlistedRig) {
		if !r.k.IsCodex() {
			t.Skip("the send is the same for every program; Codex's screen is the one drawn here")
		}
		r.ways()[":restart"](t)
		text := r.toldNow(t, false)[0]
		dir := t.TempDir()
		a := answerRig{s: r.s, h: r.h, dir: dir}
		a.setScreens(t, strings.Replace(r.paneID(), "%", "_", 1), codexIdleBox, codexIdleBox, "  gpt\n\n› "+MailText(text.From, text.Text)+"\n\n  ? for shortcuts\n")
		t.Setenv("FAKE_TMUX_CAPDIR", dir)
		d := r.s.desk
		d.SettleDelay, d.PollEvery, d.EnterDelay = 0, 5*time.Millisecond, 0
		noted := make(chan bool, 1)
		was := heldStamped
		t.Cleanup(func() { heldStamped = was })
		heldStamped = func() {
			locked := make(chan struct{})
			go func() {
				_, _ = r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
					close(locked)
					arrived := false
					for end := time.Now().Add(2 * time.Second); !arrived && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
						_, waits := r.h.ws.Telling(r.alpha.ID, "again")
						arrived = !waits
					}
					noted <- arrived && len(all) == 1
				})
			}()
			<-locked
		}
		r.lists("again")
		r.polls(t, 1)
		if !<-noted {
			t.Error("the message could be removed with its arrival not noted")
		}
		if held, mail := r.waiting(t); len(held)+len(mail) != 0 {
			t.Errorf("held %+v, mail %+v, notice %q", held, mail, r.h.notice)
		}
	})
}
