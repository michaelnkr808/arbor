package app

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

// The two switching helpers: the flip key, and the Settings row "After an
// answer, go to the next agent that needs you".

// keyOfName is the row key of the agent with this name.
func keyOfName(t *testing.T, m *Model, name string) string {
	t.Helper()
	for _, r := range m.agents.AgentRows() {
		if r.Name == name && r.Key != "" && !r.Head {
			return r.Key
		}
	}
	t.Fatalf("no row for %s", name)
	return ""
}

// The flip key shows the agent shown before the current one, and pressed
// again flips back. With none, or when that agent is gone, it says so.
func TestFlipKeyGoesBackAndForth(t *testing.T) {
	s := newAgentScene(t, 3, 120, 30)
	s.inTmux(t, "arbor-main")
	s.m.agents.UseLiveSidebar(s.side)
	m := s.m
	pane := func(i int) string { return "%" + strconv.Itoa(scenePane(i)) }
	letter := func(name string) string { return m.agents.LabelOf(keyOfName(t, m, name)) }

	drawnKeys(m, flipKey)
	if len(s.side.toggled) != 0 || !strings.Contains(m.notice, "nothing to flip back to") {
		t.Fatalf("with nothing shown yet: shown %v, notice %q", s.side.toggled, m.notice)
	}
	drawnKeys(m, letter("agent-00"))
	drawnKeys(m, flipKey)
	if len(s.side.toggled) != 1 || !strings.Contains(m.notice, "No agent was shown before this one") {
		t.Fatalf("with one agent shown: shown %v, notice %q", s.side.toggled, m.notice)
	}
	drawnKeys(m, letter("agent-01"))
	drawnKeys(m, flipKey)
	if got := s.side.toggled; len(got) != 3 || got[2] != pane(0) {
		t.Fatalf("the flip did not go back to agent-00: %v", got)
	}
	if got := cursorName(t, m); got != "agent-00" {
		t.Errorf("after the flip the cursor is on %q", got)
	}
	drawnKeys(m, flipKey)
	if got := s.side.toggled; len(got) != 4 || got[3] != pane(1) {
		t.Fatalf("pressed again it did not flip back to agent-01: %v", got)
	}
	// The flip works from a page that lets W through, and closes it. Home is a
	// page (page.go): opening it put agent-01 back, so the flip shows
	// agent-01 again.
	drawnKeys(m, "~")
	drawnKeys(m, flipKey)
	if m.oneOverlayOpen() || len(s.side.toggled) != 5 || s.side.toggled[4] != pane(1) {
		t.Fatalf("the flip from Home: open %v, shown %v", m.oneOverlayOpen(), s.side.toggled)
	}
	drawnKeys(m, flipKey, flipKey) // agent-00, then agent-01 again with agent-00 before it

	// agent-00 ends: the flip says so and shows nothing.
	s.listing(sceneSession(s.deskEnv, 1), sceneSession(s.deskEnv, 2))
	for i := 0; i < agentsview.MissesToRemove+1; i++ {
		s.poll(t)
	}
	before := len(s.side.toggled)
	drawnKeys(m, flipKey)
	if len(s.side.toggled) != before || !strings.Contains(m.notice, "agent-00, the agent shown before, is gone") {
		t.Errorf("a vanished agent: shown %v, notice %q", s.side.toggled[before:], m.notice)
	}
}

// settingsOn sets the row.
func settingsOn(t *testing.T, m *Model, on bool) {
	t.Helper()
	m.keys.Settings.NextAfterAnswer = on
}

// With the row off nothing moves after an answer. With it on, a reply from
// the box or a numbered answer that went through moves the cursor to the next
// agent that needs you, as W does; a failed send, a reply sent for the owner,
// and an answer that arrives while the owner types something else never do.
func TestNextAfterAnswerSetting(t *testing.T) {
	s := newAgentScene(t, 6, 120, 30) // agent-02 and agent-05 need you
	m := s.m
	at := func(name string) {
		m.agents.SetCursorKey(keyOfName(t, m, name))
		m.View()
	}
	answered := agentsview.AnswerDoneMsg{Name: "agent-02", Label: "1 Yes"}
	replied := agentsview.ReplyDoneMsg{Name: "agent-02", Box: true}

	settingsOn(t, m, false)
	for _, msg := range []any{answered, replied} {
		at("agent-02")
		m.Update(msg)
		if got := cursorName(t, m); got != "agent-02" {
			t.Errorf("setting off, %T moved the cursor to %s", msg, got)
		}
	}

	settingsOn(t, m, true)
	for _, msg := range []any{answered, replied} {
		at("agent-02")
		m.Update(msg)
		if got := cursorName(t, m); got != "agent-05" {
			t.Errorf("setting on, %T left the cursor on %s (notice %q)", msg, got, m.notice)
		}
		if !strings.Contains(m.notice, "agent-02") || !strings.Contains(m.notice, "waiting") {
			t.Errorf("setting on, %T: notice %q", msg, m.notice)
		}
	}
	for _, msg := range []any{
		agentsview.AnswerDoneMsg{Name: "agent-02", Err: errors.New("the screen changed")},
		agentsview.ReplyDoneMsg{Name: "agent-02", Box: true, Err: errors.New("no such pane")},
		agentsview.ReplyDoneMsg{Name: "agent-02"},
	} {
		at("agent-02")
		m.Update(msg)
		if got := cursorName(t, m); got != "agent-02" {
			t.Errorf("%#v moved the cursor to %s", msg, got)
		}
	}
	// Typing in the palette, or a panel open: the cursor stays.
	at("agent-02")
	m.openLine(common.LineCommand)
	m.Update(answered)
	if got := cursorName(t, m); got != "agent-02" {
		t.Errorf("an answer while the palette is open moved the cursor to %s", got)
	}
	press(m, "esc")
	m.openOverlay(ovUsage)
	at("agent-02")
	m.Update(answered)
	if got := cursorName(t, m); got != "agent-02" || !m.oneOverlayOpen() {
		t.Errorf("an answer while a panel is open moved the cursor to %s (open %v)", got, m.oneOverlayOpen())
	}
}

// When the answered agent was the only one waiting, the cursor stays and the
// notice says nothing else is.
func TestNextAfterAnswerWithNothingElseWaiting(t *testing.T) {
	s := newAgentScene(t, 3, 120, 30) // only agent-02 needs you
	m := s.m
	settingsOn(t, m, true)
	m.agents.SetCursorKey(keyOfName(t, m, "agent-02"))
	m.View()
	m.Update(agentsview.AnswerDoneMsg{Name: "agent-02", Label: "1 Yes"})
	if got := cursorName(t, m); got != "agent-02" || !strings.Contains(m.notice, "Nothing else is waiting for you") {
		t.Errorf("cursor %s, notice %q", got, m.notice)
	}
}
