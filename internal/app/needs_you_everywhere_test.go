package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func needyBehindLine(t *testing.T, width int, name string) *deskEnv {
	t.Helper()
	e, _ := workersBehindLine(t, width)
	if name == "solo" {
		e.listing(blocked("ag000013", "solo", e.a.Path), idleSession("ag000010", "boss", e.a.Path))
		e.poll(t)
		return e
	}
	(stateRig{m: e.m}).pane(name).State = agentsview.CodexNeedsYou
	return e
}

func pinnedLines(m *Model) (out []oneLine) {
	for _, l := range m.oneLines() {
		if l.pinned {
			out = append(out, l)
		}
	}
	return out
}

func TestAWorkerThatNeedsYouIsCountedEverywhereItIsHidden(t *testing.T) {
	for _, k := range programs.All() {
		name := "x-" + k.ID
		if k.IsClaudeCode() {
			name = "solo"
		}
		for _, width := range []int{60, 140} {
			for _, folded := range []bool{false, true} {
				e := needyBehindLine(t, width, name)
				m := e.m
				in := m.agents.Inner()
				in.CrewOpen, in.Folded = nil, map[string]bool{e.a.ID: folded}
				m.agents.PointAgentsAt("head:" + e.a.ID)
				where := k.ID
				if folded {
					where += ", folded"
				}
				if listed(m, name) {
					t.Fatalf("%s: not hidden", where)
				}
				m.notice = ""
				screen := oneScreenText(m)
				if line := bottomLine(m); !strings.Contains(line, "1 needs you") {
					t.Errorf("%s, %d wide: the bottom line says %q", where, width, line)
				}
				pinned := pinnedLines(m)
				if folded && len(pinned) != 0 {
					t.Errorf("%s: a folded project's agent is pinned", where)
				}
				if !folded && (len(pinned) != 1 || pinned[0].row.Name != name || pinned[0].row.Where != e.a.Name || !strings.Contains(screen, "needs you · 1")) {
					t.Errorf("%s, %d wide: pinned %+v\n%s", where, width, pinned, screen)
				}
				if got := len(m.inboxNeeds()); got != 1 {
					t.Errorf("%s: %d in the inbox", where, got)
				}
				if got := m.oneNeedsCount(); got != 1 {
					t.Errorf("%s: the count is %d", where, got)
				}
				if got := m.needsNames(); len(got) != 1 || got[0] != name {
					t.Errorf("%s: Home names %q", where, got)
				}
				heading, workers := "", ""
				for _, l := range m.oneLines() {
					if l.key == "head:"+e.a.ID {
						heading = l.row.Summary
					}
					if l.row.Kind == ui.OneNote && strings.Contains(l.row.Name, "Arbor worker") {
						workers = l.row.Name
					}
				}
				if folded && (!strings.HasSuffix(heading, " · needs you") || !strings.Contains(screen, heading)) {
					t.Errorf("%s, %d wide: the heading says %q\n%s", where, width, heading, screen)
				}
				if !folded && !strings.HasSuffix(workers, " · 1 needs you") {
					t.Errorf("%s: the workers line says %q", where, workers)
				}
			}
		}
	}
}

func TestMovingOverAPinnedAgentKeepsWhatHidesItClosed(t *testing.T) {
	e := needyBehindLine(t, 140, "x-"+programs.IDCodex)
	m := e.m
	m.notice = ""
	press(m, "g")
	press(m, "g")
	key := pinnedLines(m)[0].key
	if on, ok := m.agents.CursorRow(); !ok || on.Key != key || !pinnedLines(m)[0].row.Selected {
		t.Fatalf("gg is on %q (%v)", on.Key, ok)
	}
	if listed(m, "x-"+programs.IDCodex) {
		t.Fatal("gg opened the workers line")
	}
	if line := bottomLine(m); !strings.Contains(line, "reply") && !strings.Contains(line, "open") {
		t.Errorf("the bottom line has none of the agent's keys: %q", line)
	}
	press(m, "j")
	if on, ok := m.agents.CursorRow(); !ok || on.Key == key {
		t.Fatalf("j stayed on %q", on.Key)
	}
	press(m, "k")
	if on, ok := m.agents.CursorRow(); !ok || on.Key != key {
		t.Fatalf("k went to %q", on.Key)
	}
}

func TestAFoldedMachinesAgentThatNeedsYouIsStillCounted(t *testing.T) {
	g := crewScene(t, false)
	m := g.m
	m.notice = ""
	before := m.oneNeedsCount()
	m.agents.Inner().Folded = map[string]bool{agentsview.MachinePrefix + "studio": true}
	if after := m.oneNeedsCount(); before == 0 || after != before {
		t.Errorf("%d counted with studio open, %d folded", before, after)
	}
	if got := len(m.inboxNeeds()); got != before {
		t.Errorf("the inbox has %d, the bottom line %d", got, before)
	}
}

func TestTheFoldedOtherLineSaysThatSomeoneNeedsYou(t *testing.T) {
	m := &Model{}
	head := agentsview.Row{Head: true, Key: "head:"}
	head.Name, head.Fold, head.Summary = "Other", agentsview.MarkFolded, "4 agents · needs you"
	if got := m.oneHeading(head).row.Name; got != "other · 4 agents · needs you" {
		t.Errorf("Other says %q", got)
	}
	head.Summary = "4 agents · working"
	if got := m.oneHeading(head).row.Name; got != "other · 4 agents" {
		t.Errorf("Other says %q", got)
	}
}
