package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/michaelnkr808/arbor/internal/common"
)

// The keys typed right behind r, or behind a key that opens a question, never
// act on the list on their own: r then "ready" on a row r
// refuses ran "eady" as list keys, and d then y of it deleted the agent.

// heldRows are the three rows the keys are typed on: the starting row of an
// agent just resumed, a row that has just gone (its agent left the list),
// and an agent's usual listed row.
var heldRows = []struct {
	name string
	make func(t *testing.T) *foldScene
}{
	{"starting row", resumedScene},
	{"row just gone", func(t *testing.T) *foldScene {
		s := newFoldScene(t, false, false, true)
		s.listing(finished("pppp1111", "parent", s.parent.WorktreePath)) // the child's process left the list
		pollAndLook(t, s.claudeEnv)
		if row, ok := s.m.agents.CursorRow(); ok {
			t.Fatalf("the child's row is still under the cursor: %q", row.Key)
		}
		return s
	}},
	{"listed row", func(t *testing.T) *foldScene { return newFoldScene(t, false, false, true) }},
}

// agentsOf is the agent records of the open project, by id, with what keys
// could have changed on each.
func agentsOf(m *Model) map[string]string {
	out := map[string]string{}
	for id, n := range m.tree.State().Nodes {
		if n.Type.IsAgent() {
			out[id] = string(n.Status) + " paused=" + boolWord(n.Paused) + " ended=" + boolWord(n.EndedByYou || n.StoppedByRestart) + " pane=" + n.Process.TmuxPane
		}
	}
	return out
}

func boolWord(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// sendRead sends keys as one read of the terminal (the first a burst of
// runes, the rest right behind it), then lets the read end.
func sendRead(s *foldScene, keys ...tea.KeyMsg) {
	var cmds []tea.Cmd
	for _, k := range keys {
		_, cmd := s.m.Update(k)
		cmds = append(cmds, cmd)
	}
	for _, c := range cmds {
		feedNoTick(s.m, c)
	}
	s.m.View()
}

// feedNoTick delivers what a command produced, except the next poll's tick
// (and nothing those messages start: a look at a pane, a poll).
func feedNoTick(m *Model, cmd tea.Cmd) {
	for _, msg := range messages(cmd) {
		m.Update(msg)
	}
}

func runes(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

// Typed in one read, on each row: r and a reply, d y, w y, :close and Enter.
// Nothing is deleted, paused, closed or started.
func TestKeysInOneReadBehindRDOrWChangeNoAgent(t *testing.T) {
	reads := map[string][]tea.KeyMsg{
		"r ready":      {runes("rready")},
		"d y":          {runes("dy")},
		"w y":          {runes("wy")},
		":close Enter": {runes(":close"), {Type: tea.KeyEnter}},
		// Esc right behind r's reply ends the reply (a dropped one, or the
		// look), never the read's check: d y behind it must not run.
		"r x Esc d y": {runes("rx"), {Type: tea.KeyEsc}, runes("dy")},
		"r x Esc c":   {runes("rx"), {Type: tea.KeyEsc}, runes("c")},
	}
	for _, row := range heldRows {
		for what, keys := range reads {
			t.Run(row.name+"/"+what, func(t *testing.T) {
				s := row.make(t)
				s.m.letterHold = true // keys from a terminal, as in the real program
				before := agentsOf(s.m)
				sendRead(s, keys...)
				if after := agentsOf(s.m); !sameRecords(before, after) {
					t.Errorf("%q changed the agents: before %v, after %v (notice %q)", what, before, after, s.m.notice)
				}
				if s.m.closing.phase != closeNone && s.m.closing.phase != closeConfirm {
					t.Errorf("%q started a close (notice %q)", what, s.m.notice)
				}
				if s.m.agents.PickerOpen() || s.m.agents.PromptOpen() || strings.Contains(s.m.notice, "Put the cursor on a project") {
					t.Errorf("%q ran a key on the list (picker %v, question %v, notice %q)", what, s.m.agents.PickerOpen(), s.m.agents.PromptOpen(), s.m.notice)
				}
			})
		}
	}
}

// cursorKey is the key of the row under the list's cursor, "" for none.
func cursorKey(m *Model) string {
	row, _ := m.agents.CursorRow()
	return row.Key
}

// keyClock gives m a clock the test moves (keyClock), and returns the
// function that moves it.
func keyClock(m *Model) func(time.Duration) {
	now := time.Now()
	m.keyClock = func() time.Time { return now }
	return func(d time.Duration) { now = now.Add(d) }
}

// typedKey is one key as the terminal sends it.
func typedKey(k string) tea.KeyMsg {
	switch k {
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return keyMsg(k)
}

// pressAt sends k, draws, and runs what it started that the inbox or a
// start would act on (an answer, a start).
func pressAt(m *Model, k string) {
	_, cmd := m.Update(typedKey(k))
	m.View()
	settleInbox(m, cmd)
}

// firstGap is the time before key i of a reply typed pace apart. The first
// comes within 3 s of r: after 3 s with nothing typed the state ends by
// itself (the person read the line and typed nothing), and a key after that
// is the person's next one.
func firstGap(i int, pace time.Duration) time.Duration {
	if i == 0 && pace >= replyHeldSilence {
		return replyHeldSilence - 100*time.Millisecond
	}
	return pace
}

// aReply is 20 keys a person types after r: letters that act on the list or
// in the inbox (r e d y n w), moving keys, digits, spaces, "nobody", and
// Enter. A 10 s pause (thinking) comes after the tenth.
var aReply = []string{"r", "e", "d", "y", "n", "w", "j", "k", "1", "2", " ", "n", "o", "b", "o", "d", "y", "5", " ", "enter"}

// The rule of the "r did nothing" state, on the list: whatever the pace (70
// ms, 400 ms, 1 s and 5 s a key) and with a 10 s pause in the middle,
// nothing of the reply runs, nothing opens, nothing is sent; the bottom line
// says so while it lasts and what went when Enter ends it; the key after the
// next 0.5 s runs.
func TestAReplyAfterAnRThatDidNothingNeverRunsOnTheList(t *testing.T) {
	for _, pace := range []time.Duration{70 * time.Millisecond, 400 * time.Millisecond, time.Second, 5 * time.Second} {
		t.Run(pace.String(), func(t *testing.T) {
			s := resumedScene(t)
			s.m.letterHold = true
			move := keyClock(s.m)
			before, cursor := agentsOf(s.m), cursorKey(s.m)
			pressAt(s.m, "r")
			if !s.m.replyHeld.on || !strings.Contains(s.m.notice, "r did nothing: ") || !strings.HasSuffix(s.m.notice, ". Press Esc to go on") {
				t.Fatalf("r on the starting row: state %v, notice %q", s.m.replyHeld.on, s.m.notice)
			}
			for i, k := range aReply {
				move(firstGap(i, pace))
				if i == 10 {
					move(10 * time.Second)
				}
				pressAt(s.m, k)
				if s.m.agents.ReplyOpen() || s.m.agents.PickerOpen() || s.m.agents.PromptOpen() || s.m.oneOverlayOpen() || s.m.agents.IsShown() {
					t.Fatalf("%q (key %d) ran on the list: notice %q", k, i+1, s.m.notice)
				}
				if k != "enter" && !strings.Contains(s.m.notice, common.Plural(i+1, "key")+" ignored; press Enter or Esc to go on") {
					t.Fatalf("after key %d the bottom line is %q", i+1, s.m.notice)
				}
			}
			if after := agentsOf(s.m); !sameRecords(before, after) || cursorKey(s.m) != cursor {
				t.Errorf("the reply changed the agents or moved the cursor: %v -> %v, %q -> %q", before, after, cursor, cursorKey(s.m))
			}
			if s.m.replyHeld.on || !strings.Contains(s.m.notice, "r was not ready; 20 keys typed after it were dropped") {
				t.Errorf("after Enter: state %v, notice %q", s.m.replyHeld.on, s.m.notice)
			}
			move(replyHeldAfter + time.Millisecond)
			pressAt(s.m, "j") // the owner's next key
			if strings.Contains(s.m.notice, "dropped") || strings.Contains(s.m.notice, "ignored") {
				t.Errorf("j after the reply's Enter was dropped: %q", s.m.notice)
			}
		})
	}
}

// The tester's rerun on 75003668: at 700 ms a key the first key came about
// 0.9 s after the refused r, past the old start window; a reply starting with
// r then opened the box (the agent was ready by then) and the rest was sent
// without its first letter ("eady", "edo key wj k 42 ok"). Here the first key
// comes 0.9 s and 1 s after r, 700 ms a key after it, and the agent becomes
// ready in the middle: the reply's own r is ignored like every other key,
// nothing opens, nothing is sent, nothing runs.
func TestASlowReplyStartingWithRNeverOpensTheBoxOnceTheAgentIsReady(t *testing.T) {
	for _, text := range []string{"ready", "redo key wj k 42 ok"} {
		for _, first := range []time.Duration{900 * time.Millisecond, time.Second} {
			t.Run(text+"/"+first.String(), func(t *testing.T) {
				s := resumedScene(t)
				s.m.letterHold = true
				move := keyClock(s.m)
				before := agentsOf(s.m)
				pressAt(s.m, "r")
				if !s.m.replyHeld.on {
					t.Fatalf("r on the starting row started no state: %q", s.m.notice)
				}
				keys := strings.Split(text, "")
				keys = append(keys, "enter")
				for i, k := range keys {
					if i == 0 {
						move(first)
					} else {
						move(700 * time.Millisecond)
					}
					if i == 2 { // the agent is ready now: its new process is listed
						s.hostInTmux("child-tmux", 400, 9001)
						ready := interactive("cccc2222", "child-tmux", s.cwt, 9001, "idle", "idle")
						ready.SessionID = "sess-child"
						s.listing(finished("pppp1111", "parent", s.parent.WorktreePath), ready)
						pollAndLook(t, s.claudeEnv)
						if row, ok := s.m.agents.CursorRow(); !ok || strings.HasPrefix(row.Key, "tmux:") {
							t.Fatalf("the agent did not become ready: %q (%v) %v", row.Key, ok, rowNames(s.m))
						}
					}
					pressAt(s.m, k)
					if s.m.agents.ReplyOpen() || s.m.replyWait.on || s.m.agents.PromptOpen() || s.m.agents.PickerOpen() || s.m.agents.IsShown() {
						t.Fatalf("%q (key %d) ran: box %v, look %v, notice %q", k, i+1, s.m.agents.ReplyOpen(), s.m.replyWait.on, s.m.notice)
					}
				}
				if after := agentsOf(s.m); !sameRecords(before, after) {
					t.Errorf("the reply changed the agents: %v -> %v", before, after)
				}
				want := strconv.Itoa(len(keys)) + " keys typed after it were dropped"
				if s.m.replyHeld.on || strings.Contains(s.m.notice, "Replied") || !strings.Contains(s.m.notice, want) {
					t.Errorf("after Enter: state %v, notice %q, want %q", s.m.replyHeld.on, s.m.notice, want)
				}
			})
		}
	}
}

// The same in the inbox, on a lead's request: r there opens no reply box,
// and the n of the reply never declines the request, nor its y approves it.
func TestAReplyAfterAnRThatDidNothingNeverAnswersInTheInbox(t *testing.T) {
	for _, pace := range []time.Duration{70 * time.Millisecond, 400 * time.Millisecond, time.Second, 5 * time.Second} {
		t.Run(pace.String(), func(t *testing.T) {
			sc := requestScene(t)
			m := sc.m
			req := askFor(t, sc, "lit-a", m.oneNow())
			openOn(m, "request:"+req.ID)
			m.letterHold = true
			move := keyClock(m)
			pressAt(m, "r")
			if !m.replyHeld.on {
				t.Fatalf("r on a request opened no box and started no state: %q", m.notice)
			}
			for i, k := range aReply {
				move(firstGap(i, pace))
				if i == 10 {
					move(10 * time.Second)
				}
				pressAt(m, k)
				if !m.inbox.Open {
					t.Fatalf("%q (key %d) closed the inbox: %q", k, i+1, m.notice)
				}
			}
			if got, _, _ := m.ws.ReadRequest(req.ID); got.State != req.State {
				t.Errorf("the reply answered the request: %s (notice %q)", got.State, m.notice)
			}
			if m.replyHeld.on || !strings.Contains(m.notice, "20 keys typed after it were dropped") {
				t.Errorf("after Enter: state %v, notice %q", m.replyHeld.on, m.notice)
			}
		})
	}
}

// r, then nothing for 3 s: the person read the line and typed nothing. The
// state ends by itself, the line clears, and the next key works.
func TestAnRThatDidNothingEndsAfterThreeSecondsOfNothing(t *testing.T) {
	s := resumedScene(t)
	s.m.letterHold = true
	move := keyClock(s.m)
	_, cmd := s.m.Update(keyMsg("r"))
	if cmd == nil || s.m.replyHeldTick() != nil {
		t.Fatal("the state's silence tick was not started once")
	}
	move(replyHeldSilence)
	s.m.Update(replyHeldTickMsg{seq: s.m.replyHeld.seq}) // the tick arrives
	if s.m.replyHeld.on || strings.Contains(s.m.notice, "r did nothing") {
		t.Fatalf("after 3 s of nothing: state %v, notice %q", s.m.replyHeld.on, s.m.notice)
	}
	before := cursorKey(s.m)
	pressAt(s.m, "j")
	if cursorKey(s.m) == before || strings.Contains(s.m.notice, "ignored") {
		t.Errorf("j after the state ended did not move: %q -> %q, notice %q", before, cursorKey(s.m), s.m.notice)
	}
}

// r, then j at 2.9 s: ignored, and the line says so and how to go on; once
// a key was ignored the state outlasts 3 s; Esc ends it and does nothing
// else; j after that works.
func TestAKeyBeforeThreeSecondsKeepsTheStateUntilEsc(t *testing.T) {
	s := resumedScene(t)
	s.m.letterHold = true
	move := keyClock(s.m)
	before := cursorKey(s.m)
	pressAt(s.m, "r")
	move(2900 * time.Millisecond)
	pressAt(s.m, "j")
	if cursorKey(s.m) != before || !strings.Contains(s.m.notice, "1 key ignored; press Enter or Esc to go on") {
		t.Fatalf("j at 2.9 s: cursor %q -> %q, notice %q", before, cursorKey(s.m), s.m.notice)
	}
	move(time.Minute)
	s.m.Update(replyHeldTickMsg{seq: s.m.replyHeld.seq})
	s.m.notice = "a poll's news" // no other line replaces it
	s.m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if !s.m.replyHeld.on || !strings.Contains(s.m.notice, "1 key ignored") {
		t.Fatalf("a minute later: state %v, notice %q", s.m.replyHeld.on, s.m.notice)
	}
	pressAt(s.m, "esc")
	if s.m.replyHeld.on || !strings.Contains(s.m.notice, "r was not ready; 1 key typed after it was dropped") {
		t.Fatalf("after Esc: state %v, notice %q", s.m.replyHeld.on, s.m.notice)
	}
	move(replyHeldAfter + time.Millisecond)
	pressAt(s.m, "j")
	if cursorKey(s.m) == before {
		t.Errorf("j after Esc did not move: %q", s.m.notice)
	}
}

// After the Enter that ends the state, keys for 0.5 s are ignored too (tmux
// send-keys "ok" Enter "y"); one after that runs.
func TestKeysRightAfterTheEndingEnterAreIgnored(t *testing.T) {
	s := resumedScene(t)
	s.m.letterHold = true
	move := keyClock(s.m)
	before := cursorKey(s.m)
	for _, k := range []string{"r", "o", "k", "enter"} {
		move(10 * time.Millisecond)
		pressAt(s.m, k)
	}
	move(100 * time.Millisecond)
	pressAt(s.m, "j")
	if cursorKey(s.m) != before || !strings.Contains(s.m.notice, "4 keys typed after it were dropped") {
		t.Fatalf("j 0.1 s after Enter: cursor %q -> %q, notice %q", before, cursorKey(s.m), s.m.notice)
	}
	move(replyHeldAfter)
	pressAt(s.m, "j")
	if cursorKey(s.m) == before {
		t.Errorf("j 0.6 s after Enter did not move: %q", s.m.notice)
	}
}

// An Esc that is the last key of a read ends the state (it was skipped).
func TestAnEscLastInAReadEndsTheState(t *testing.T) {
	s := resumedScene(t)
	s.m.letterHold = true
	sendRead(s, runes("rx"), tea.KeyMsg{Type: tea.KeyEsc})
	if s.m.replyHeld.on {
		t.Errorf("Esc last in the read left the state on: %q", s.m.notice)
	}
}

// The listed row: r's look ends with no box before the reply comes; the
// reply is ignored all the same.
func TestAReplyTypedAfterRsLookEndedIsDropped(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	s.m.letterHold = true
	_, cmd := s.m.Update(keyMsg("r"))
	feedNoTick(s.m, cmd) // the look ends, no box
	if s.m.agents.ReplyOpen() {
		t.Skip("the look opened the box here; nothing to drop")
	}
	before := agentsOf(s.m)
	for _, k := range []string{"c", "h", "e", "c", "k"} {
		pressAt(s.m, k)
	}
	if s.m.agents.PickerOpen() || s.m.agents.PromptOpen() || !sameRecords(before, agentsOf(s.m)) {
		t.Errorf("the reply typed after r's look ran on the list (picker %v): %q", s.m.agents.PickerOpen(), s.m.notice)
	}
	if !strings.Contains(s.m.notice, "5 keys ignored") {
		t.Errorf("notice %q, want the five keys counted", s.m.notice)
	}
}

func sameRecords(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
