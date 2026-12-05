package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// Another machine's agents with labels (agentsview/agents_labels.go): drawn on
// their rows like this computer's, opened through openRemote only, and never
// a way for a remote pane id to reach a local action.

// drawnLineOf is the drawn line (not the pinned copy) of a row key.
func drawnLineOf(t *testing.T, m *Model, key string) oneLine {
	t.Helper()
	for _, l := range m.oneLines() {
		if l.key == key && !l.pinned {
			return l
		}
	}
	t.Fatalf("no line for %s", key)
	return oneLine{}
}

func TestRemoteAgentsHaveLabelsOnTheirRows(t *testing.T) {
	g := newGuardScene(t, false)
	m := g.m
	local := m.agents.LabelOf(localAgentKey(t, m))
	seen := map[string]string{local: "local"}
	for _, key := range []string{"remote:studio:claude:z", "remote:studio:claude:a", "remote:studio:claude:m"} {
		l := drawnLineOf(t, m, key)
		if l.row.Letter == "" || l.row.Letter != m.agents.LabelOf(key) {
			t.Errorf("%s is drawn with %q (holds %q)", key, l.row.Letter, m.agents.LabelOf(key))
		}
		if seen[l.row.Letter] != "" {
			t.Errorf("%s has %q, which %s holds too", key, l.row.Letter, seen[l.row.Letter])
		}
		seen[l.row.Letter] = key
	}
	if l := drawnLineOf(t, m, "remotefold:workers:remote:studio:claude:m"); l.row.Letter != "" {
		t.Errorf("mid's workers line is drawn with %q", l.row.Letter)
	}
	m.agents.SetCursorKey("remotefold:workers:remote:studio:claude:m")
	press(m, " ")
	if l := drawnLineOf(t, m, "remote:studio:worker:m/w1"); l.row.Letter != "" {
		t.Errorf("studio's worker is drawn with %q", l.row.Letter)
	}
	for _, l := range m.oneLines() {
		if l.pinned && l.key == "remote:studio:claude:a" && l.row.Letter != m.agents.LabelOf(l.key) {
			t.Errorf("the pinned alpha is drawn with %q", l.row.Letter)
		}
	}
	// The far side's own letter is not used.
	rows := studioRows(g.a.Name)
	for i := range rows {
		rows[i].Label = "Q"
	}
	withStatuses(m, connectedTo("studio", rows...))
	m.Update(windowSize(140, 40))
	if l := drawnLineOf(t, m, "remote:studio:claude:z"); l.row.Letter == "Q" {
		t.Error("the far side's letter is drawn")
	}
}

// A remote agent's label opens it the way Enter does (a viewer running
// arbor attach there), with the cursor on its row and its label on the
// border; pressed again while it is shown, it only moves typing into it.
func TestARemoteLabelOpensThroughOpenRemote(t *testing.T) {
	for _, vim := range []bool{true, false} {
		g := newGuardScene(t, vim)
		m := g.m
		where := fmt.Sprintf("vim %v", vim)
		zed := m.agents.LabelOf("remote:studio:claude:z")
		m.agents.SetCursorKey(localAgentKey(t, m))
		side := g.pressKeys(t, zed)
		if len(g.viewers.specs) != 1 || g.viewers.specs[0].Machine != "studio" || g.viewers.specs[0].ID != "claude:z" {
			t.Fatalf("%s: %s opened %+v (notice %q)", where, zed, g.viewers.specs, m.notice)
		}
		studio := machines.Machine{Name: "studio", Dest: "studio.local"}
		if want := machines.RemoteCommand(studio, "attach", "%402"); !strings.Contains(strings.Join(g.viewers.specs[0].Argv, " "), want) {
			t.Errorf("%s: the viewer runs %q, want %q in it", where, g.viewers.specs[0].Argv, want)
		}
		for _, c := range side {
			if strings.HasPrefix(c, "toggle {") || strings.Contains(c, "%400") {
				t.Errorf("%s: a local pane swap for a remote label: %q", where, side)
			}
		}
		if !slices.Contains(side, "toggle-viewer %901") {
			t.Errorf("%s: swaps %q", where, side)
		}
		if row, _ := m.agents.CursorRow(); row.Key != "remote:studio:claude:z" {
			t.Errorf("%s: the cursor is on %q", where, row.Key)
		}
		if n := len(g.side.labels); n == 0 || !strings.HasPrefix(strings.TrimSpace(g.side.labels[n-1]), zed+" · zed · studio") {
			t.Errorf("%s: the border says %q", where, g.side.labels)
		}
		// Again, while it is shown: no close, no new viewer, only focus.
		side = g.pressKeys(t, zed)
		if !slices.Equal(side, []string{"focus"}) || len(g.viewers.specs) != 1 || len(g.viewers.closed) != 0 {
			t.Errorf("%s: %s on the shown agent: swaps %q, viewers %d, closed %q", where, zed, side, len(g.viewers.specs), g.viewers.closed)
		}
		if _, shown := g.side.origins["%901"]; !shown {
			t.Errorf("%s: the shown agent was put back", where)
		}
	}
}

// Studio's alpha has the pane id of the local agent shown beside Arbor
// (%400). Its label, pressed from a local row, from a remote row and from the
// machine's heading, with vim on and off, never names %400 and never asks for
// a local show.
func TestARemoteLabelNeverReachesALocalPane(t *testing.T) {
	for _, vim := range []bool{true, false} {
		for _, from := range []string{"", "remote:studio:claude:z", "head:machine:studio"} {
			g := newGuardScene(t, vim)
			m := g.m
			alpha := m.agents.LabelOf("remote:studio:claude:a")
			if alpha == "" {
				t.Fatal("alpha has no label")
			}
			var tmux [][]string
			var side []string
			if from == "" {
				m.agents.SetCursorKey(localAgentKey(t, m))
				before := len(g.tmuxCalls(t))
				side = g.pressKeys(t, alpha)
				tmux = g.tmuxCalls(t)[before:]
			} else {
				tmux, side, _, _ = g.pressOn(t, from, alpha)
			}
			where := fmt.Sprintf("vim %v, from %q", vim, from)
			if touchesLocal(tmux, side) {
				t.Errorf("%s: %%400 was named: tmux %q, swaps %q", where, tmux, side)
			}
			for _, c := range side {
				if strings.HasPrefix(c, "toggle {") || c == "hide" {
					t.Errorf("%s: a local pane swap %q", where, c)
				}
			}
			if len(g.viewers.specs) != 1 || g.viewers.specs[0].ID != "claude:a" {
				t.Errorf("%s: viewers %+v", where, g.viewers.specs)
			}
			if m.notice == refusal {
				t.Errorf("%s: refused", where)
			}
		}
	}
}

// A machine that is not connected keeps its agents' labels on their faint
// rows; the label then opens nothing and says why, as Enter does.
func TestAStaleRemoteAgentKeepsItsLabel(t *testing.T) {
	g := newGuardScene(t, false)
	m := g.m
	zed := m.agents.LabelOf("remote:studio:claude:z")
	st := connectedTo("studio", studioRows(g.a.Name)...)
	st.Phase = machines.Unreachable
	withStatuses(m, st)
	m.Update(windowSize(140, 40))
	l := drawnLineOf(t, m, "remote:studio:claude:z")
	if l.row.Letter != zed || !l.row.Faint {
		t.Fatalf("stale zed is drawn with %q (faint %v), want %q", l.row.Letter, l.row.Faint, zed)
	}
	m.agents.SetCursorKey(localAgentKey(t, m))
	side := g.pressKeys(t, zed)
	if len(g.viewers.specs) != 0 || len(side) != 0 || !strings.Contains(m.notice, "not connected") {
		t.Errorf("stale zed's label: viewers %d, swaps %q, notice %q", len(g.viewers.specs), side, m.notice)
	}
}

// The ? list and the bottom line still name the labels from the key table.
func TestTheKeyListNamesTwoLetterLabels(t *testing.T) {
	found := false
	for _, k := range ui.HelpKeysForOne(false) {
		if strings.Contains(k.Keys, "OF") && strings.Contains(k.Does, "O or I") {
			found = true
		}
	}
	if !found {
		t.Error("the ? list does not say how two-letter labels work")
	}
}

// An agent studio's Arbor did not start is shown from the laptop, then
// /clear runs in it there: its id changes, its identity does not. Its label
// pressed again only moves typing into it (no second viewer), and Enter on
// its row still closes the one that is shown.
func TestAShownRemoteAgentIsStillShownAfterClearThere(t *testing.T) {
	g := newGuardScene(t, false)
	m := g.m
	outer := machines.Row{ID: "claude:before", Ident: "outside:77:Tue", Project: g.a.Name, Runtime: "claude", Pane: "%420", Name: "outer", State: "idle"}
	withStatuses(m, connectedTo("studio", append(studioRows(g.a.Name), outer)...))
	m.Update(windowSize(140, 40))
	m.View()
	label := m.agents.LabelOf("remote:studio:claude:before")
	m.agents.SetCursorKey(localAgentKey(t, m))
	g.pressKeys(t, label)
	if len(g.viewers.specs) != 1 {
		t.Fatalf("%s opened %d viewers (%q)", label, len(g.viewers.specs), m.notice)
	}
	outer.ID = "claude:after" // /clear on studio
	withStatuses(m, connectedTo("studio", append(studioRows(g.a.Name), outer)...))
	m.Update(windowSize(140, 40))
	m.View()
	if got := m.agents.LabelOf("remote:studio:claude:after"); got != label {
		t.Fatalf("after /clear the agent has %q, want %q", got, label)
	}
	side := g.pressKeys(t, label)
	if !slices.Equal(side, []string{"focus"}) || len(g.viewers.specs) != 1 {
		t.Fatalf("%s after /clear: swaps %q, viewers %d: it opened again", label, side, len(g.viewers.specs))
	}
	g.pressOn(t, "remote:studio:claude:after", "enter")
	if !slices.Equal(g.viewers.closed, []string{"%901"}) || len(g.viewers.specs) != 1 {
		t.Errorf("Enter after /clear: closed %q, viewers %d", g.viewers.closed, len(g.viewers.specs))
	}
}

// Another machine's agent with a two-letter label: O waits, the second
// letter opens it through openRemote, and while it is shown the label only
// moves typing into it.
func TestATwoLetterLabelOfAnotherMachinesAgent(t *testing.T) {
	g := newGuardScene(t, false)
	m := g.m
	addTmuxAgents(t, g.keyScene, 16) // this computer's agents take the single letters
	late := machines.Row{ID: "claude:late", Project: g.a.Name, Runtime: "claude", Pane: "%421", Name: "late", State: "idle"}
	withStatuses(m, connectedTo("studio", append(studioRows(g.a.Name), late)...))
	m.Update(windowSize(140, 60))
	m.View()
	label := m.agents.LabelOf("remote:studio:claude:late")
	if len(label) != 2 {
		t.Fatalf("studio's late agent has %q, want two letters", label)
	}
	m.agents.SetCursorKey(localAgentKey(t, m))
	if side := g.pressKeys(t, label[:1]); len(side) != 0 || len(g.viewers.specs) != 0 || m.agents.LabelWaiting() != label[:1] {
		t.Fatalf("%s alone: swaps %q, viewers %d, waiting %q", label[:1], side, len(g.viewers.specs), m.agents.LabelWaiting())
	}
	side := g.pressKeys(t, label[1:])
	if len(g.viewers.specs) != 1 || g.viewers.specs[0].Machine != "studio" || g.viewers.specs[0].ID != "claude:late" {
		t.Fatalf("%s opened %+v (notice %q)", label, g.viewers.specs, m.notice)
	}
	for _, c := range side {
		if strings.HasPrefix(c, "toggle {") || strings.Contains(c, "%400") {
			t.Errorf("%s: a local swap %q", label, c)
		}
	}
	if row, _ := m.agents.CursorRow(); row.Key != "remote:studio:claude:late" {
		t.Errorf("the cursor is on %q", row.Key)
	}
	side = g.pressKeys(t, label[:1], label[1:])
	if !slices.Equal(side, []string{"focus"}) || len(g.viewers.specs) != 1 || len(g.viewers.closed) != 0 {
		t.Errorf("%s on the shown agent: swaps %q, viewers %d, closed %q", label, side, len(g.viewers.specs), g.viewers.closed)
	}
}
