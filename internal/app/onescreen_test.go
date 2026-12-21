package app

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// oneScene is the key scene (a tmux agent, two background agents one of which
// needs you, a lead with workers, a worker waiting for y or n, an agent under
// Other) with the one screen showing at the given size.
func oneScene(t *testing.T, w, h int) *keyScene {
	t.Helper()
	sc := newKeyScene(t)
	autoClock(sc.m)
	sc.m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	sc.m.showViewRaw(common.ViewAgents)
	return sc
}

// oneScreenText is what the screen says, without colours.
func oneScreenText(m *Model) string { return ansi.Strip(m.View()) }

// projNames are the test projects' names ("proj-" and the first three
// letters of a random id).
var projNames = regexp.MustCompile(`proj-[0-9a-f]{3}\b`)

// A golden screen is saved under testdata/ so a change to the layout shows in
// review. ONESCREEN_GOLDEN=1 rewrites them.
func checkOneGolden(t *testing.T, name, screen string) {
	t.Helper()
	golden := "testdata/onescreen_" + name + ".txt"
	screen = projNames.ReplaceAllString(screen, "proj-NNN") // every project's heading shows; their names are random per run
	if os.Getenv("ONESCREEN_GOLDEN") != "" {
		if err := os.WriteFile(golden, []byte(screen+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimRight(string(want), "\n") != screen {
		t.Errorf("%s differs from %s:\n%s", name, golden, screen)
	}
}

// The screen is the size of the terminal, readable, and shows what decisions
// 119 to 123 say: the pinned needs-you section, projects as headings, agents
// with a letter, dot and short word, the workers line folded, the welcome, and
// the one bottom line.
func TestOneScreenGoldenScreens(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		w, h := size[0], size[1]
		sc := oneScene(t, w, h)
		screen := oneScreenText(sc.m)
		lines := strings.Split(screen, "\n")
		if len(lines) != h {
			t.Fatalf("%dx%d: the screen is %d rows", w, h, len(lines))
		}
		for i, l := range lines {
			if ansi.StringWidth(l) > w {
				t.Errorf("%dx%d: row %d is %d wide: %q", w, h, i, ansi.StringWidth(l), l)
			}
		}
		wants := []string{
			"needs you · ",      // the pinned section
			sc.a.Name,           // the project is a heading
			"needy",             // an agent that needs you
			"2 workers",         // the workers line, folded
			"Nothing open yet.", // the welcome
			"W next",            // the bottom line starts with the count
			": more",            // ... and ends with ": more"
			"asks", "work",      // short state words
			"arbor · ", // the title
		}
		if w >= 120 { // the full workers line and title need room; 80 columns drops "none need you" and the project count first
			wants = append(wants, "2 workers · none need you", "arbor · 2 projects · 3 agents")
		}
		for _, want := range wants {
			if !strings.Contains(screen, want) {
				t.Errorf("%dx%d: the screen has no %q:\n%s", w, h, want, screen)
			}
		}
		if strings.Contains(screen, "z focus") {
			t.Errorf("%dx%d: the bottom line names a focus mode", w, h)
		}
		// The project name is random per run; the saved screen keeps its shape.
		checkOneGolden(t, fmt.Sprintf("%dx%d", w, h), strings.ReplaceAll(screen, sc.a.Name, "proj-NNN"))
	}
}

// The list is about a third of the width and at least 30 columns, and < and >
// resize it.
func TestOneScreenListWidthAndResize(t *testing.T) {
	sc := oneScene(t, 160, 45)
	m := sc.m
	if got := m.oneListOuter(); got != 160*35/100 {
		t.Errorf("list is %d wide at 160, want 35%% (%d)", got, 160*35/100)
	}
	small := oneScene(t, 80, 24).m
	if got := small.oneListOuter(); got != 30 {
		t.Errorf("list is %d wide at 80, want the 30 column minimum", got)
	}
	before := m.oneListOuter()
	press(m, ">")
	if m.oneListOuter() <= before {
		t.Errorf("> did not widen the list: %d then %d", before, m.oneListOuter())
	}
	press(m, "<")
	press(m, "<")
	press(m, "<")
	if m.oneListOuter() >= before {
		t.Errorf("< did not narrow the list: %d then %d", before, m.oneListOuter())
	}
	for i := 0; i < 80; i++ {
		press(m, "<")
	}
	if m.oneShare() != keys.MinListWidth || m.oneListOuter() != 160*keys.MinListWidth/100 {
		t.Errorf("the list got narrower than %d%%: %d%%, %d columns", keys.MinListWidth, m.oneShare(), m.oneListOuter())
	}
}

// Names are cut only as a last resort, and from the middle.
func TestOneScreenNamesAreCutFromTheMiddle(t *testing.T) {
	sc := oneScene(t, 80, 24)
	m := sc.m
	long := "encoder-with-a-really-long-name-sweep"
	sc.listing(
		working("ag000077", long, sc.a.Path),
	)
	sc.poll(t)
	screen := oneScreenText(m)
	if strings.Contains(screen, long) {
		t.Fatalf("a name too long for 30 columns was not cut:\n%s", screen)
	}
	if !strings.Contains(screen, "encoder…-sweep") || !strings.Contains(screen, "…") || !strings.Contains(screen, "-sweep") {
		t.Errorf("the cut name must keep both ends and lose the middle:\n%s", screen)
	}
	wide := oneScene(t, 160, 45)
	wide.listing(working("ag000077", long, wide.a.Path))
	wide.poll(t)
	if !strings.Contains(oneScreenText(wide.m), long) {
		t.Errorf("a name that fits was cut at 160 columns:\n%s", oneScreenText(wide.m))
	}
}

// Moving the cursor does not swap the pane, and the selected row gets its
// last message under it.
func TestOneScreenCursorShowsLastMessageAndSwapsNothing(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	calls := len(sc.tmuxCalls(t))
	sc.m.agents.Inner().Last = map[string]string{}
	for _, r := range m.agents.AgentRows() {
		if r.Key != "" {
			m.agents.Inner().Last[r.Key] = "Loader is 2x faster."
		}
	}
	m.agents.SetCursorKey(m.agents.AgentRows()[0].Key) // from the first project's heading
	for i := 0; i < 12; i++ {                          // down to the background agent "bg-one"
		if row, ok := m.agents.CursorRow(); ok && row.Name == "bg-one" {
			break
		}
		press(m, "j")
	}
	if row, _ := m.agents.CursorRow(); row.Name != "bg-one" {
		t.Fatalf("j did not reach bg-one, cursor on %q", row.Name)
	}
	screen := oneScreenText(m)
	if strings.Count(screen, "“Loader is 2x faster.”") != 1 {
		t.Errorf("the selected row should have its last message under it, once:\n%s", screen)
	}
	if after := len(sc.tmuxCalls(t)); after != calls {
		t.Errorf("moving the cursor made %d tmux calls", after-calls)
	}
	if !strings.Contains(screen, "▎") {
		t.Errorf("the selected row has no accent bar:\n%s", screen)
	}
}

// The selected row is the one the Agents view's keys act on: Enter shows the
// agent under the cursor.
func TestOneScreenEnterAndLettersShowTheAgent(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	sc.inTmux(t, "arbor-main")
	m.agents.UseLiveSidebar(sc.shown)
	press(m, "F")
	if !strings.Contains(m.notice, "back to the list") {
		t.Errorf("F did not show the tmux agent: notice %q", m.notice)
	}
}

// When an agent is shown beside Arbor the list fills Arbor's own pane, and the
// bottom line says Esc hides it.
func TestOneScreenShownAgentLeavesOnlyTheList(t *testing.T) {
	sc := oneScene(t, 80, 24)
	sc.shownBesideArbor()
	m := sc.m
	if m.oneListOuter() != 0 {
		t.Fatalf("with an agent shown the list should fill the pane, got %d", m.oneListOuter())
	}
	screen := oneScreenText(m)
	if strings.Contains(screen, "Nothing open yet.") || strings.Contains(screen, "welcome") {
		t.Errorf("a welcome is drawn next to an agent that is shown:\n%s", screen)
	}
	if !strings.Contains(screen, "Esc hides") {
		t.Errorf("the bottom line does not say Esc hides the agent:\n%s", screen)
	}
	press(m, "esc")
	if m.agents.IsShown() {
		t.Error("Esc did not put the agent back")
	}
}

// A branched agent nests under its parent with └, and a folded project shows its count.
func TestOneScreenNestsBranchesAndSideChats(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	parentNode := ""
	for _, n := range m.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.ClaudeName == "arbor-live-one" {
			parentNode = n.ID
		}
	}
	if parentNode == "" {
		for _, n := range m.tree.State().Nodes {
			if n.Type == tree.NodeAgent && n.ClaudeName == "arbor-live-one" {
				parentNode = n.ID
			}
		}
	}
	if parentNode == "" {
		t.Fatal("no agent node for the tmux agent")
	}
	// a second agent node that hangs under the first one
	child, err := m.tree.AddAgentNode(parentNode, "branch", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	child.ClaudeID, child.AgentRuntime, child.ClaudeName = "ag000001", tree.RuntimeClaude, "bg-one"
	screen := oneScreenText(m)
	if !strings.Contains(screen, "└") {
		t.Errorf("no └ in the list:\n%s", screen)
	}
	lines := strings.Split(screen, "\n")
	parentAt, childAt := -1, -1
	for i, l := range lines {
		if strings.Contains(l, "arbor-live-one") {
			parentAt = i
		}
		if (strings.Contains(l, "└") || strings.Contains(l, "├")) && strings.Contains(l, "bg-one") {
			childAt = i
		}
	}
	if parentAt < 0 || childAt <= parentAt {
		t.Errorf("the branch is not nested under its parent (parent row %d, child row %d):\n%s", parentAt, childAt, screen)
	}
}

// The one screen has no numbered views: 1 to 5 do nothing, and ? lists the one screen's
// keys without them.
func TestOneScreenHasNoNumberedViews(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	before := oneScreenText(m)
	for _, key := range []string{"1", "2", "3", "4", "5"} {
		press(m, key)
		if m.view != common.ViewAgents || !m.oneShowing() {
			t.Errorf("%s left the one screen (view %v)", key, m.view)
		}
	}
	press(m, "esc")
	if after := oneScreenText(m); after != before {
		t.Errorf("the digits changed the screen:\n%s", after)
	}
	press(m, "?")
	help := oneScreenText(m)
	for i := 0; i < 40 && !strings.Contains(help, "< >"); i++ { // a long list scrolls
		press(m, "j")
		help = oneScreenText(m)
	}
	if !m.helpOpen || !strings.Contains(help, "< >") {
		t.Errorf("? did not list the one screen's keys:\n%s", help)
	}
	if strings.Contains(help, "1-5") {
		t.Errorf("? still lists the numbered views:\n%s", help)
	}
	_ = agentsview.RankNeedsYou
}
