package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Who needs you, from outside Arbor (waiting.go): the status note after a
// poll, and the jump request that does what W does.

func TestStatusNoteIsWrittenAfterAPollWithTheRightCounts(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(blocked("aaaa0001", "a-approval", e.a.Path), blocked("bbbb0001", "b-approval", e.b.Path),
		working("aaaa0004", "a-busy", e.a.Path))
	e.poll(t)
	path := filepath.Join(e.m.ws.Home(), workspace.WaitingFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("no status note after a poll: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	data, _ := os.ReadFile(path)
	var w workspace.Waiting
	if err := json.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	if w.Need != 2 || w.Working != 1 {
		t.Errorf("need %d working %d, want 2 and 1 (%s)", w.Need, w.Working, data)
	}
	if time.Since(w.WrittenAt) > time.Minute {
		t.Errorf("written_at %v is not now", w.WrittenAt)
	}
	// Quitting cleanly removes it.
	e.m.Shutdown()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the note is still there after quit: %v", err)
	}
}

func TestStatusNoteCountsGuessedQuestionsSeparately(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(blocked("aaaa0001", "a-approval", e.a.Path), idleSession("aaaa0002", "a-question", e.a.Path), idleSession("aaaa0003", "a-statement", e.a.Path))
	e.poll(t)
	markAsked(t, e.claudeEnv, "a-question")
	e.m.waitWrite() // the guess arrives from the transcript tail, between polls

	w, ok := workspace.ReadWaiting(e.m.ws.Home(), time.Now())
	if !ok || w.Need != 1 || w.Asked != 1 {
		t.Errorf("note %+v: want 1 need you and 1 asked, nobody counted twice", w)
	}
	// Only a guess waits: the note says so, and a request jumps to it like W.
	e2 := newDeskEnv(t)
	e2.listing(idleSession("aaaa0002", "a-question", e2.a.Path))
	e2.poll(t)
	markAsked(t, e2.claudeEnv, "a-question")
	e2.m.waitWrite()
	w, _ = workspace.ReadWaiting(e2.m.ws.Home(), time.Now())
	if w.Need != 0 || w.Asked != 1 {
		t.Fatalf("note %+v: want only 1 asked", w)
	}
	goView(e2.m, common.ViewAgents)
	_ = workspace.RequestNext(e2.m.ws.Home(), time.Now())
	e2.m.Update(waitTickMsg{})
	if got := cursorName(t, e2.m); got != "a-question" {
		t.Errorf("cursor on %q, want a-question", got)
	}
}

func TestJumpRequestMovesTheCursorLikeW(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(blocked("aaaa0001", "a-approval", e.a.Path), blocked("bbbb0001", "b-approval", e.b.Path))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	home := e.m.ws.Home()
	if err := workspace.RequestNext(home, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.m.Update(waitTickMsg{})
	if got := cursorName(t, e.m); got != "a-approval" {
		t.Fatalf("after the request the cursor is on %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, workspace.NextRequestFile)); !os.IsNotExist(err) {
		t.Error("the request was not removed, so it would act twice")
	}
	// A second request goes on to the next one, as a second W does.
	_ = workspace.RequestNext(home, time.Now())
	e.m.Update(waitTickMsg{})
	if got := cursorName(t, e.m); got != "b-approval" {
		t.Errorf("second request: cursor on %q", got)
	}
	// An old request (left while Arbor was not running) is dropped.
	_ = workspace.RequestNext(home, time.Now().Add(-time.Minute))
	e.m.Update(waitTickMsg{})
	if got := cursorName(t, e.m); got != "b-approval" {
		t.Errorf("an old request moved the cursor to %q", got)
	}
}

func TestJumpRequestKeepsAReplyBoxAndItsText(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(blocked("aaaa0001", "a-approval", e.a.Path), blocked("bbbb0001", "b-approval", e.b.Path))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	in := e.m.agents.Inner()
	in.Answer.Reply.Open = true
	in.Answer.Reply.Input.SetValue("half a sentence")
	before := cursorName(t, e.m)
	_ = workspace.RequestNext(e.m.ws.Home(), time.Now())
	e.m.Update(waitTickMsg{})
	if !e.m.agents.ReplyOpen() || in.Answer.Reply.Input.Value() != "half a sentence" {
		t.Errorf("the reply box or its text was lost (open %v, text %q)", e.m.agents.ReplyOpen(), in.Answer.Reply.Input.Value())
	}
	if got := cursorName(t, e.m); got != before {
		t.Errorf("the cursor moved from %q to %q under an open box", before, got)
	}
	if !strings.Contains(e.m.notice, "waiting for you") {
		t.Errorf("notice = %q, want it to say someone is waiting", e.m.notice)
	}
}

func TestJumpRequestOnSettingsOnlySaysSomeoneIsWaiting(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(blocked("aaaa0001", "a-approval", e.a.Path))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	e.m.one.overlay = ovSettings // the Settings page is open
	before := cursorName(t, e.m)
	_ = workspace.RequestNext(e.m.ws.Home(), time.Now())
	e.m.Update(waitTickMsg{})
	if e.m.one.overlay != ovSettings {
		t.Error("the Settings page was closed")
	}
	if got := cursorName(t, e.m); got != before {
		t.Errorf("the cursor moved to %q", got)
	}
	if !strings.Contains(e.m.notice, "waiting for you") {
		t.Errorf("notice = %q", e.m.notice)
	}
}
