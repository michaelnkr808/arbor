package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
)

func TestOnlyTheFlipKeyOpensWhatTheShownAgentIsBehind(t *testing.T) {
	for _, behind := range []string{"a folded project", "a closed workers line"} {
		for _, last := range []string{"esc", flipKey} {
			where := behind + ", " + last
			g := newGuardScene(t, false)
			m := g.m
			withStatuses(m)
			addTmuxAgents(t, g.keyScene, 2)
			goView(m, common.ViewAgents)
			m.View()
			key := localAgentKey(t, m)
			pane := paneOfKey(t, m, key)
			var project, parent string
			for _, r := range m.agents.AgentRows() {
				if r.Key == key {
					project = r.ProjectID
				}
			}
			for _, r := range m.agents.AgentRows() {
				if r.ProjectID == project && r.Key != key && r.Session != nil && r.TmuxName != "" {
					parent = r.Name
				}
			}
			if parent == "" {
				t.Fatalf("%s: no second agent beside %s in %v", where, key, rowNames(m))
			}
			m.agents.SetCursorKey(key)
			if _, shown := g.side.origins[pane]; shown {
				g.pressKeys(t, "enter")
			}
			g.pressKeys(t, "enter")
			if _, shown := g.side.origins[pane]; !shown {
				t.Fatalf("%s: the agent is not shown, notice %q", where, m.notice)
			}
			if behind == "a folded project" {
				m.agents.SetCursorKey("head:" + project)
				g.pressKeys(t, "z", "c")
			} else {
				if err := m.ws.AddWorker(project, agentName(t, m, key), parent); err != nil {
					t.Fatal(err)
				}
				p, _, err := m.ws.ProjectByID(project)
				if err != nil {
					t.Fatal(err)
				}
				m.agents.Inner().Projects[project] = p
				m.agents.SetCursorKey("head:" + project)
			}
			m.View()
			before, _ := m.agents.CursorRow()
			if before.Key != "head:"+project || m.agents.PointIfListed(key) {
				t.Fatalf("%s: on %q, the agent's row is still listed", where, before.Key)
			}
			g.pressKeys(t, "?")
			if _, shown := g.side.origins[pane]; shown || !m.pageOpen() {
				t.Fatalf("%s: ? left the agent beside Arbor (page %v)", where, m.pageOpen())
			}
			g.pressKeys(t, last)
			if _, shown := g.side.origins[pane]; !shown || m.pageOpen() {
				t.Errorf("%s: the agent is not beside Arbor again (page %v), notice %q", where, m.pageOpen(), m.notice)
			}
			want := before.Key
			if last == flipKey {
				want = key
			}
			if row, _ := m.agents.CursorRow(); row.Key != want {
				t.Errorf("%s: the cursor is on %q, want %q", where, row.Key, want)
			}
			if listed := m.agents.PointIfListed(key); listed != (last == flipKey) {
				t.Errorf("%s: the agent's row is listed: %v", where, listed)
			}
		}
	}
}
