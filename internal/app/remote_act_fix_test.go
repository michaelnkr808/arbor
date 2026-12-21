package app

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/machines"
)

func remoteCloseOf(t *testing.T, m *Model, name string) (key, pane string) {
	t.Helper()
	for _, x := range m.agents.RestartRows() {
		if x.Name == name {
			key, pane = x.Key, x.Pane
		}
	}
	if key == "" || !machines.ValidPane(pane) {
		t.Fatalf("no row with a pane for %s: %q %q", name, key, pane)
	}
	return key, pane
}

func askRemoteClose(t *testing.T, m *Model, key, pane, token string) (string, bool, bool) {
	t.Helper()
	if err := RequestRemoteClose(m.ws.Home(), pane, key, token, time.Now()); err != nil {
		t.Fatal(err)
	}
	settleKey(m, m.waitTick(), 0)
	return RemoteCloseAnswer(m.ws.Home(), pane, token)
}

func TestCloseWithAnArgumentOnARemoteRowIsTheLocalClose(t *testing.T) {
	g := newGuardScene(t, false)
	stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "closing alpha"}, nil
	})
	for _, word := range []string{"close off", "close nobody-by-that-name"} {
		g.pressOn(t, alphaRow, typed(word)...)
		if g.m.remote.open() || strings.Contains(g.m.notice, "alpha on studio") {
			t.Errorf(":%s on studio's row asked to close it there: mode %v, notice %q", word, g.m.remote.mode, g.m.notice)
		}
		g.m.remote.shut()
	}
	if n := len(stub.sent()); n != 0 {
		t.Fatalf("%d requests went out", n)
	}
}

func TestARemoteCloseOfAMaybeTypedWrapUpIsRefusedWithItsReason(t *testing.T) {
	noCloseCommand(t)
	r := newCloseEnv(t)
	r.leaveMaybeSent(t, "spec")
	before := len(r.send.all())
	key, pane := remoteCloseOf(t, r.m, "spec")
	said, done, ok := askRemoteClose(t, r.m, key, pane, "t")
	if !ok || done || strings.Contains(said, "closing") || !strings.Contains(said, "may have been typed") {
		t.Fatalf("the answer: %q done %v ok %v", said, done, ok)
	}
	if r.m.closing.phase != closeNone || len(r.send.all()) != before {
		t.Fatalf("a close went on: phase %v, %d sends", r.m.closing.phase, len(r.send.all())-before)
	}
	if maybeMarks(t, r) != 1 {
		t.Fatal("the may-have-been-typed mark was forgotten without anyone looking")
	}
}

func TestARemoteCloseIsRefusedWhileClaudeIsNotOnPathThere(t *testing.T) {
	e := guardDesk(t, true)
	key, pane := remoteCloseOf(t, e.m, "arbor-live-one")
	before := tmuxActs(t, e)
	said, done, ok := askRemoteClose(t, e.m, key, pane, "t")
	if !ok || done || !strings.Contains(said, "wasn't found on PATH there") {
		t.Fatalf("the answer: %q done %v ok %v", said, done, ok)
	}
	if e.m.closing.phase != closeNone || tmuxActs(t, e) != before {
		t.Fatal("a close went on")
	}
}

func TestARemoteCloseDoesNotDependOnTheFoldsThere(t *testing.T) {
	r := newCloseEnv(t)
	key, pane := remoteCloseOf(t, r.m, "spec")
	r.m.agents.PointAgentsAt(key)
	r.m.agents.Fold("c")
	if r.m.cursorOn(key) {
		t.Fatal("the project did not fold")
	}
	said, done, ok := askRemoteClose(t, r.m, key, pane, "t")
	if !ok || !done || !strings.HasPrefix(said, "closing spec") || r.m.closing.key != key {
		t.Fatalf("the answer: %q done %v ok %v", said, done, ok)
	}
}

func TestRemoteAnswersNameNoPlaceAsHere(t *testing.T) {
	r := newCloseEnv(t)
	key, pane := remoteCloseOf(t, r.m, "spec")
	if _, done, _ := askRemoteClose(t, r.m, key, pane, "t1"); !done {
		t.Fatal("the first close did not start")
	}
	key, pane = remoteCloseOf(t, r.m, "solo")
	said, _, ok := askRemoteClose(t, r.m, key, pane, "t2")
	if !ok || !strings.Contains(said, "under way there") {
		t.Fatalf("the answer: %q", said)
	}
	for _, s := range []string{said} {
		if regexp.MustCompile(`\bhere\b|this computer`).MatchString(s) {
			t.Errorf("%q reads as the laptop's", s)
		}
	}
}

func TestTheAskingLineGoesWhenTheRemoteQuestionShows(t *testing.T) {
	g := newGuardScene(t, false)
	stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "alpha asks", Block: "Go?\n1. Yes",
			Options: []machines.ActOption{{Number: 1, Label: "Yes"}}}, nil
	})
	g.pressOn(t, alphaRow, "A")
	if g.m.remote.mode != remoteAnswer || strings.Contains(g.m.notice, "Asking") {
		t.Fatalf("mode %v, notice %q", g.m.remote.mode, g.m.notice)
	}
}
