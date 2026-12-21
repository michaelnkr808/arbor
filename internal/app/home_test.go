package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/docs"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// homeEnvAt is a home env of the given size with a clock that moves on, so a
// panel counts as drawn after one View (onescreen_panel.go's hold).
func homeEnvAt(t *testing.T, settings keys.Settings, w, h int) *homeEnv {
	t.Helper()
	e := newHomeEnv(t, true, settings)
	autoClock(e.m)
	send(e.m, tea.WindowSizeMsg{Width: w, Height: h})
	e.m.View()
	return e
}

// pressDrawn presses a key and draws, the way a person sees each key land.
func pressDrawn(m *Model, keys ...string) {
	for _, k := range keys {
		press(m, k)
		m.View()
	}
}

// runPaletteWord types a palette word and Enter.
func runPaletteWord(m *Model, word string) {
	pressDrawn(m, ":")
	for _, r := range word {
		pressDrawn(m, string(r))
	}
	pressDrawn(m, "enter")
}

func TestHomeOpensWithTildeAndColonHomeAndEscCloses(t *testing.T) {
	s := keys.DefaultSettings()
	e := homeEnvAt(t, s, 80, 24)
	if e.m.one.overlay == ovHome {
		t.Fatal("Home opened by itself on a run that has seen the introduction")
	}
	pressDrawn(e.m, "~")
	screen := screenText(e.m)
	if e.m.one.overlay != ovHome {
		t.Fatalf("~ did not open Home:\n%s", screen)
	}
	for _, want := range []string{"agents", "settings", "guide", "usage", "nothing needs you"} {
		if !strings.Contains(screen, want) {
			t.Errorf("Home has no %q:\n%s", want, screen)
		}
	}
	pressDrawn(e.m, "esc")
	if e.m.oneOverlayOpen() {
		t.Errorf("Esc left %q open", e.m.one.overlay.name())
	}
	pressDrawn(e.m, "~", "~")
	if e.m.oneOverlayOpen() {
		t.Errorf("~ in Home should close it like Esc")
	}
	runPaletteWord(e.m, "home")
	if e.m.one.overlay != ovHome {
		t.Errorf(":home did not open Home")
	}
}

// Every place on Home opens what it says, or (a place that only says
// something, or one refused here) keeps Home open with a notice.
func TestHomeEveryPlaceOpens(t *testing.T) {
	s := keys.DefaultSettings()
	opened := map[string]func(m *Model) bool{
		"Agents":     func(m *Model) bool { return !m.oneOverlayOpen() && !m.inbox.Open },
		"Guide":      func(m *Model) bool { return m.one.overlay == ovGuide },
		"Settings":   func(m *Model) bool { return m.one.overlay == ovSettings },
		"Identities": func(m *Model) bool { return m.one.overlay == ovIdentities },
		"Inbox":      func(m *Model) bool { return m.inbox.Open },
		"Projects":   func(m *Model) bool { return m.switcherOpen() },
		"Usage":      func(m *Model) bool { return m.one.overlay == ovUsage },
		"Pipeline":   func(m *Model) bool { return m.one.overlay == ovPipeline },
		"Search":     func(m *Model) bool { return m.one.overlay == ovSearch },
	}
	places := homePlaces()
	if len(places) != len(opened) {
		t.Fatalf("Home lists %d places, the test knows %d", len(places), len(opened))
	}
	for i, p := range places {
		e := homeEnvAt(t, s, 160, 45)
		pressDrawn(e.m, "~")
		for range i {
			pressDrawn(e.m, "j")
		}
		if e.m.home.cursor != i {
			t.Fatalf("%s: the cursor is on %d, want %d", p.name, e.m.home.cursor, i)
		}
		press(e.m, "enter")
		check := opened[p.name]
		if check == nil {
			t.Errorf("place %q is not known to the test", p.name)
			continue
		}
		if !check(e.m) {
			t.Errorf("Enter on %q opened nothing it should (overlay %q, notice %q)", p.name, e.m.one.overlay.name(), e.m.notice)
		}
	}
}

// Each place's own key on Home is a
// key or palette word that exists.
func TestHomeNamesOnlyKeysThatExist(t *testing.T) {
	for _, p := range homePlaces() {
		if why := guideKeyUnknown(p.key, false); why != "" {
			t.Errorf("Home's %s row: %s", p.name, why)
		}
	}
}

func screenText(m *Model) string { return ansi.Strip(m.View()) }

// Every launch opens on Home with the cursor on Agents, seen or not before:
// a fresh Model whose settings say tour_seen (an old file) draws Home first,
// Enter on Agents shows the list, and nothing is written to the settings.
func TestEveryLaunchOpensOnHomeAndEnterOnAgentsShowsTheList(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	if e.m.one.overlay != ovHome || e.m.home.cursor != 0 || !strings.Contains(screenText(e.m), "all sessions by project") {
		t.Fatalf("a launch should draw Home with the cursor on Agents:\n%s", screenText(e.m))
	}
	pressDrawn(e.m, "enter")
	if e.m.pageOpen() || e.m.one.overlay != ovNone {
		t.Fatalf("Enter on Agents should show the list, overlay %q", e.m.one.overlay.name())
	}
	if _, err := os.Stat(e.settingsPath); err == nil {
		t.Error("leaving Home wrote the settings file; nothing needs saving any more")
	}
	// Quit and reopen: the same again, with an old file that still says tour_seen.
	if err := os.WriteFile(e.settingsPath, []byte(`{"tour_seen":true,"vim":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	old, err := keys.LoadSettings(e.settingsPath)
	if err != nil {
		t.Fatalf("an old settings file with tour_seen should load: %v", err)
	}
	e2 := homeEnvAt(t, old, 80, 24)
	if e2.m.one.overlay != ovHome {
		t.Errorf("the second launch opened %q, want Home", e2.m.one.overlay.name())
	}
	pressDrawn(e2.m, "esc")
	if e2.m.one.overlay != ovNone {
		t.Errorf("Esc on Home should go to the list")
	}
}

// After a restart stopped some agents, Home says so and R on Home asks the
// restore question on the list.
func TestHomeShowsAndAnswersTheRestartRestoreNote(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	sc := oneScene(t, 160, 45)
	m := sc.m
	n, err := m.tree.AddAgentNode(tree.RootID, "bright-moss", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime = "term-a", true, tree.RuntimeClaude
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.ResumeID = "bright-moss", "%1", 100, "conv-a"
	n.WorktreePath, n.WorktreeBranch = t.TempDir(), "arbor/bright-moss"
	n.StoppedByRestart = true
	m.homeAtStart()
	if m.one.overlay != ovHome {
		t.Fatalf("a launch should open Home, got %q", m.one.overlay.name())
	}
	if s := screenText(m); !strings.Contains(s, "R restores") {
		t.Fatalf("Home does not say a restart stopped an agent:\n%s", s)
	}
	pressDrawn(m, "R")
	if m.one.overlay == ovHome || !m.tv.RestorePending() {
		t.Fatalf("R on Home should ask to restore on the list: overlay %q, pending %v", m.one.overlay.name(), m.tv.RestorePending())
	}
}

// Two Arbor windows: while another window holds the project, Home still
// opens and moves, and a place that would change something is refused with
// the reason while Home stays.
func TestHomeWhileTheProjectIsHeldElsewhere(t *testing.T) {
	shortWaits(t)
	e := newProjectEnv(t)
	m := e.m
	autoClock(m)
	m.Update(windowSize(160, 45))
	m.View()
	holdProject(t, e, e.a) // the other window
	pressDrawn(m, "d")     // a key that would change something finds the project held
	pressDrawn(m, "~")
	if m.one.overlay != ovHome {
		t.Fatalf("~ while held elsewhere: overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
	homeCursorTo(t, m, "Settings")
	press(m, "enter")
	if m.one.overlay != ovHome || !strings.Contains(m.notice, "Another Arbor window is changing") {
		t.Errorf("Settings from Home while held: overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
	m.View()
	// "," inside Home is Settings too, and is refused the same way (a review found it opened Settings).
	m.notice = ""
	pressDrawn(m, ",")
	if m.one.overlay != ovHome || !strings.Contains(m.notice, "Another Arbor window is changing") {
		t.Errorf(", in Home while held: overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
	homeCursorTo(t, m, "Guide") // the Guide only reads
	press(m, "enter")
	if m.one.overlay != ovGuide {
		t.Errorf("the Guide should open while held elsewhere: %q, %q", m.one.overlay.name(), m.notice)
	}
	m.View()
	pressDrawn(m, " ")
	if m.home.top == 0 {
		t.Error("the Guide should scroll while held elsewhere")
	}
	m.notice = ""
	pressDrawn(m, ",")
	if m.one.overlay != ovGuide || !strings.Contains(m.notice, "Another Arbor window is changing") {
		t.Errorf(", in the Guide while held: overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
}

// ~ works in the inbox as on the list (its welcome names it), and Esc goes
// back to the inbox.
func TestHomeOpensFromTheInbox(t *testing.T) {
	s := keys.DefaultSettings()
	e := homeEnvAt(t, s, 160, 45)
	pressDrawn(e.m, "tab")
	if !e.m.inbox.Open {
		t.Fatal("Tab did not open the inbox")
	}
	if line := bottomLine(e.m); !strings.Contains(line, "? keys") || !strings.Contains(line, "~ home") {
		t.Errorf("the inbox's bottom line does not name ? and ~: %q", line)
	}
	pressDrawn(e.m, "~")
	if e.m.one.overlay != ovHome {
		t.Fatalf("~ in the inbox did nothing: overlay %q, notice %q", e.m.one.overlay.name(), e.m.notice)
	}
	if screen := screenText(e.m); strings.Contains(screen, "arbor · inbox") || !strings.Contains(screen, "all sessions by project") {
		t.Errorf("Home opened from the inbox should take the whole window:\n%s", screen)
	}
	pressDrawn(e.m, "esc")
	if e.m.oneOverlayOpen() || !e.m.inbox.Open {
		t.Errorf("Esc from Home: overlay %q, inbox open %v", e.m.one.overlay.name(), e.m.inbox.Open)
	}
}

// ---- the Guide ----

func TestGuideIsTheRepositoryFile(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "guide.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != docs.Guide {
		t.Error("the Guide built into the program is not docs/guide.md")
	}
	for _, want := range []string{"## What Arbor is", "## Starting your first agent", "## Showing an agent and talking to it",
		"## Projects, worktrees and branches", "## Surviving a restart", "## The inbox", "## Settings", "docs/reference",
		"## Words Arbor uses", "press `A` then `1` to trust the folder"} {
		if !strings.Contains(docs.Guide, want) {
			t.Errorf("the Guide has no %q", want)
		}
	}
	for _, bad := range []string{"—", "–"} {
		if strings.Contains(docs.Guide, bad) {
			t.Errorf("the Guide uses a dash %q; say it with a comma, a colon or a full stop", bad)
		}
	}
}

func TestGuideScrollsPagesAndGoesBackToHome(t *testing.T) {
	s := keys.DefaultSettings()
	e := homeEnvAt(t, s, 80, 24)
	homeTo(t, e.m, "Guide")
	if e.m.one.overlay != ovGuide {
		t.Fatalf("Enter on Guide should open the Guide, got %q", e.m.one.overlay.name())
	}
	if !strings.Contains(screenText(e.m), "The Arbor guide") {
		t.Errorf("the Guide does not start at its top:\n%s", screenText(e.m))
	}
	pressDrawn(e.m, "j")
	if e.m.home.top != 1 {
		t.Errorf("j scrolled to %d, want 1", e.m.home.top)
	}
	pressDrawn(e.m, " ")
	if e.m.home.top <= 2 {
		t.Errorf("Space did not go down a page: top %d", e.m.home.top)
	}
	pressDrawn(e.m, "G")
	end := e.m.home.top
	if !strings.Contains(screenText(e.m), "docs/reference") {
		t.Errorf("G does not show the end:\n%s", screenText(e.m))
	}
	pressDrawn(e.m, "j")
	if e.m.home.top != end {
		t.Errorf("j past the end moved to %d", e.m.home.top)
	}
	pressDrawn(e.m, "g", "n")
	first := e.m.home.top
	if first == 0 || e.m.home.lines[first].Section == "" {
		t.Errorf("n did not go to a section: top %d", first)
	}
	pressDrawn(e.m, "n")
	if e.m.home.top <= first {
		t.Errorf("n again did not go on: %d after %d", e.m.home.top, first)
	}
	pressDrawn(e.m, "p")
	if e.m.home.top != first {
		t.Errorf("p went to %d, want %d", e.m.home.top, first)
	}
	pressDrawn(e.m, "esc")
	if e.m.one.overlay != ovHome {
		t.Errorf("Esc in a Guide opened from Home should go back to Home, got %q", e.m.one.overlay.name())
	}
	pressDrawn(e.m, "esc")
	runPaletteWord(e.m, "guide")
	if e.m.one.overlay != ovGuide {
		t.Fatalf(":guide did not open the Guide")
	}
	pressDrawn(e.m, "esc")
	if e.m.oneOverlayOpen() {
		t.Errorf("Esc in a Guide opened from the palette should close it, got %q", e.m.one.overlay.name())
	}
}

// Home and the Guide fit at 80 and 160 columns: the screen is the window's
// size, every row fits, and the selected place is on screen even when Home
// is taller than its panel.
func TestHomeAndGuideFit(t *testing.T) {
	s := keys.DefaultSettings()
	for _, size := range [][2]int{{80, 24}, {160, 45}, {80, 16}} {
		e := homeEnvAt(t, s, size[0], size[1])
		pressDrawn(e.m, "~")
		for range len(homePlaces()) {
			pressDrawn(e.m, "j")
		}
		checkFits(t, e.m, size[0], size[1], "Home")
		last := strings.ToLower(homePlaces()[len(homePlaces())-1].name)
		if !strings.Contains(screenText(e.m), last) {
			t.Errorf("%dx%d: the selected place %q is not on screen:\n%s", size[0], size[1], last, screenText(e.m))
		}
		pressDrawn(e.m, "esc")
		runPaletteWord(e.m, "guide")
		pressDrawn(e.m, " ")
		checkFits(t, e.m, size[0], size[1], "the Guide")
	}
}

func checkFits(t *testing.T, m *Model, w, h int, what string) {
	t.Helper()
	lines := strings.Split(screenText(m), "\n")
	if len(lines) != h {
		t.Errorf("%s at %dx%d: %d rows", what, w, h, len(lines))
	}
	for i, l := range lines {
		if ansi.StringWidth(l) > w {
			t.Errorf("%s at %dx%d: row %d is %d wide: %q", what, w, h, i, ansi.StringWidth(l), l)
		}
	}
}

// ---- the Guide can't rot ----

// guideNamedKeys turn the names the Guide writes for keys into the strings the
// key handlers switch on.
var guideNamedKeys = map[string]string{"Enter": "enter", "Esc": "esc", "Tab": "tab", "Space": " ", "Ctrl+F": "ctrl+f"}

// guideNotKeys are the code spans of the Guide that are not keys or commands:
// programs and folders.
var guideNotKeys = map[string]bool{
	"arbor": true, "docs/reference": true, "docs/reference/views-and-keys.md": true,
}

// settingsKeys are the keys the Settings page itself takes (settingsview).
func settingsKeys(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, h := range []handlerFunc{{"../settingsview/page.go", "HandleKey"}, {"../settingsview/page.go", "handleTabKey"}} {
		for k := range handledKeys(t, h, false) {
			out[k] = true
		}
	}
	return out
}

// guideKeyUnknown says why a key or command the Guide (or Home) names does not
// exist, "" when it does: a palette word must be a word of the palette, a key
// must be in the key table (or, in the Settings section, a key the Settings
// page takes).
func guideKeyUnknown(text string, settings bool, extra ...map[string]bool) string {
	if guideNotKeys[text] {
		return ""
	}
	if word, ok := strings.CutPrefix(text, ":"); ok {
		word, _, _ = strings.Cut(word, " ")
		if word == "" {
			return "" // the palette key itself
		}
		for _, c := range paletteCmds {
			if c.name == word {
				return ""
			}
			for _, a := range c.also {
				if a == word {
					return ""
				}
			}
		}
		return text + " is not a palette word"
	}
	key := text
	if k, ok := guideNamedKeys[text]; ok {
		key = k
	}
	if ui.IsLabelKey(key) {
		return ""
	}
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		return "" // the digit after A (answerKey takes 1 to 9 in answer mode)
	}
	for _, k := range ui.KeyTable {
		for _, kk := range k.Keys {
			if kk == key {
				return ""
			}
		}
	}
	if settings {
		for _, m := range extra {
			if m[key] {
				return ""
			}
		}
	}
	return text + " is no key of the key table"
}

func TestGuideNamesOnlyKeysAndCommandsThatExist(t *testing.T) {
	codes := ui.GuideCodes(docs.Guide)
	if len(codes) < 30 {
		t.Fatalf("only %d keys and commands found in the Guide; the reader looks broken", len(codes))
	}
	sk := settingsKeys(t)
	// The keys of the name question when an agent starts (Enter, Ctrl+F).
	nameKeys := handledKeys(t, handlerFunc{"host_tree.go", "handleClaudePromptKey"}, false)
	for _, c := range codes {
		if why := guideKeyUnknown(c.Text, c.Section == "Settings", sk); why != "" && !nameKeys[guideNamedKeys[c.Text]] {
			t.Errorf("the Guide's section %q names %q: %s", c.Section, c.Text, why)
		}
	}
	// The check itself catches a key that does not exist.
	if guideKeyUnknown("Y", false) == "" || guideKeyUnknown(":nosuchword", false) == "" || guideKeyUnknown("|", false) == "" {
		t.Error("guideKeyUnknown lets a missing key through")
	}
}

// ---- the list's bottom line ----

// On the list, the bottom line always ends with the key list and Home, at 80
// columns too, and both work from there.
func TestListBottomLineNamesKeysAndHome(t *testing.T) {
	for _, sc := range oneScenes() {
		m := sc.make(t)
		m.Update(windowSize(80, 24))
		line := bottomLine(m)
		if m.notice != "" || strings.TrimSpace(line) == "" {
			continue
		}
		if !strings.Contains(line, "? keys") || !strings.Contains(line, "~ home") {
			t.Errorf("%q: the bottom line does not name ? and ~: %q", sc.name, line)
		}
	}
	m := oneScenes()[0].make(t)
	if !pressChanges(m, "~") || m.one.overlay != ovHome {
		t.Error("~ named on the bottom line does not open Home")
	}
}

// Two Arbor windows: while the other window holds the project, R on Home still
// goes to the list and asks (a refusal, if any, comes from the restore itself,
// as on the list), because Home says "R restores them".
func TestROnHomeWhileTheProjectIsHeldElsewhere(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	sc := oneScene(t, 160, 45)
	m := sc.m
	stoppedAgent(t, m)
	m.persist()
	m.homeAtStart()
	screenOf(m)
	holdProject(t, sc.projectEnv, sc.a) // the other window
	longWait(t)
	press(m, "R")
	if m.one.overlay == ovHome {
		t.Fatalf("R on Home was refused while held elsewhere: overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
}

// A key on Home does not lose the startup notice: it stays until the list.
func TestStartupNoticeSurvivesKeysOnHome(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	e.m.startNotice = "A startup note"
	pressDrawn(e.m, "j")
	if !strings.Contains(screenText(e.m), "A startup note") {
		t.Errorf("the startup note was lost by a key on Home:\n%s", screenText(e.m))
	}
}

// Home lists R in its keys only when an agent waits to be restored.
func TestHomeListsROnlyWhenSomethingNeedsRestoring(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	for _, k := range e.m.helpFor().Keys {
		if k.Keys == "R" {
			t.Errorf("Home lists R with nothing to restore: %+v", k)
		}
	}
}

// Answering n to "Restore N agents?" keeps the note on Home and the list while
// a restart row remains; y ends it.
func TestNoToRestoreKeepsTheRestartNote(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	sc := oneScene(t, 160, 45)
	m := sc.m
	stoppedAgent(t, m)
	m.persist()
	m.homeAtStart()
	screenOf(m)
	longWait(t)
	press(m, "R")
	screenOf(m)
	longWait(t)
	if !m.tv.RestorePending() {
		t.Fatalf("R did not ask; notice %q", m.notice)
	}
	press(m, "n")
	if m.agents.RestoreNote() == "" {
		t.Error("n dropped the note while the restart row remains")
	}
	pressDrawn(m, "~")
	if s := screenText(m); !strings.Contains(s, "R restores") {
		t.Errorf("Home lost the note after n:\n%s", s)
	}
}

// With claude missing, Home says so under the needs line.
func TestHomeSaysWhenClaudeIsMissing(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	e := newHomeEnv(t, false, keys.DefaultSettings())
	send(e.m, tea.WindowSizeMsg{Width: 160, Height: 45})
	if s := screenText(e.m); !strings.Contains(s, "Claude Code is not ready") {
		t.Errorf("Home does not say claude is missing:\n%s", s)
	}
}

// The line on what needs you names the agents that fit whole, then "and N more".
func TestNeedsLineNamesTheAgents(t *testing.T) {
	for _, c := range []struct {
		names []string
		width int
		want  string
	}{
		{[]string{"lead"}, 70, "1 agent needs you: lead"},
		{[]string{"lead", "tester"}, 70, "2 agents need you: lead and tester"},
		{[]string{"a", "b", "c", "d", "e"}, 70, "5 agents need you: a, b, c, d and e"},
		{[]string{"alpha", "bravo", "charlie", "delta"}, 40, "4 agents need you: alpha and 3 more"},
		{[]string{"alpha-long-name", "bravo"}, 20, "2 agents need you"},
		{[]string{"reviewer-of-the-long-branch-name", "tester"}, 54, "2 agents need you: reviewer-of-the-long-br… and 1 more"},
	} {
		got := needsLine(c.names, c.width)
		if got != c.want || ansi.StringWidth(got) > c.width {
			t.Errorf("needsLine(%v, %d) = %q, want %q", c.names, c.width, got, c.want)
		}
	}
}

// Tab on Home opens the inbox, as the last line says.
func TestTabOnHomeOpensTheInbox(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	pressDrawn(e.m, "~")
	pressDrawn(e.m, "tab")
	if !e.m.inbox.Open || e.m.one.overlay == ovHome {
		t.Errorf("Tab on Home: inbox open %v, overlay %q", e.m.inbox.Open, e.m.one.overlay.name())
	}
}

// The key list names the palette word of every place Home's menu leaves out,
// on the list and on Home.
func TestKeyListNamesTheWordsOfThePlacesOffHomesMenu(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	for _, onHome := range []bool{false, true} {
		sc := oneScene(t, 160, 45)
		m := sc.m
		m.View()
		if onHome {
			pressDrawn(m, "~")
		}
		var words []string
		for _, k := range m.helpFor().Keys {
			words = append(words, k.Keys)
		}
		all := strings.Join(words, " ")
		if !strings.Contains(all, ":identities") {
			t.Errorf("on Home %v: the ? list must still name :identities: %q", onHome, all)
		}
		for _, w := range []string{":brief", ":team", ":machines"} {
			if !strings.Contains(all, w) {
				t.Errorf("on Home %v: the key list does not name %s: %q", onHome, w, all)
			}
		}
	}
}

// Both reminders show on Home: Claude Code not ready, then agents a restart
// stopped.
func TestHomeShowsBothNotes(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	setClaudeAvailable(t, false)
	sc := oneScene(t, 160, 45)
	m := sc.m
	stoppedAgent(t, m)
	m.persist()
	m.homeAtStart()
	s := screenText(m)
	if !strings.Contains(s, "Claude Code is not ready") || !strings.Contains(s, "R restores") {
		t.Errorf("Home does not show both notes:\n%s", s)
	}
}

// On a very short window the rule and the question's y/n stay, and the menu
// keeps the selected row.
func TestHomeKeepsRoomForAQuestionOnAShortWindow(t *testing.T) {
	foot := []string{"Restore 1 agent? y/n"}
	v := ui.HomeView{Needs: "nothing needs you", Foot: foot}
	for _, n := range []string{"agents", "inbox", "projects", "guide"} {
		v.Places = append(v.Places, ui.HomePlace{Name: n, Does: "x"})
	}
	for h := 2; h <= 12; h++ {
		for cur := range v.Places {
			v.Cursor = cur
			rows := ui.RenderHomePage(v, 80, h)
			if len(rows) != h {
				t.Fatalf("height %d: %d rows", h, len(rows))
			}
			s := ansi.Strip(strings.Join(rows, "\n"))
			if !strings.Contains(s, "y/n") {
				t.Errorf("height %d: the question is cut off:\n%s", h, s)
			}
			if h >= 4 && !strings.Contains(s, v.Places[cur].Name) {
				t.Errorf("height %d cursor %d: the selected place is cut off:\n%s", h, cur, s)
			}
		}
	}
}

// The keys line says where Esc goes, and names W only when something needs you.
func TestHomeHintSaysWhereEscGoesAndNamesW(t *testing.T) {
	if s := ansi.Strip(ui.HomeHint(100, "the inbox", false)); !strings.Contains(s, "Esc to the inbox") || strings.Contains(s, "W ") {
		t.Errorf("hint: %q", s)
	}
	if s := ansi.Strip(ui.HomeHint(120, "the list", true)); !strings.Contains(s, "W who needs you") || !strings.Contains(s, "Esc to the list") {
		t.Errorf("hint with needs: %q", s)
	}
}

// On a narrow window the keys line shortens its words so every key shows whole.
func TestHomeHintFitsWholeAtNarrowWidths(t *testing.T) {
	for _, width := range []int{40, 50, 60, 70, 80, 100} {
		for _, needs := range []bool{false, true} {
			s := ansi.Strip(strings.TrimRight(ui.HomeHint(width, "the list", needs), " "))
			if strings.Contains(s, "…") || ansi.StringWidth(s) > width {
				t.Errorf("width %d needs %v: the keys line is cut: %q", width, needs, s)
			}
			for _, k := range []string{"Enter", "Tab", "Esc"} {
				if !strings.Contains(s, k) {
					t.Errorf("width %d needs %v: %q is missing from %q", width, needs, k, s)
				}
			}
			if needs && !strings.Contains(s, "W") {
				t.Errorf("width %d: W is missing from %q", width, s)
			}
		}
	}
}

// Home's menu lists Identities right after Settings, and its key is the
// palette word, so Enter opens the same page as :identities.
func TestHomeMenuListsIdentitiesAfterSettings(t *testing.T) {
	idx := map[string]int{}
	for i, p := range homePlaces() {
		idx[p.name] = i
	}
	id, ok := idx["Identities"]
	if !ok || id != idx["Settings"]+1 {
		t.Fatalf("Home menu order: Identities at %d (ok %v), Settings %d", id, ok, idx["Settings"])
	}
	if p := homePlaces()[id]; p.key != ":identities" || p.does != "agent identities" {
		t.Errorf("Identities row: key %q, does %q", p.key, p.does)
	}
}

// A notice on Home (an agent put back to make room, say) is drawn whole and
// lined up with Home's menu, wrapped inside Home's width, at any window size.
func TestHomeNoticeIsWholeAndAlignedWithTheMenu(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	const short = "Put lead-2 back where it came from, so Home can take the whole window"
	long := short + ", and then some more words that make the notice too long for one row of Home, " + short
	for _, notice := range []string{short, long} {
		for _, sz := range [][2]int{{80, 24}, {120, 40}, {200, 50}} {
			sc := oneScene(t, sz[0], sz[1])
			m := sc.m
			m.homeAtStart()
			m.notice = notice
			m.View()
			rows := strings.Split(ansi.Strip(m.View()), "\n")
			screen := strings.Join(rows, "\n")
			if len(rows) != sz[1] {
				t.Fatalf("%dx%d: the screen is %d rows, want the window's height", sz[0], sz[1], len(rows))
			}
			if !strings.Contains(screen, "inbox") || !strings.Contains(screen, "Enter") {
				t.Errorf("%dx%d: the menu or the keys row is gone:\n%s", sz[0], sz[1], screen)
			}
			left, ruleEnd := -1, -1
			for _, r := range rows {
				if i := strings.Index(r, "> agents"); i >= 0 {
					left = i - 1 // the menu's mark sits one column in from Home's left edge
				}
				if i := strings.Index(r, "───"); i >= 0 {
					ruleEnd = i + len([]rune(strings.TrimSpace(r)))
				}
			}
			if left < 0 || ruleEnd < 0 {
				t.Fatalf("%dx%d: no menu or rule:\n%s", sz[0], sz[1], screen)
			}
			if !strings.Contains(screen, "Put lead-2") {
				t.Fatalf("%dx%d: the notice's first words are missing:\n%s", sz[0], sz[1], screen)
			}
			after, firstAfter := false, true
			for _, r := range rows {
				if strings.Contains(r, "───") {
					after = true
					continue
				}
				if after && firstAfter {
					firstAfter = false
					if !strings.HasPrefix(strings.TrimSpace(r), "Put") || strings.Index(r, "Put") != left {
						t.Errorf("%dx%d: the row after the rule should start with the notice's first word at column %d:\n%s", sz[0], sz[1], left, screen)
					}
				}
				if after && strings.TrimSpace(r) != "" {
					if col := len(r) - len(strings.TrimLeft(r, " ")); col != left {
						t.Errorf("%dx%d: notice row starts at column %d, Home's left edge is %d:\n%s", sz[0], sz[1], col, left, screen)
					}
					if w := ansi.StringWidth(strings.TrimRight(r, " ")); w > ruleEnd {
						t.Errorf("%dx%d: notice row runs to column %d, past Home's width %d:\n%s", sz[0], sz[1], w, ruleEnd, screen)
					}
				}
			}
			if notice == short && !strings.Contains(strings.Join(strings.Fields(screen), " "), "so Home can take the whole window") {
				t.Errorf("%dx%d: the notice is cut:\n%s", sz[0], sz[1], screen)
			}
		}
	}
}
