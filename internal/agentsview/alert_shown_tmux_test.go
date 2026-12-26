package agentsview

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/notify"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type shownWait struct {
	t      *testing.T
	k      programs.Kind
	m      *State
	run    func(...string) string
	script string
	pane   string
	pid    int
}

func arborWindow(t *testing.T) (socket, own string, run func(...string) string) {
	t.Helper()
	socket, run = privateTmux(t)
	own = run("new-session", "-d", "-s", "desk", "-x", "300", "-y", "50", "-P", "-F", "#{pane_id}", "sleep", "600")
	time.Sleep(1100 * time.Millisecond)
	return socket, own, run
}

func newShownWait(t *testing.T, k programs.Kind, socket, own string, run func(...string) string) *shownWait {
	t.Helper()
	m, _, alpha, _ := newState(t)
	c := claudecode.New()
	c.Bin = filepath.Join(t.TempDir(), "no-claude")
	m.EnableClaude(c)
	desk := tmuxdesk.New()
	desk.Socket, desk.ClaudeBin = socket, c.Bin
	desk.Getenv = func(name string) string {
		return map[string]string{"TMUX": "/tmp/tmux-test,1,0", "TMUX_PANE": own}[name]
	}
	m.EnableDesk(desk)
	m.SetOutsideOps(t.TempDir(), nil, nil)
	a := &shownWait{t: t, k: k, m: m, run: run, script: filepath.Join(t.TempDir(), k.Program)}
	if err := os.WriteFile(a.script, []byte("#!/bin/sh\necho $$ > \"$0.runs\"\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	a.start("new-session", "-d", "-s", k.ID, "-c", alpha.Path, "-x", "140", "-y", "50")
	t.Cleanup(func() { run("kill-session", "-t", "="+k.ID) })
	a.pane = run("list-panes", "-t", "="+k.ID+":", "-F", "#{pane_id}")
	a.settled()
	a.reopen()
	return a
}

func (a *shownWait) ask(pane, format string) string {
	return a.run("display-message", "-p", "-t", pane, format)
}

func (a *shownWait) start(tmux ...string) {
	a.t.Helper()
	a.run(append(tmux, "/usr/bin/env", "-u", "ARBOR_TEST_UNSET", a.script)...)
}

func (a *shownWait) seen() string {
	a.t.Helper()
	wrote, err := os.ReadFile(a.script + ".runs")
	return a.ask(a.pane, "pane #{pane_id} in #{session_name}, pid #{pane_pid}, dead #{pane_dead}, runs #{pane_current_command}, started as #{pane_start_command}, title #{pane_title}") +
		"\nthe stand-in wrote " + strconv.Quote(string(wrote)) + " " + errText(err) + "\nits screen:\n" + a.run("capture-pane", "-p", "-t", a.pane)
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (a *shownWait) settled() {
	a.t.Helper()
	runs := func() bool {
		wrote, _ := os.ReadFile(a.script + ".runs")
		pid, now, _ := strings.Cut(a.ask(a.pane, "#{pane_pid} #{pane_current_command}"), " ")
		return strings.TrimSpace(string(wrote)) == pid && !slices.Contains([]string{"sh", "dash", "bash", "zsh"}, now)
	}
	for end := time.Now().Add(15 * time.Second); !runs(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			a.t.Fatal("the stand-in never started: " + a.seen())
		}
	}
	pid, err := strconv.Atoi(a.ask(a.pane, "#{pane_pid}"))
	if err != nil {
		a.t.Fatal(err)
	}
	a.pid = pid
}

func (a *shownWait) reopen() {
	a.m.notify = notifyState{Notifier: &notify.Notifier{}, Now: time.Now, StartedAt: time.Now().Add(-time.Hour), Cfg: workspace.DefaultNotifyConfig()}
}

func (a *shownWait) draw(screen string) {
	a.t.Helper()
	tty, err := os.OpenFile(a.ask(a.pane, "#{pane_tty}"), os.O_WRONLY|syscall.O_NOCTTY, 0)
	if err != nil {
		a.t.Fatal(err)
	}
	defer tty.Close()
	drawn := "drawn-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if _, err := tty.WriteString("\033[H\033[2J\033[3J" + strings.TrimRight(screen, "\n") + "\033]2;" + drawn + "\007"); err != nil {
		a.t.Fatal(err)
	}
	for end := time.Now().Add(15 * time.Second); a.ask(a.pane, "#{pane_title}") != drawn; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			a.t.Fatal("the screen was never drawn, want the title " + drawn + ": " + a.seen())
		}
	}
}

func (a *shownWait) state(state claudecode.State, screen string) {
	a.t.Helper()
	if a.k.IsClaudeCode() {
		a.m.agents.Sessions = []claudecode.Session{{ID: "s1", Name: a.k.ID, Kind: "interactive", PID: a.pid, State: state, Cwd: a.m.host.UserHome(), Started: time.Now()}}
		return
	}
	a.draw(screen)
}

func (a *shownWait) asks(command string) {
	a.t.Helper()
	screen := ""
	if !a.k.IsClaudeCode() {
		screen = askScreen(a.t, a.k.ID, command)
	}
	a.state(claudecode.StateNeedsYou, screen)
}

func (a *shownWait) works() {
	a.t.Helper()
	a.state(claudecode.StateWorking, resizeScreen(a.t, a.k))
}

func (a *shownWait) alerts(polls int) int {
	a.t.Helper()
	rings := 0
	for range polls {
		a.m.agents.Polling = false
		msg, ok := pollMsgOf(a.m.pollNow())
		if !ok {
			a.t.Fatal("no poll")
		}
		a.m.handlePoll(msg)
		for _, ev := range a.m.notify.Pending {
			if ev.Kind == common.EventNeedsYou {
				rings++
			}
		}
		a.m.notify.Pending = nil
	}
	return rings
}

func (a *shownWait) want(what string, polls, want int) {
	a.t.Helper()
	if got := a.alerts(polls); got != want {
		a.t.Errorf("%s: %d alerts, want %d: %s", what, got, want, a.seen())
	}
}

func (a *shownWait) toggle(where string) {
	a.t.Helper()
	if _, err := a.m.sidebar.Toggle(context.Background(), tmuxdesk.Target{PaneID: a.pane, Session: a.k.ID, PID: a.pid}, a.k.Program); err != nil {
		if _, err = layoutWarning(err); err != nil {
			a.t.Fatalf("%v: %s", err, a.seen())
		}
	}
	if at := a.ask(a.pane, "#{session_name}"); at != where {
		a.t.Fatalf("the pane is in %q, want %q", at, where)
	}
}

func (a *shownWait) began(session string) int64 {
	a.t.Helper()
	secs, err := strconv.ParseInt(a.run("display-message", "-p", "-t", "="+session+":", "#{session_created}"), 10, 64)
	if err != nil {
		a.t.Fatal(err)
	}
	return secs
}

func TestShowingAWaitingAgentNeverAlertsForItAgain(t *testing.T) {
	socket, own, run := arborWindow(t)
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			a := newShownWait(t, k, socket, own, run)
			if a.began(k.ID) == a.began("desk") {
				t.Fatal("both sessions began in the same second: this test proves nothing")
			}
			a.asks("go test ./...")
			a.want("the question", 3, 1)
			for range 3 {
				a.toggle("desk")
				a.want("shown beside Arbor", 3, 0)
				a.toggle(k.ID)
				a.want("put away", 3, 0)
			}
			a.toggle("desk")
			a.want("shown again", 3, 0)
			a.reopen()
			a.want("Arbor opened again while it is shown", 3, 0)
			a.toggle(k.ID)
			a.reopen()
			a.want("Arbor opened again after it is put away", 3, 0)
		})
	}
}

func TestWhatIsNewStillAlertsAfterAnAgentWasShown(t *testing.T) {
	socket, own, run := arborWindow(t)
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			a := newShownWait(t, k, socket, own, run)
			a.works()
			a.want("working", 2, 0)
			a.toggle("desk")
			a.asks("go test ./...")
			a.want("a first question while shown", 3, 1)
			a.works()
			a.want("working again", 3, 0)
			a.asks("go test ./...")
			a.want("the same question after work", 3, 1)
			a.toggle(k.ID)
			a.want("put away", 3, 0)
			if k.IsClaudeCode() {
				return
			}
			a.asks("rm -r build")
			a.want("another question", 3, 1)
			a.start("respawn-pane", "-k", "-t", a.pane)
			a.settled()
			a.asks("rm -r build")
			a.want("a new process in the same pane", 3, 1)
			run("kill-session", "-t", "="+k.ID)
			a.start("new-session", "-d", "-s", k.ID, "-x", "140", "-y", "50")
			a.pane = run("list-panes", "-t", "="+k.ID+":", "-F", "#{pane_id}")
			a.settled()
			a.asks("rm -r build")
			a.want("a new agent under the same name", 3, 1)
		})
	}
}

func TestTheReleasedVersionsAlertedFileIsStillGood(t *testing.T) {
	socket, own, run := arborWindow(t)
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			a := newShownWait(t, k, socket, own, run)
			a.asks("go test ./...")
			key := k.RowKey(k.ID)
			if k.IsClaudeCode() {
				key = programs.ClaudeKey("s1")
			}
			released := func(began int64, at time.Time) {
				t.Helper()
				wait := map[string]any{"at": at}
				if !k.IsClaudeCode() {
					wait["began"] = began
				}
				b, err := json.Marshal(map[string]any{"waits": map[string]any{key: wait}})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(a.m.host.Workspace().Home(), workspace.AlertedFile), b, 0o600); err != nil {
					t.Fatal(err)
				}
				a.reopen()
			}
			for what, session := range map[string]string{"in its own session": k.ID, "beside Arbor": "desk"} {
				released(a.began(session), time.Now())
				a.want("told of "+what, 3, 0)
				a.toggle("desk")
				a.want("told of "+what+", then shown", 3, 0)
				a.toggle(k.ID)
				a.want("told of "+what+", then put away", 3, 0)
			}
			told := time.Now()
			time.Sleep(1100 * time.Millisecond)
			later := run("new-session", "-d", "-s", "later", "-x", "300", "-y", "50", "-P", "-F", "#{pane_id}", "sleep", "600")
			t.Cleanup(func() { run("kill-session", "-t", "=later") })
			a.m.desk.Getenv = func(name string) string {
				return map[string]string{"TMUX": "/tmp/tmux-test,1,0", "TMUX_PANE": later}[name]
			}
			if a.began("later") <= told.Unix() {
				t.Fatal("this Arbor's session is not newer than the alert: this test proves nothing")
			}
			released(a.began(k.ID), told)
			a.want("told before this Arbor opened", 3, 0)
			for range 2 {
				a.toggle("later")
				a.want("told before this Arbor opened, then shown", 3, 0)
				a.toggle(k.ID)
				a.want("told before this Arbor opened, then put away", 3, 0)
			}
			if !k.IsClaudeCode() {
				released(a.began(k.ID)-7200, time.Now().Add(-time.Hour))
				a.want("told of an earlier agent of the same name", 3, 1)
			}
		})
	}
}

func TestAPollThatCannotReadTheProcessDoesNotAlertAgain(t *testing.T) {
	for _, id := range askPrograms {
		r := newAskRig(t, id)
		r.s.notify = notifyState{Notifier: &notify.Notifier{}, Now: time.Now, StartedAt: time.Now().Add(-time.Hour), Cfg: workspace.DefaultNotifyConfig()}
		var got []int
		for _, p := range []struct {
			proc  int
			began time.Time
		}{{70, r.began}, {70, r.began}, {0, r.began.Add(-time.Hour)}, {0, r.began.Add(-time.Hour)}, {0, r.began}, {0, r.began}, {70, r.began}, {71, r.began}, {71, r.began}} {
			pane := r.pane(askScreen(t, id, "go test ./..."), "80x24")
			pane.proc, pane.Created = p.proc, p.began
			r.take(pane)
			got = append(got, len(r.s.notify.Pending))
			r.s.notify.Pending = nil
		}
		wantRings(t, id, got, 0, 1, 0, 0, 0, 0, 0, 0, 1)
	}
}
