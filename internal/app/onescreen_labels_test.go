package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
)

// Two-letter labels on the one screen (agentsview/agents_labels.go,
// onescreen_keys.go): past fourteen agents the labels are O or I and then a
// second letter, and O or I waits for it.

// addTmuxAgents puts n more tmux agents in the scene's project, each in a pane
// of its own (%600 and up), handing out labels as each turns up.
func addTmuxAgents(t *testing.T, sc *keyScene, n int) {
	t.Helper()
	in := sc.m.agents.Inner()
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("extra%03d", i)
		in.Sessions = append(in.Sessions, claudecode.Session{ID: id, Name: fmt.Sprintf("extra-%02d", i), Kind: claudecode.KindInteractive,
			Cwd: sc.a.Path, PID: 6000 + i, State: claudecode.StateIdle, Started: time.Now()})
		in.TmuxNames[id], in.TmuxPanes[id] = "arbor-extra-"+id, fmt.Sprintf("%%%d", 600+i)
		in.Groups[id] = agentsview.SessionGroup{ProjectID: sc.a.ID, ProjectName: sc.a.Name, Found: true}
		sc.m.agents.SyncLabels()
	}
}

// labelScene is the guard scene (a local agent shown, the pane swap
// recorded) with enough agents for two-letter labels, and no other machine.
func labelScene(t *testing.T, vim bool) (*guardScene, string) {
	t.Helper()
	g := newGuardScene(t, vim)
	withStatuses(g.m)
	addTmuxAgents(t, g.keyScene, 16)
	g.m.Update(windowSize(140, 60))
	g.m.View()
	key := g.m.agents.KeyOfLabel("OF")
	if key == "" {
		t.Fatalf("no agent has OF; rows %v", rowNames(g.m))
	}
	return g, key
}

// paneOfKey is the tmux pane the scene gave an agent row key.
func paneOfKey(t *testing.T, m *Model, key string) string {
	t.Helper()
	id := strings.TrimPrefix(key, "claude:")
	if p := m.agents.Inner().TmuxPanes[id]; p != "" {
		return p
	}
	t.Fatalf("no pane for %s", key)
	return ""
}

// agentName is the name a row key is listed under.
func agentName(t *testing.T, m *Model, key string) string {
	t.Helper()
	for _, r := range m.agents.AgentRows() {
		if r.Key == key {
			return r.Name
		}
	}
	t.Fatalf("no row %s", key)
	return ""
}

// pressKeys presses keys with the cursor where it is, and returns the pane
// swap calls they made.
func (g *guardScene) pressKeys(t *testing.T, seq ...string) []string {
	t.Helper()
	before := len(g.side.calls)
	for _, key := range seq {
		_, cmd := g.m.Update(keyOf(key))
		settleKey(g.m, cmd, 0)
		g.m.View()
	}
	return g.side.calls[before:]
}

func TestTwoLetterLabelWaitsThenShows(t *testing.T) {
	for _, vim := range []bool{true, false} {
		g, key := labelScene(t, vim)
		m := g.m
		where := fmt.Sprintf("vim %v", vim)
		m.agents.SetCursorKey(localAgentKey(t, m))
		pane := paneOfKey(t, m, key)

		if side := g.pressKeys(t, "O"); len(side) != 0 {
			t.Fatalf("%s: O alone swapped %q", where, side)
		}
		if m.agents.LabelWaiting() != "O" || !strings.Contains(m.notice, "second letter") {
			t.Fatalf("%s: after O: waiting %q, notice %q", where, m.agents.LabelWaiting(), m.notice)
		}
		side := g.pressKeys(t, "F")
		if len(side) == 0 || !strings.HasPrefix(side[0], "toggle {PaneID:"+pane+" ") {
			t.Fatalf("%s: OF swapped %q", where, side)
		}
		if row, _ := m.agents.CursorRow(); row.Key != key {
			t.Errorf("%s: the cursor is on %q, want OF's row %q", where, row.Key, key)
		}
		if m.agents.LabelWaiting() != "" {
			t.Errorf("%s: still waiting", where)
		}
		// The list draws OF on its row, with every name in one column.
		var nameAt []int
		for _, l := range strings.Split(ansi.Strip(m.View()), "\n") {
			if i := strings.Index(l, "extra-"); i >= 0 && strings.ContainsAny(l, "●○◐") {
				nameAt = append(nameAt, ansi.StringWidth(l[:i]))
			}
		}
		if len(nameAt) < 16 || slices.Min(nameAt) != slices.Max(nameAt) {
			t.Errorf("%s: the agents' names start at columns %v", where, nameAt)
		}
		if !strings.Contains(ansi.Strip(m.View()), "OF ○ "+agentName(t, m, key)) {
			t.Errorf("%s: OF is not drawn on its row:\n%s", where, ansi.Strip(m.View()))
		}
	}
}

func TestTheLabelWaitEndsOnEscAndOnAnyOtherKey(t *testing.T) {
	for _, vim := range []bool{true, false} {
		g, _ := labelScene(t, vim)
		m := g.m
		where := fmt.Sprintf("vim %v", vim)
		local := localAgentKey(t, m)

		// Esc only ends the wait: the shown agent stays shown.
		m.agents.SetCursorKey(local)
		if side := g.pressKeys(t, "O", "esc"); len(side) != 0 {
			t.Errorf("%s: O then Esc swapped %q", where, side)
		}
		if m.agents.LabelWaiting() != "" || !strings.Contains(m.notice, "wait") {
			t.Errorf("%s: after Esc: waiting %q, notice %q", where, m.agents.LabelWaiting(), m.notice)
		}
		if _, shown := g.side.origins["%400"]; !shown {
			t.Errorf("%s: Esc after O put the shown agent back", where)
		}
		// Any other key ends it and does what it does: j moves.
		m.agents.SetCursorKey(local)
		g.pressKeys(t, "O", "j")
		if row, _ := m.agents.CursorRow(); row.Key == local || m.agents.LabelWaiting() != "" {
			t.Errorf("%s: O then j: cursor %q, waiting %q", where, row.Key, m.agents.LabelWaiting())
		}
		// F after that is a single letter again.
		fKey := m.agents.KeyOfLabel("F")
		g.pressKeys(t, "F")
		if row, _ := m.agents.CursorRow(); row.Key != fKey {
			t.Errorf("%s: F after the wait went to %q, want %q", where, row.Key, fKey)
		}
		// The palette, Settings and the key list end it too: the second
		// letter then shows nothing.
		for _, opener := range [][]string{{":"}, {","}, {"?"}} {
			m.agents.SetCursorKey(local)
			g.pressKeys(t, "O")
			g.pressKeys(t, opener...)
			if m.agents.LabelWaiting() != "" {
				t.Errorf("%s: %q did not end the wait", where, opener)
			}
			side := g.pressKeys(t, "F")
			for _, c := range side {
				if strings.HasPrefix(c, "toggle {") {
					t.Errorf("%s: F after %q showed an agent: %q", where, opener, side)
				}
			}
			g.pressKeys(t, "esc")
			if m.one.overlay != ovNone || m.line.open() || m.helpOpen {
				g.pressKeys(t, "esc")
			}
			m.closeOverlay()
			m.helpOpen = false
			goView(m, common.ViewAgents)
		}
	}
}

// The wait is dropped when a panel opens without a key that ends it.
func TestOpeningAPanelDropsTheLabelWait(t *testing.T) {
	g, _ := labelScene(t, false)
	g.pressKeys(t, "O")
	if g.m.agents.LabelWaiting() != "O" {
		t.Fatal("O does not wait")
	}
	g.m.openOverlay(ovUsage)
	if g.m.agents.LabelWaiting() != "" {
		t.Error("opening a panel kept the wait")
	}
}

// With the cursor on another machine's row, a two-letter label still shows
// this computer's agent that holds it (the guard lets the label keys through).
func TestTwoLetterLabelFromARemoteRow(t *testing.T) {
	g := newGuardScene(t, false)
	addTmuxAgents(t, g.keyScene, 16)
	m := g.m
	m.Update(windowSize(140, 60))
	key := "claude:extra016"
	label := m.agents.LabelOf(key)
	if len(label) != 2 {
		t.Fatalf("extra016 has %q", label)
	}
	pane := paneOfKey(t, m, key)
	tmux, side, _, _ := g.pressOn(t, "remote:studio:claude:a", label[:1], label[1:])
	if len(side) == 0 || !strings.HasPrefix(side[0], "toggle {PaneID:"+pane+" ") || m.notice == refusal {
		t.Fatalf("%s from a remote row: swaps %q, notice %q", label, side, m.notice)
	}
	for _, c := range tmux {
		if strings.Contains(strings.Join(c, " "), "%400") {
			t.Errorf("the local pane %%400 was named: %q", c)
		}
	}
	if row, _ := m.agents.CursorRow(); row.Key != key {
		t.Errorf("the cursor is on %q, want %q", row.Key, key)
	}
}
