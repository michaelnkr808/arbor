package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
)

type actCall struct {
	machine machines.Machine
	req     machines.ActRequest
}

type actStub struct {
	mu    sync.Mutex
	calls []actCall
	reply func(req machines.ActRequest) (machines.ActResult, error)
}

func stubAct(t *testing.T, reply func(req machines.ActRequest) (machines.ActResult, error)) *actStub {
	t.Helper()
	s := &actStub{reply: reply}
	old := remoteActRun
	remoteActRun = func(_ context.Context, m machines.Machine, req machines.ActRequest) (machines.ActResult, error) {
		s.mu.Lock()
		s.calls = append(s.calls, actCall{machine: m, req: req})
		s.mu.Unlock()
		return s.reply(req)
	}
	t.Cleanup(func() { remoteActRun = old })
	return s
}

func (s *actStub) sent() []actCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]actCall{}, s.calls...)
}

const alphaRow = "remote:studio:claude:a"

func TestRemoteReplyIsSentOverSSHAndNeverTypedHere(t *testing.T) {
	g := newGuardScene(t, false)
	stub := stubAct(t, func(req machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "sent to alpha"}, nil
	})
	tmux, side, _, _ := g.pressOn(t, alphaRow, "r")
	if g.m.remote.mode != remoteReply || g.m.notice == refusal || touchesLocal(tmux, side) || len(tmux) != 0 {
		t.Fatalf("r: mode %v, notice %q, tmux %q, swaps %q", g.m.remote.mode, g.m.notice, tmux, side)
	}
	screen := ansi.Strip(g.m.View())
	if !strings.Contains(screen, "Reply to alpha on studio") {
		t.Fatalf("the box is not drawn:\n%s", screen)
	}
	keys := []string{"h", "i", " ", "t", "h", "e", "r", "e"}
	tmux, side, _, _ = g.pressOn(t, alphaRow, keys...)
	g.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("; $(rm x)\r\nline two\x1b[31m!"), Paste: true})
	if got := g.m.remote.area().Value(); got != "hi there; $(rm x)\nline two!" {
		t.Fatalf("the box holds %q", got)
	}
	more, swaps, _, _ := g.pressOn(t, alphaRow, "enter")
	tmux, side = append(tmux, more...), append(side, swaps...)
	if touchesLocal(tmux, side) || len(tmux) != 0 {
		t.Fatalf("a local call: tmux %q, swaps %q", tmux, side)
	}
	for _, call := range side {
		if strings.HasPrefix(call, "toggle") {
			t.Fatalf("a show was asked for: %q", call)
		}
	}
	calls := stub.sent()
	if len(calls) != 1 {
		t.Fatalf("%d requests went out", len(calls))
	}
	c := calls[0]
	if c.machine.Dest != "studio.local" || c.req.Act != machines.ActReply || c.req.ID != "claude:a" || c.req.Pane != "%400" ||
		c.req.Text != "hi there; $(rm x)\nline two!" || c.req.Version != machines.ActVersion {
		t.Fatalf("the request: %+v to %+v", c.req, c.machine)
	}
	if g.m.remote.open() || g.m.remote.busy || g.m.notice != "On studio: sent to alpha" {
		t.Fatalf("after the send: open %v, busy %v, notice %q", g.m.remote.open(), g.m.remote.busy, g.m.notice)
	}
}

func TestRemoteReplyEscAndEmptySendNothing(t *testing.T) {
	g := newGuardScene(t, false)
	stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) { return machines.ActResult{}, errors.New("no") })
	g.pressOn(t, alphaRow, "r", "x", "esc")
	if g.m.remote.open() || g.m.notice != "Nothing sent" {
		t.Fatalf("Esc: open %v, notice %q", g.m.remote.open(), g.m.notice)
	}
	g.pressOn(t, alphaRow, "r", "enter")
	if g.m.remote.open() || !strings.HasPrefix(g.m.notice, "Nothing sent: the box was empty") {
		t.Fatalf("empty: open %v, notice %q", g.m.remote.open(), g.m.notice)
	}
	if n := len(stub.sent()); n != 0 {
		t.Fatalf("%d requests went out", n)
	}
}

func TestRemoteAnswerShowsTheQuestionAndSendsTheDigitForIt(t *testing.T) {
	g := newGuardScene(t, false)
	stub := stubAct(t, func(req machines.ActRequest) (machines.ActResult, error) {
		if req.Act == machines.ActPrompt {
			return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "alpha asks", Block: "Run it?\n1. Yes\n2. No",
				Above: []string{"Bash command", "make test"}, Options: []machines.ActOption{{Number: 1, Label: "Yes"}, {Number: 2, Label: "No"}}}, nil
		}
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "answered alpha: No"}, nil
	})
	tmux, side, _, _ := g.pressOn(t, alphaRow, "A")
	if g.m.remote.mode != remoteAnswer || touchesLocal(tmux, side) {
		t.Fatalf("A: mode %v, notice %q", g.m.remote.mode, g.m.notice)
	}
	screen := ansi.Strip(g.m.View())
	for _, want := range []string{"alpha on studio asks", "make test", "2. No"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("the question does not show %q:\n%s", want, screen)
		}
	}
	g.pressOn(t, alphaRow, "7")
	if g.m.remote.mode != remoteAnswer || len(stub.sent()) != 1 {
		t.Fatalf("an option that is not there: mode %v, %d requests", g.m.remote.mode, len(stub.sent()))
	}
	g.pressOn(t, alphaRow, "2")
	calls := stub.sent()
	if len(calls) != 2 || calls[1].req.Act != machines.ActAnswer || calls[1].req.Choice != 2 || calls[1].req.Block != "Run it?\n1. Yes\n2. No" {
		t.Fatalf("the answer: %+v", calls)
	}
	if g.m.remote.open() || g.m.notice != "On studio: answered alpha: No" {
		t.Fatalf("after: open %v, notice %q", g.m.remote.open(), g.m.notice)
	}
}

func TestRemoteRefusalsAreSaidAsTheFarSideSaidThem(t *testing.T) {
	g := newGuardScene(t, false)
	stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Said: "nothing sent to alpha: the agent's input box already holds text"}, nil
	})
	g.pressOn(t, alphaRow, "r", "x", "enter")
	if g.m.notice != "On studio: nothing sent to alpha: the agent's input box already holds text" {
		t.Fatalf("the notice is %q", g.m.notice)
	}
	g.pressOn(t, alphaRow, "A")
	if g.m.remote.open() || g.m.notice != "On studio: nothing sent to alpha: the agent's input box already holds text" {
		t.Fatalf("A with no question: open %v, notice %q", g.m.remote.open(), g.m.notice)
	}
}

func TestRemoteActOnAnOlderArborSaysUpdateIt(t *testing.T) {
	g := newGuardScene(t, false)
	old := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(old, []byte("#!/bin/sh\ncat >/dev/null\necho 'flag provided but not defined: -act' >&2\nexit 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARBOR_SSH", old)
	g.pressOn(t, alphaRow, "r", "h", "i", "enter")
	if !strings.Contains(g.m.notice, "Not sent to alpha on studio") || !strings.Contains(g.m.notice, "update Arbor there") {
		t.Fatalf("the notice is %q", g.m.notice)
	}
}

func TestRemoteCloseAsksFirstThenSendsOverSSH(t *testing.T) {
	g := newGuardScene(t, false)
	stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "closing alpha: it wraps up, then starts again as a new conversation"}, nil
	})
	tmux, side, _, _ := g.pressOn(t, alphaRow, typed("close")...)
	if g.m.remote.mode != remoteClose || g.m.notice == refusal || touchesLocal(tmux, side) || len(stub.sent()) != 0 {
		t.Fatalf(":close: mode %v, notice %q", g.m.remote.mode, g.m.notice)
	}
	if screen := ansi.Strip(g.m.View()); !strings.Contains(screen, "Close alpha on studio?") {
		t.Fatalf("the question is not drawn:\n%s", screen)
	}
	g.pressOn(t, alphaRow, "n")
	if g.m.remote.open() || g.m.notice != "Not closed" || len(stub.sent()) != 0 {
		t.Fatalf("n: open %v, notice %q", g.m.remote.open(), g.m.notice)
	}
	g.pressOn(t, alphaRow, typed("close")...)
	tmux, side, _, _ = g.pressOn(t, alphaRow, "y")
	calls := stub.sent()
	if len(calls) != 1 || calls[0].req.Act != machines.ActClose || calls[0].req.ID != "claude:a" || calls[0].req.Pane != "%400" || touchesLocal(tmux, side) {
		t.Fatalf("y: %+v", calls)
	}
	if !strings.HasPrefix(g.m.notice, "On studio: closing alpha") {
		t.Fatalf("the notice is %q", g.m.notice)
	}
}

func TestRemoteHeadingAndUnconnectedMachineSendNothing(t *testing.T) {
	g := newGuardScene(t, false)
	stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) { return machines.ActResult{}, nil })
	for _, k := range []string{"r", "A"} {
		g.pressOn(t, "head:machine:studio", k)
		if g.m.notice != refusal || g.m.remote.open() {
			t.Errorf("%s on the heading: notice %q", k, g.m.notice)
		}
	}
	g.pressOn(t, "head:machine:studio", typed("close")...)
	if g.m.notice != "Put the cursor on one of studio's agents to close it there" || g.m.remote.open() {
		t.Errorf(":close on the heading: notice %q", g.m.notice)
	}
	st := connectedTo("studio", studioRows(g.a.Name)...)
	st.Phase, st.Reason = machines.Unreachable, "Connection refused"
	withStatuses(g.m, st)
	g.m.Update(windowSize(140, 40))
	g.m.agents.SetCursorKey(alphaRow)
	press(g.m, "r")
	if g.m.remote.open() || !strings.Contains(g.m.notice, "studio is not connected") {
		t.Errorf("r while studio is away: open %v, notice %q", g.m.remote.open(), g.m.notice)
	}
	if n := len(stub.sent()); n != 0 {
		t.Fatalf("%d requests went out", n)
	}
}

func TestACloseRequestFromAnotherComputerRunsThisDesksClose(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	home := m.ws.Home()
	var spec, solo struct{ key, pane string }
	for _, x := range m.agents.RestartRows() {
		switch x.Name {
		case "spec":
			spec.key, spec.pane = x.Key, x.Pane
		case "solo":
			solo.key, solo.pane = x.Key, x.Pane
		}
	}
	if spec.key == "" || solo.key == "" || !machines.ValidPane(spec.pane) {
		t.Fatalf("spec %+v, solo %+v", spec, solo)
	}
	if err := RequestRemoteClose(home, spec.pane, spec.key+"x", "t0", time.Now()); err != nil {
		t.Fatal(err)
	}
	settleKey(m, m.waitTick(), 0)
	if _, _, ok := RemoteCloseAnswer(home, spec.pane, "t0"); ok || m.closing.phase != closeNone {
		t.Fatal("a request for a row this desk does not list was taken")
	}
	DropRemoteClose(home, spec.pane, "t0")
	if remoteCloseWaiting(home) {
		t.Fatal("the dropped request is still there")
	}

	if err := RequestRemoteClose(home, spec.pane, spec.key, "t1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if !remoteCloseWaiting(home) {
		t.Fatal("the request does not wake the look")
	}
	settleKey(m, m.waitTick(), 0)
	said, done, ok := RemoteCloseAnswer(home, spec.pane, "t1")
	if !ok || !done || !strings.HasPrefix(said, "closing spec") {
		t.Fatalf("the answer: %q done %v ok %v (notice %q)", said, done, ok, m.notice)
	}
	if m.closing.phase == closeNone || m.closing.key != spec.key {
		t.Fatalf("no close runs: phase %v key %q", m.closing.phase, m.closing.key)
	}
	if remoteCloseWaiting(home) {
		t.Fatal("the request was left behind")
	}

	if err := RequestRemoteClose(home, solo.pane, solo.key, "t2", time.Now()); err != nil {
		t.Fatal(err)
	}
	settleKey(m, m.waitTick(), 0)
	said, done, ok = RemoteCloseAnswer(home, solo.pane, "t2")
	if !ok || done || !strings.Contains(said, "a close is already under way there") {
		t.Fatalf("a second close: %q done %v ok %v", said, done, ok)
	}

	if err := RequestRemoteClose(home, solo.pane, solo.key, "t3", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	settleKey(m, m.waitTick(), 0)
	if _, _, ok := RemoteCloseAnswer(home, solo.pane, "t3"); ok || remoteCloseWaiting(home) {
		t.Fatal("an old request was taken or kept")
	}
}

func TestACloseRequestWaitsForNobodyTypingHere(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	home := m.ws.Home()
	key, pane := "", ""
	for _, x := range m.agents.RestartRows() {
		if x.Name == "spec" {
			key, pane = x.Key, x.Pane
		}
	}
	press(m, ":")
	if err := RequestRemoteClose(home, pane, key, "t", time.Now()); err != nil {
		t.Fatal(err)
	}
	settleKey(m, m.waitTick(), 0)
	said, done, ok := RemoteCloseAnswer(home, pane, "t")
	if !ok || done || !strings.Contains(said, "in the middle of typing") || m.closing.phase != closeNone {
		t.Fatalf("the answer: %q done %v ok %v, phase %v", said, done, ok, m.closing.phase)
	}
}
