package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/ui"
)

func swapScene(t *testing.T) *keyScene {
	t.Helper()
	sc := flowTeamScene(t)
	sc.m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	sc.m.View()
	flowTeamBox(t, sc.m, "sleepy")
	return sc
}

func swapRow(t *testing.T, m *Model, name string) int {
	t.Helper()
	for row, line := range strings.Split(oneScreenText(m), "\n") {
		if strings.Contains(line, "╭") && strings.Contains(line, " "+name+" ") {
			return row
		}
	}
	t.Fatalf("no box titled %q:\n%s", name, oneScreenText(m))
	return 0
}

func swapGroup(t *testing.T, m *Model) []string {
	t.Helper()
	team, _, _, _ := m.pipelineTeam()
	var names []string
	for _, id := range team.Group(m.pipe.box) {
		names = append(names, team.Name(id))
	}
	return names
}

func TestPipelineSSwapsTwoBoxesAndSavesTheOrder(t *testing.T) {
	sc := swapScene(t)
	m := sc.m
	group := swapGroup(t, m)
	at := slices.Index(group, "sleepy")
	if at < 1 {
		t.Fatalf("sleepy has no box before it: %v", group)
	}
	above := group[at-1]
	if swapRow(t, m, above) >= swapRow(t, m, "sleepy") {
		t.Fatal("the scene does not draw the box above sleepy above it")
	}
	press(m, "s")
	if !strings.Contains(oneScreenText(m), ui.TeamPickedMark+"○ sleepy") && !strings.Contains(ansi.Strip(oneScreenText(m)), ui.TeamPickedMark) {
		t.Errorf("the picked box is not marked:\n%s", oneScreenText(m))
	}
	press(m, "k")
	press(m, "enter")
	got := swapGroup(t, m)
	want := slices.Clone(group)
	want[at-1], want[at] = want[at], want[at-1]
	if !slices.Equal(got, want) {
		t.Fatalf("after the swap %v, want %v", got, want)
	}
	if swapRow(t, m, "sleepy") >= swapRow(t, m, above) {
		t.Error("sleepy is not drawn above the box it swapped with")
	}
	if m.pipe.pick != "" || m.pipe.boxName != "sleepy" || !strings.Contains(m.notice, "order saved") {
		t.Errorf("after the swap: pick %q, selected %q, notice %q", m.pipe.pick, m.pipe.boxName, m.notice)
	}
	if saved, err := m.ws.ReadPipelineOrder(sc.a.ID); err != nil || len(saved) == 0 {
		t.Fatalf("saved order %v, %v", saved, err)
	}
	m.pipe.order = nil
	if back := swapGroup(t, m); !slices.Equal(back, want) {
		t.Errorf("read back %v, want %v", back, want)
	}
}

func TestPipelineEscPutsThePickedBoxBackAndSavesNothing(t *testing.T) {
	sc := swapScene(t)
	m := sc.m
	group := swapGroup(t, m)
	for _, k := range []string{"s", "k", "esc"} {
		press(m, k)
	}
	if got := swapGroup(t, m); !slices.Equal(got, group) {
		t.Errorf("Esc changed the order: %v, was %v", got, group)
	}
	if m.pipe.pick != "" || m.pipe.boxName != "sleepy" || m.one.overlay != ovPipeline {
		t.Errorf("after Esc: pick %q, selected %q, overlay %v", m.pipe.pick, m.pipe.boxName, m.one.overlay)
	}
	if _, err := os.Stat(m.ws.PipelineLayoutPath(sc.a.ID)); !os.IsNotExist(err) {
		t.Errorf("Esc saved an order: %v", err)
	}
}

func TestPipelineZeroPutsEveryBoxBackInItsAutomaticOrder(t *testing.T) {
	sc := swapScene(t)
	m := sc.m
	group := swapGroup(t, m)
	for _, k := range []string{"s", "k", "s"} {
		press(m, k)
	}
	if slices.Equal(swapGroup(t, m), group) {
		t.Fatal("s did not swap")
	}
	press(m, "0")
	if got := swapGroup(t, m); !slices.Equal(got, group) {
		t.Errorf("after 0 the order is %v, want %v", got, group)
	}
	if saved, err := m.ws.ReadPipelineOrder(sc.a.ID); err != nil || len(saved) != 0 {
		t.Errorf("after 0 the saved order is %v, %v", saved, err)
	}
	if !strings.Contains(m.notice, "automatic order") {
		t.Errorf("0 does not say what it did: %q", m.notice)
	}
}

func TestPipelineNoKeyLeavesThePageWhileABoxIsPickedUp(t *testing.T) {
	m := swapScene(t).m
	press(m, "s")
	for _, k := range []string{nextUpKey, flipKey, ":", "?", ",", "r", "A", "d", "e", "[", "tab", "x"} {
		press(m, k)
		m.View()
		if m.one.overlay != ovPipeline || m.pipe.pick == "" || m.helpOpen || m.line.open() || m.agents.ReplyOpen() || m.agents.IsShown() || m.pipe.doneOpen {
			t.Fatalf("%q while a box is picked up: overlay %v, pick %q, help %v, line %v, reply %v, shown %v, done %v",
				k, m.one.overlay, m.pipe.pick, m.helpOpen, m.line.open(), m.agents.ReplyOpen(), m.agents.IsShown(), m.pipe.doneOpen)
		}
	}
	m.notice = ""
	if b := bottomLine(m); !strings.HasPrefix(strings.TrimSpace(b[strings.Index(b, "Esc"):]), "Esc put it back") || strings.Contains(b, "Esc closes") {
		t.Errorf("the bottom line while a box is picked up: %q", b)
	}
	press(m, "esc")
	if m.one.overlay != ovPipeline || m.pipe.pick != "" {
		t.Errorf("Esc put the box back and closed the page: overlay %v", m.one.overlay)
	}
}

func TestPipelineSOnTheLeadOnlySaysWhatSwaps(t *testing.T) {
	m := swapScene(t).m
	flowTeamBox(t, m, "bg-one")
	press(m, "s")
	if m.pipe.pick != "" || !strings.Contains(m.notice, "stay put") {
		t.Errorf("s on the lead: pick %q, notice %q", m.pipe.pick, m.notice)
	}
}
