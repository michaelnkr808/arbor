package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// :close of an agent Arbor did not start: when the stop is
// refused after /close ran (its process is no longer the one Arbor adopted),
// nothing is started, the close ends with "Not closed", and the agent stays
// one Arbor did not start. No real Claude, tmux or signal.
func TestCloseOfAHandAgentWhoseStopIsRefusedStartsNothing(t *testing.T) {
	e := newDeskEnv(t)
	web := e.a
	m := e.m
	e.inTmux(t, "arbor")
	t.Setenv("HOME", e.userHome)
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	m.leadSendFn = (&fakeSend{}).send

	const pid, start, sid = 7400, "Sat Nov 28 10:00:00 2026", "sess-hand"
	cards := t.TempDir()
	writeCard := func(procStart string) {
		card := `{"pid":7400,"sessionId":"` + sid + `","cwd":"` + web.Path + `","procStart":"` + procStart +
			`","kind":"interactive","tmux":"hand:@1.%74","status":"idle"}`
		if err := os.WriteFile(filepath.Join(cards, "7400.json"), []byte(card), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeCard(start)
	m.agents.SetOutsideOps(cards, func(p int) (string, error) {
		if p == pid {
			return start, nil
		}
		return "", os.ErrNotExist
	}, func(int, syscall.Signal) error {
		t.Error("a signal was sent")
		return nil
	})
	m.agents.SetLaunchReader(func(p int) ([]string, error) {
		if p != pid {
			return nil, os.ErrNotExist
		}
		return []string{"/usr/local/bin/claude", "--chrome", "--name", "hand", "--permission-mode", "acceptEdits"}, nil
	})
	real, err := filepath.EvalSymlinks(web.Path)
	if err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(e.userHome, ".claude", "projects", crew.Slug(real), sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.procs[pid] = 1
	e.setPanes("7400\thand\t%74\t" + web.Path + "\t")
	e.listing(fakeSession{ID: "ag000074", Name: "hand", Cwd: web.Path, State: "idle", Status: "idle", PID: pid, SessionID: sid})
	e.poll(t)

	started := 0
	wasStart := closeStart
	closeStart = func(*Model) func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
		return func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
			started++
			return tmuxdesk.Started{}, nil
		}
	}
	t.Cleanup(func() { closeStart = wasStart })

	selectAgent(t, m, "hand")
	if row, _ := m.agents.CursorRow(); row.Outside == nil {
		t.Fatalf("the hand agent is not outside: %+v", row)
	}
	colon(m, "close")
	if m.closing.phase != closeConfirm || m.closing.outside == nil {
		t.Fatalf("no question for the hand agent: %v %q", m.closing.phase, m.notice)
	}
	if got := m.closing.outside.flags; got != "--chrome" {
		t.Errorf("carried words %q", got)
	}
	node := m.closing.node
	// /close ran and finished (the waits are covered elsewhere); then the
	// process turns out not to be the one adopted any more.
	m.closing.phase, m.closing.token, m.closing.claimUntil = closeWaiting, "tok-hand", time.Now().Add(time.Minute)
	if err := m.ws.ClaimClose(m.closing.claimKey, workspace.CloseClaim{Token: "tok-hand", Until: m.closing.claimUntil}, time.Now()); err != nil {
		t.Fatal(err) // its claim, as y wrote it
	}
	cmd := m.closeStopNow(&m.closing)
	if cmd == nil {
		t.Fatalf("no stop: %q", m.notice)
	}
	writeCard("Sat Nov 28 11:11:11 2026")
	m.Update(cmd())
	if m.closing.phase != closeNone || !strings.HasPrefix(m.notice, "Not closed") {
		t.Errorf("after the refused stop: phase %v, notice %q", m.closing.phase, m.notice)
	}
	if started != 0 {
		t.Errorf("%d starts after a refused stop", started)
	}
	if n := m.tree.Get(node); n == nil || !n.Outside || n.Paused || n.AgentFlags != "" {
		t.Errorf("the node after a refused stop = %+v", n)
	}
}

func TestTheCloseClaimOfAHandAgentIsTheSameBeforeAndAfterItsAskedNameIsWritten(t *testing.T) {
	e := newDeskEnv(t)
	web := e.a
	m := e.m
	e.inTmux(t, "arbor")
	t.Setenv("HOME", e.userHome)
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	m.leadSendFn = (&fakeSend{}).send

	const pid, start, sid = 7400, "Sat Nov 28 10:00:00 2026", "sess-arb97"
	cards := t.TempDir()
	writeCard := func(procStart string) {
		card := `{"pid":7400,"sessionId":"` + sid + `","cwd":"` + web.Path + `","procStart":"` + procStart +
			`","kind":"interactive","tmux":"arb-97:@1.%74","status":"idle"}`
		if err := os.WriteFile(filepath.Join(cards, "7400.json"), []byte(card), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeCard(start)
	m.agents.SetOutsideOps(cards, func(p int) (string, error) {
		if p == pid {
			return start, nil
		}
		return "", os.ErrNotExist
	}, func(int, syscall.Signal) error {
		t.Error("a signal was sent")
		return nil
	})
	m.agents.SetLaunchReader(func(p int) ([]string, error) {
		if p != pid {
			return nil, os.ErrNotExist
		}
		return []string{"/usr/local/bin/claude", "--chrome", "--name", "arb-97", "--permission-mode", "acceptEdits"}, nil
	})
	real, err := filepath.EvalSymlinks(web.Path)
	if err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(e.userHome, ".claude", "projects", crew.Slug(real), sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.procs[pid] = 1
	e.setPanes("7400\tarb-97\t%74\t" + web.Path + "\t")
	e.listing(fakeSession{ID: "ag000074", Name: "arb-97", Cwd: web.Path, State: "idle", Status: "idle", PID: pid, SessionID: sid})
	e.poll(t)

	started := 0
	wasStart := closeStart
	closeStart = func(*Model) func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
		return func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
			started++
			return tmuxdesk.Started{}, nil
		}
	}
	t.Cleanup(func() { closeStart = wasStart })

	selectAgent(t, m, "arb-97")
	colon(m, "close")
	if m.closing.phase != closeConfirm || m.closing.outside == nil {
		t.Fatalf("no question for the hand agent: %v %q", m.closing.phase, m.notice)
	}
	claimed := m.closing.claimKey
	m.tv.ClaudeNodeFor(m.closing.listID).AskedName = "arb-97"
	for _, row := range m.agents.RestartRows() {
		if row.ListID == m.closing.listID {
			if after := workspace.CloseKey(row.ProjectID, agentSeriesName(row, m.askedNameOf(row))); after != claimed {
				t.Errorf("the key was %q at the claim and is %q once the asked name is written", claimed, after)
			}
		}
	}
}
