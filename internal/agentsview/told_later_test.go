package agentsview

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *unlistedRig) loses(t *testing.T) {
	t.Helper()
	if _, err := r.h.ws.ChangeHeldMail(func(all map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) {
		clear(all)
		*mail = nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAProjectMessageThatWasLostIsToldAgainWithNoRestart(t *testing.T) {
	eachUnlistedWay(t, func(t *testing.T, r *unlistedRig, way string, starts func(t *testing.T)) {
		starts(t)
		r.lists("again")
		r.loses(t)
		r.polls(t, 1)
		if held, mail := r.waiting(t); len(held)+len(mail) != 0 {
			t.Fatalf("again at once: held %+v, mail %+v", held, mail)
		}
		r.now = r.now.Add(retellGap)
		r.polls(t, 1)
		held, mail := r.waiting(t)
		if len(held) != 1 || len(mail) != 0 || held[0].Pane != r.paneID() || !strings.Contains(held[0].Text, "you are this project's lead") {
			t.Fatalf("held %+v, mail %+v, notice %q", held, mail, r.h.notice)
		}
		r.now = r.now.Add(2 * retellGap)
		r.polls(t, 2)
		if held, mail := r.waiting(t); len(held) != 1 || len(mail) != 0 {
			t.Errorf("told twice: held %+v, mail %+v", held, mail)
		}
		r.h.ws.ToldArrived(r.alpha.ID, "again")
		r.loses(t)
		r.now = r.now.Add(2 * retellGap)
		r.polls(t, 2)
		if held, mail := r.waiting(t); len(held)+len(mail) != 0 {
			t.Errorf("told although it arrived: held %+v, mail %+v", held, mail)
		}
	})
}

func TestAProjectMessageDroppedForAnyReasonCountsAsNotToldAndIsTriedAgain(t *testing.T) {
	eachUnlisted(t, func(t *testing.T, r *unlistedRig) {
		for name, drop := range map[string]func(){
			"older than a day": func() { r.now = r.now.Add(heldMaxAge + time.Hour) },
			"its pane ran something else": func() {
				r.lists("again")
				r.polls(t, 1)
				if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
					for key, e := range all {
						e.Stopped = "again's pane isn't running the agent any more"
						all[key] = e
					}
				}); err != nil {
					t.Fatal(err)
				}
				r.now = r.now.Add(retellGap)
			},
		} {
			if err := r.h.ws.KeepToldPlace(r.alpha.ID, "again", "", false); err != nil {
				t.Fatal(err)
			}
			r.loses(t)
			r.ways()[":restart"](t)
			drop()
			r.lists("again")
			r.polls(t, 1)
			if len(r.h.notice) == 0 {
				t.Errorf("%s: nothing said", name)
			}
			r.now = r.now.Add(retellGap)
			r.polls(t, 1)
			held, mail := r.waiting(t)
			if len(held) != 1 || len(mail) != 0 || held[0].Stopped != "" || r.now.Sub(held[0].At) > time.Minute {
				t.Errorf("%s: held %+v, mail %+v, notice %q", name, held, mail, r.h.notice)
			}
		}
	})
}

func TestManyRestartsLoseNoProjectMessage(t *testing.T) {
	eachUnlistedWay(t, func(t *testing.T, r *unlistedRig, way string, starts func(t *testing.T)) {
		const restarts = 24
		told := 0
		for i := range restarts {
			lead := "again"
			if i%2 == 1 && way != ":close" {
				lead = "other"
			}
			r.lead(t, lead)
			starts(t)
			switch i % 4 {
			case 1:
				r.polls(t, 1)
			case 2:
				r.polls(t, 2)
				r.lists()
				r.polls(t, 1)
			case 3:
				r.lists()
				r.polls(t, 1)
			}
			r.lists("again")
			r.polls(t, 1)
			held, mail := r.waiting(t)
			if len(held) != 1 || len(mail) != 0 || held[0].Pane != r.paneID() || held[0].Stopped != "" {
				t.Errorf("start %d: held %+v, mail %+v, notice %q", i+1, held, mail, r.h.notice)
				continue
			}
			told++
			r.h.ws.ToldArrived(r.alpha.ID, "again")
			r.loses(t)
		}
		if told != restarts {
			t.Errorf("%d of %d told", told, restarts)
		}
	})
}

func TestManyRestartsOnARealTmuxLoseNoProjectMessage(t *testing.T) {
	path := os.Getenv("PATH")
	eachUnlisted(t, func(t *testing.T, r *unlistedRig) {
		t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+path)
		bin, socket, run := wTmux(t)
		d := r.s.desk
		d.TmuxBin, d.Socket, d.ReadJob = bin, socket, tmuxdesk.New().ReadJob
		pid, stand := 0, agentStandIn(t, r.k.Program)
		r.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
			if pid != 0 {
				run("kill-session", "-t", "="+o.Name)
			}
			pane := ""
			if _, err := fmt.Sscanf(run("new-session", "-d", "-s", o.Name, "-P", "-F", "#{pane_id} #{pane_pid}", stand), "%s %d", &pane, &pid); err != nil {
				return tmuxdesk.Started{}, false, err
			}
			return tmuxdesk.Started{Name: o.Name, Pane: pane, PID: pid}, false, nil
		})
		for i := range 20 {
			r.lead(t, []string{"again", "other"}[i%2])
			r.ways()[[]string{":restart", "w and back", "R"}[i%3]](t)
			r.polls(t, 2)
			_, mail := r.waiting(t)
			if len(mail) != 1 || mail[0].PanePID != pid {
				t.Fatalf("start %d, before the list knows it: mail %+v, notice %q", i+1, mail, r.h.notice)
			}
			if _, err := fmt.Sscanf(mail[0].Pane, "%%%d", &r.pane); err != nil {
				t.Fatal(err)
			}
			r.lists("again")
			r.polls(t, 2)
			held, mail := r.waiting(t)
			if len(held) != 1 || len(mail) != 0 || held[0].Pane != r.paneID() || held[0].Stopped != "" {
				t.Fatalf("start %d: held %+v, mail %+v, notice %q", i+1, held, mail, r.h.notice)
			}
			r.h.ws.ToldArrived(r.alpha.ID, "again")
			r.loses(t)
		}
	})
}

func TestAProjectMessageThatGoesInCountsAsArrived(t *testing.T) {
	eachUnlisted(t, func(t *testing.T, r *unlistedRig) {
		if !r.k.IsCodex() {
			t.Skip("the send is the same for every program; Codex's screen is the one drawn here")
		}
		r.ways()[":restart"](t)
		text := r.toldNow(t, false)[0]
		dir := t.TempDir()
		a := answerRig{s: r.s, h: r.h, dir: dir}
		typed := MailText(text.From, text.Text)
		a.setScreens(t, strings.Replace(r.paneID(), "%", "_", 1), codexIdleBox, codexIdleBox, "  gpt\n\n› "+typed+"\n\n  ? for shortcuts\n")
		t.Setenv("FAKE_TMUX_CAPDIR", dir)
		d := r.s.desk
		d.SettleDelay, d.PollEvery, d.EnterDelay = 0, 5*time.Millisecond, 0
		if _, waits := r.h.ws.Telling(r.alpha.ID, "again"); !waits {
			t.Error("not noted as on its way")
		}
		r.lists("again")
		r.polls(t, 1)
		held, mail := r.waiting(t)
		if _, waits := r.h.ws.Telling(r.alpha.ID, "again"); waits || len(held)+len(mail) != 0 {
			t.Errorf("still waits %v, held %+v, mail %+v, notice %q", waits, held, mail, r.h.notice)
		}
		if place, _, _ := r.h.ws.ToldPlace(r.alpha.ID, "again"); place != workspace.PlaceLead {
			t.Errorf("told %q", place)
		}
	})
}

func TestAMessageACodexAgentLeftForOneJustStartedAgainWaitsForTheList(t *testing.T) {
	r, now := heldRig(t)
	t.Setenv("FAKE_TMUX_OWN", "4242")
	project := r.cursor(t).ProjectID
	dir := r.codexSender(t, "cx1")
	r.s.agents.Started = map[string]StartedAgent{}
	r.s.agents.Started["new"] = StartedAgent{At: *now, ProjectID: project, Pane: "%9", PID: 90, Program: tmuxdesk.ProgramCodex}
	r.dropMail(t, dir, project, "new", "the tests pass")
	runDrops(t, r.s, r.s.mailDropTick())
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatalf("left %v, notice %q", left, r.h.notice)
	}
	*now = now.Add(startShownWithin + time.Second)
	runDrops(t, r.s, r.s.mailDropTick())
	if left, _ := os.ReadDir(dir); len(left) != 0 || !strings.Contains(r.h.notice, "was not sent") {
		t.Errorf("left %v, notice %q", left, r.h.notice)
	}
}
