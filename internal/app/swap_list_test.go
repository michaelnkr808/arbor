package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func listScene(t *testing.T) *keyScene {
	t.Helper()
	sc := flowTeamScene(t)
	m := sc.m
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 60})
	press(m, "esc")
	if m.one.overlay != ovNone {
		t.Fatalf("the Pipeline page is still open: %v", m.one.overlay)
	}
	m.View()
	return sc
}

func (sc *keyScene) onRow(t *testing.T, name string) {
	t.Helper()
	sc.pointAgents(t, name, func(r agentsview.Row) bool { return r.Name == name && !r.Header })
	sc.m.one.onPinned = false
	sc.m.View()
}

func listNames(m *Model, project string) []string {
	var out []string
	for _, r := range m.agents.AgentRows() {
		if r.ProjectID == project && !r.Header && !r.Worker && !r.WorkersGroup && !r.FinishedGroup {
			out = append(out, r.Name)
		}
	}
	return out
}

func headNames(m *Model) []string {
	var out []string
	for _, r := range m.agents.AgentRows() {
		if r.Head && r.Remote == nil && r.ProjectID != "" && r.ProjectID != agentsview.RecentKey && r.ProjectID != workspace.PersonalID {
			out = append(out, r.ProjectID)
		}
	}
	return out
}

func swapped(names []string, a, b string) []string {
	out := slices.Clone(names)
	i, j := slices.Index(out, a), slices.Index(out, b)
	out[i], out[j] = out[j], out[i]
	return out
}

func TestListSSwapsTwoAgentsAndThePipelineFollows(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	before := listNames(m, sc.a.ID)
	last, above := before[len(before)-1], before[len(before)-2]
	sc.onRow(t, last)
	press(m, "s")
	if !m.listPicked() {
		t.Fatalf("s did not pick up %s: %q", last, m.notice)
	}
	press(m, "k")
	screen := oneScreenText(m)
	if !strings.Contains(screen, ui.TeamPickedMark) || !strings.Contains(screen, ui.TeamTargetMark) {
		t.Errorf("the two rows are not marked:\n%s", screen)
	}
	if b := bottomLine(m); !strings.HasPrefix(b, "Esc put it back") || !strings.Contains(b, "↵ swap") || !strings.Contains(b, "0 automatic order") {
		t.Errorf("bottom line %q", b)
	}
	press(m, "enter")
	want := swapped(before, last, above)
	if got := listNames(m, sc.a.ID); !slices.Equal(got, want) {
		t.Fatalf("after the swap %v, want %v (notice %q)", got, want, m.notice)
	}
	if row, _ := m.agents.CursorRow(); m.listPicked() || row.Name != last || !strings.Contains(m.notice, "order saved") {
		t.Errorf("after the swap: picked %v, cursor %q, notice %q", m.listPicked(), row.Name, m.notice)
	}
	team, _, _, _ := m.pipelineTeam()
	var boxes []string
	for _, n := range team.Nodes {
		if slices.Contains(want, n.Name) && n.Name != before[0] {
			boxes = append(boxes, n.Name)
		}
	}
	shown := slices.DeleteFunc(slices.Clone(want[1:]), func(n string) bool { return !slices.Contains(boxes, n) })
	if !slices.Equal(boxes, shown) {
		t.Errorf("the Pipeline page draws %v, the list %v", boxes, want)
	}
}

func TestAPipelineSwapShowsInTheListAndNoSavedPlaceIsDropped(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	before := listNames(m, sc.a.ID)
	sc.onRow(t, before[len(before)-1])
	for _, k := range []string{"s", "k", "s"} {
		press(m, k)
	}
	saved, err := m.ws.ReadPipelineOrder(sc.a.ID)
	if err != nil || len(saved) == 0 {
		t.Fatalf("the list saved %v, %v (notice %q)", saved, err, m.notice)
	}
	list := listNames(m, sc.a.ID)
	openPipelinePage(t, m)
	flowTeamBox(t, m, "needy")
	group := swapGroup(t, m)
	at := slices.Index(group, "needy")
	key, other := "j", at+1
	if at == len(group)-1 {
		key, other = "k", at-1
	}
	for _, k := range []string{"s", key, "enter"} {
		press(m, k)
	}
	if !strings.Contains(m.notice, "order saved") {
		t.Fatalf("the Pipeline page did not swap: %q", m.notice)
	}
	after, err := m.ws.ReadPipelineOrder(sc.a.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range saved {
		if !slices.Contains(after, k) {
			t.Errorf("the Pipeline swap dropped %q: %v, was %v", k, after, saved)
		}
	}
	if slices.Contains(list, group[other]) {
		got := listNames(m, sc.a.ID)
		if (slices.Index(got, "needy") < slices.Index(got, group[other])) == (slices.Index(list, "needy") < slices.Index(list, group[other])) {
			t.Errorf("the list did not follow the Pipeline swap of needy and %s: %v, was %v", group[other], got, list)
		}
	}
}

func openPipelinePage(t *testing.T, m *Model) {
	t.Helper()
	m.notice = ""
	m.openOverlay(ovPipeline)
	m.View()
	if m.one.overlay != ovPipeline {
		t.Fatalf("the Pipeline page did not open: %q", m.notice)
	}
}

func TestListEscPutsTheRowBackAndSavesNothing(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	before := listNames(m, sc.a.ID)
	sc.onRow(t, "needy")
	for _, k := range []string{"s", "j", "esc"} {
		press(m, k)
	}
	row, _ := m.agents.CursorRow()
	if got := listNames(m, sc.a.ID); !slices.Equal(got, before) || m.listPicked() || row.Name != "needy" {
		t.Errorf("after Esc: %v (was %v), picked %v, cursor %q", got, before, m.listPicked(), row.Name)
	}
	if _, err := os.Stat(m.ws.PipelineLayoutPath(sc.a.ID)); !os.IsNotExist(err) {
		t.Errorf("Esc saved an order: %v", err)
	}
}

func TestNoOtherKeyActsWhileARowIsPickedUp(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	sc.onRow(t, "needy")
	press(m, "s")
	for _, k := range []string{nextUpKey, flipKey, ":", "?", ",", "~", "r", "A", "d", "e", "tab", "x", "q", "5", "G", "g", "z", " ", "F"} {
		press(m, k)
		m.View()
		if !m.listPicked() || m.one.overlay != ovNone || m.helpOpen || m.line.open() || m.agents.ReplyOpen() || m.inbox.Open || m.agents.IsShown() {
			t.Fatalf("%q acted while a row is picked up: picked %v, overlay %v, help %v, line %v", k, m.listPicked(), m.one.overlay, m.helpOpen, m.line.open())
		}
	}
	if m.listClickable() {
		t.Error("a click on a row still acts while a row is picked up")
	}
	press(m, "esc")
	if m.listPicked() {
		t.Error("Esc did not put the row back")
	}
}

func TestListZeroPutsTheGroupBackInItsAutomaticOrder(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	before := listNames(m, sc.a.ID)
	sc.onRow(t, before[len(before)-1])
	for _, k := range []string{"s", "k", "enter"} {
		press(m, k)
	}
	if slices.Equal(listNames(m, sc.a.ID), before) {
		t.Fatalf("no swap: %q", m.notice)
	}
	for _, k := range []string{"s", "0"} {
		press(m, k)
	}
	if got := listNames(m, sc.a.ID); !slices.Equal(got, before) || m.listPicked() || !strings.Contains(m.notice, "automatic order") {
		t.Errorf("after 0: %v, want %v, picked %v, notice %q", got, before, m.listPicked(), m.notice)
	}
}

func TestListSSaysWhyARowStaysPut(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	try := func(what, want string) {
		t.Helper()
		m.View()
		press(m, "s")
		if m.listPicked() || !strings.Contains(m.notice, want) {
			t.Errorf("%s: picked %v, notice %q, want %q", what, m.listPicked(), m.notice, want)
		}
		m.one.pick = listPick{}
	}
	sc.onRow(t, "bg-one")
	try("the lead", "the lead stays first")
	sc.pointAgents(t, "workers line", func(r agentsview.Row) bool { return r.WorkersGroup })
	try("the workers line", "stays under its agent")
	sc.pointAgents(t, "Other", func(r agentsview.Row) bool { return r.Head && r.ProjectID == "" && r.Remote == nil })
	try("Other", "Other stays")
	sc.pointAgents(t, "an agent in Other", func(r agentsview.Row) bool { return !r.Header && r.ProjectID == "" && r.Remote == nil })
	try("an agent in Other", "stays put")
	sc.pointAgents(t, "Recent", func(r agentsview.Row) bool { return r.ProjectID == agentsview.RecentKey && r.Selectable() })
	try("Recent", "Recent stays")
	for _, l := range oneSelectable(m.oneLines()) {
		if l.pinned {
			m.oneGo(l)
			m.one.onPinned = true
			try("a needs-you row", "needs-you rows")
			break
		}
	}
}

func TestWorkersOfOneLeadSwap(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	crewOpen := func() []string {
		var out []string
		for _, r := range m.agents.AgentRows() {
			if r.Worker {
				out = append(out, r.Name)
			}
		}
		return out
	}
	sc.pointAgents(t, "workers line", func(r agentsview.Row) bool { return r.WorkersGroup })
	m.View()
	if len(crewOpen()) < 2 {
		press(m, " ")
	}
	if got := crewOpen(); !slices.Equal(got, []string{"first", "second"}) {
		t.Fatalf("workers %v", got)
	}
	sc.onRow(t, "second")
	for _, k := range []string{"s", "up", "enter"} {
		press(m, k)
	}
	if got := crewOpen(); !slices.Equal(got, []string{"second", "first"}) {
		t.Errorf("after the swap %v (notice %q)", got, m.notice)
	}
}

func TestSOnAProjectHeadingMovesTheWholeProjectEverywhere(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	before := headNames(m)
	if len(before) < 2 {
		t.Fatalf("projects %v", before)
	}
	inFirst := listNames(m, sc.a.ID)
	sc.pointAgents(t, "heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == before[1] })
	m.View()
	for _, k := range []string{"s", "k", "enter"} {
		press(m, k)
	}
	want := swapped(before, before[0], before[1])
	if got := headNames(m); !slices.Equal(got, want) {
		t.Fatalf("headings %v, want %v (notice %q)", got, want, m.notice)
	}
	if got := listNames(m, sc.a.ID); !slices.Equal(got, inFirst) {
		t.Errorf("the project's agents changed: %v, was %v", got, inFirst)
	}
	m.openSwitcher()
	var page []string
	for _, p := range m.switcher.projects {
		if slices.Contains(want, p.ID) {
			page = append(page, p.ID)
		}
	}
	m.switcher = nil
	if !slices.Equal(page, want) {
		t.Errorf("the Projects page shows %v, want %v", page, want)
	}
	sc.pointAgents(t, "heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == before[1] })
	m.View()
	for _, k := range []string{"s", "0"} {
		press(m, k)
	}
	if got := headNames(m); !slices.Equal(got, before) {
		t.Errorf("after 0 %v, want %v (notice %q)", got, before, m.notice)
	}
}

func TestAnotherWindowsOrderShowsAfterAPoll(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	sc.poll(t)
	agents, heads := listNames(m, sc.a.ID), headNames(m)
	other := workspace.Open(m.ws.Home())
	var keys []string
	for _, n := range slices.Backward(agents) {
		keys = append(keys, "name:"+n)
	}
	if _, err := other.UpdatePipelineOrder(sc.a.ID, func([]string) []string { return keys }); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(heads)
	if _, err := other.UpdateProjectOrder(func([]string) []string { return heads }); err != nil {
		t.Fatal(err)
	}
	if got := listNames(m, sc.a.ID); !slices.Equal(got, agents) {
		t.Errorf("the draw read the files: %v", got)
	}
	sc.poll(t)
	if got := headNames(m); !slices.Equal(got, heads) {
		t.Errorf("projects %v, want %v", got, heads)
	}
	got := listNames(m, sc.a.ID)
	want := slices.Clone(agents)
	slices.Reverse(want)
	lead := got[0]
	want = append([]string{lead}, slices.DeleteFunc(want, func(n string) bool { return n == lead })...)
	if !slices.Equal(got, want) {
		t.Errorf("agents %v, want %v", got, want)
	}
}

func TestANewAgentGoesLastAndAStoppedOneKeepsItsPlace(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	sc.poll(t)
	sc.onRow(t, "needy")
	for _, k := range []string{"s", "j", "enter"} {
		press(m, k)
	}
	want := listNames(m, sc.a.ID)
	if !strings.Contains(m.notice, "order saved") {
		t.Fatalf("no swap: %q", m.notice)
	}
	sc.listing(
		working("ag000009", "aaa-new", sc.a.Path),
		interactive("i0000001", "one", sc.a.Path, 500, "working", "busy"),
		working("ag000001", "bg-one", sc.a.Path),
		blocked("ag000012", "needy", sc.a.Path),
		interactive("i0000008", "term", sc.a.Path, 900, "working", "busy"),
	)
	for range 4 {
		sc.poll(t)
	}
	got := listNames(m, sc.a.ID)
	if len(got) == 0 || got[len(got)-1] != "aaa-new" {
		t.Errorf("the new agent is not last: %v", got)
	}
	rest := slices.DeleteFunc(slices.Clone(got), func(n string) bool { return n == "aaa-new" })
	if !slices.Equal(rest, want) {
		t.Errorf("after needy came back under a new id %v, want %v", rest, want)
	}
}

func TestPastedTextNeverPicksUpOrSavesAnOrder(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	before := listNames(m, sc.a.ID)
	sc.onRow(t, "needy")
	for _, k := range []tea.KeyMsg{burst("sjs"), burst("sj\n"), {Type: tea.KeyRunes, Runes: []rune("sjs"), Paste: true}} {
		send(m, k)
		m.Update(burstFlushMsg{seq: m.burstGroup.seq})
		if m.listPicked() {
			t.Errorf("%q picked a row up", k.String())
		}
	}
	if got := listNames(m, sc.a.ID); !slices.Equal(got, before) {
		t.Errorf("a paste changed the order: %v, was %v", got, before)
	}
}

func TestAKeyRightBehindAnotherOneSavesNoOrder(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	before := listNames(m, sc.a.ID)
	sc.onRow(t, "needy")
	press(m, "s")
	press(m, "j")
	if !m.listPicked() {
		t.Fatalf("s did not pick up needy: %q", m.notice)
	}
	m.letterHold, m.gate.quiet = true, false
	for _, k := range []string{"enter", "s", "0"} {
		m.oneScreenKey(keyOf(k))
	}
	if !m.listPicked() || m.notice != swapAloneNote {
		t.Errorf("a key right behind another one: picked %v, notice %q", m.listPicked(), m.notice)
	}
	if b := bottomLine(m); !strings.Contains(b, "That key was not taken") {
		t.Errorf("the refusal is not on the screen: %q", b)
	}
	if got := listNames(m, sc.a.ID); !slices.Equal(got, before) {
		t.Errorf("the order changed: %v, was %v", got, before)
	}
	if _, err := os.Stat(m.ws.PipelineLayoutPath(sc.a.ID)); !os.IsNotExist(err) {
		t.Errorf("an order was saved: %v", err)
	}
}

func TestSInTheInboxDoesNothingAndACountBeforeSIsDropped(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	sc.onRow(t, "needy")
	m.inbox.Open = true
	m.View()
	hidden := m.keys.Settings.HideSummaries
	press(m, "s")
	if m.one.pick.key != "" || m.keys.Settings.HideSummaries != hidden || !strings.Contains(m.notice, "works on a row of the list") {
		t.Errorf("s in the inbox: pick %q, notice %q", m.one.pick.key, m.notice)
	}
	m.inbox.Open = false
	sc.onRow(t, "needy")
	m.keys.Settings.Vim = true
	rows := listNames(m, sc.a.ID)
	for _, k := range []string{"5", "s", "j"} {
		press(m, k)
	}
	row, _ := m.agents.CursorRow()
	if at := slices.Index(rows, "needy"); !m.listPicked() || row.Name != rows[min(at+1, len(rows)-1)] {
		t.Errorf("5 s j: picked %v, cursor %q in %v", m.listPicked(), row.Name, rows)
	}
}

func TestThePickUpLineOfTheListFitsOneLineAt80Columns(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	sc.onRow(t, "needy")
	press(m, "s")
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasPrefix(last, "Esc put it back") || !strings.Contains(last, "↵ swap") || !strings.Contains(last, "0 automatic order") {
		t.Errorf("the line is %q", last)
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 80 {
			t.Errorf("a line is wider than 80 columns: %q", l)
		}
	}
}

func TestTheProjectsOrderIsTheOrderOfThePipelinePages(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	sc.listing(working("ag000001", "bg-one", sc.a.Path), working("ag000031", "beta-one", sc.b.Path))
	for range 4 {
		sc.poll(t)
	}
	pages := func() []string {
		boards, _ := m.pipelineBoards()
		var out []string
		for _, b := range boards {
			if b.Project.ID == sc.a.ID || b.Project.ID == sc.b.ID {
				out = append(out, b.Project.ID)
			}
		}
		return out
	}
	before := pages()
	if len(before) != 2 {
		t.Fatalf("pages %v", before)
	}
	sc.pointAgents(t, "heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == before[1] })
	m.View()
	press(m, "s")
	for range 10 {
		if row, _ := m.agents.CursorRow(); row.ProjectID == before[0] {
			break
		}
		press(m, "k")
	}
	press(m, "enter")
	if got := pages(); !slices.Equal(got, swapped(before, before[0], before[1])) {
		t.Errorf("the Pipeline pages are %v, were %v (notice %q)", got, before, m.notice)
	}
}

func TestAnOrderFileOf017IsFollowedInTheListAndOnThePipelinePage(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	agents := listNames(m, sc.a.ID)
	rest := slices.Clone(agents[1:])
	slices.Reverse(rest)
	inFile := func() []string {
		return slices.DeleteFunc(listNames(m, sc.a.ID), func(n string) bool { return n == agents[0] })
	}
	path := m.ws.PipelineLayoutPath(sc.a.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	wrote := "{\n  \"order\": [\n    \"name:gone\",\n    \"name:" + strings.Join(rest, "\",\n    \"name:") + "\"\n  ]\n}\n"
	if err := os.WriteFile(path, []byte(wrote), 0o600); err != nil {
		t.Fatal(err)
	}
	sc.poll(t)
	if got := inFile(); !slices.Equal(got, rest) {
		t.Fatalf("the list shows %v, want %v (notice %q)", got, rest, m.notice)
	}
	openPipelinePage(t, m)
	flowTeamBox(t, m, "needy")
	both := slices.DeleteFunc(swapGroup(t, m), func(n string) bool { return !slices.Contains(rest, n) })
	if shown := slices.DeleteFunc(slices.Clone(rest), func(n string) bool { return !slices.Contains(both, n) }); len(both) == 0 || !slices.Equal(both, shown) {
		t.Errorf("the Pipeline page draws %v, the file says %v", both, rest)
	}
	press(m, "esc")
	sc.onRow(t, rest[0])
	for _, k := range []string{"s", "j", "enter"} {
		press(m, k)
	}
	if got, want := inFile(), swapped(rest, rest[0], rest[1]); !slices.Equal(got, want) {
		t.Errorf("after a swap %v, want %v (notice %q)", got, want, m.notice)
	}
	saved, err := m.ws.ReadPipelineOrder(sc.a.ID)
	if err != nil || len(saved) == 0 || saved[0] != "name:gone" {
		t.Errorf("the swap dropped a saved place: %v, %v", saved, err)
	}
	for _, n := range rest {
		if !slices.Contains(saved, "name:"+n) {
			t.Errorf("the swap dropped %s: %v", n, saved)
		}
	}
}
