package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The overlays of the one screen. Settings, Identities, the projects and the
// usage details each open from ":" and close with Esc.

// oneSceneKeys is the key scene with the Settings page there
// (the setting file is a temp file, the layout setting is on, so the Layout row
// agrees with the screen).
func oneSceneKeys(t *testing.T, w, h int) *keyScene {
	t.Helper()
	sc := newKeyScene(t)
	settings := keys.DefaultSettings()
	sc.m.openSettings(settings, filepath.Join(t.TempDir(), "settings.json"))
	autoClock(sc.m)
	sc.m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	sc.m.showViewRaw(common.ViewAgents)
	if !sc.m.oneShowing() {
		t.Fatal("the one screen is not showing")
	}
	return sc
}

// colon runs a ":" command by typing it, then draws once (a panel's keys count
// only after it has been drawn).
func colon(m *Model, word string) {
	if word == "settings" { // the , key is the one way
		openSettings(m)
		return
	}
	command(m, word)
	m.View()
}

// `,` still opens Settings, and the numbered views are gone from every
// overlay's key list.
func TestOneScreenCommaOpensSettingsAndHelpHasNoDigits(t *testing.T) {
	m := oneSceneKeys(t, 120, 30).m
	press(m, ",")
	m.View()
	if m.one.overlay != ovSettings {
		t.Fatalf(", did not open Settings (notice %q)", m.notice)
	}
	press(m, "esc")
	if m.one.overlay != ovNone {
		t.Fatal("Esc did not close Settings")
	}
	for _, word := range []string{"usage"} {
		colon(m, word)
		press(m, "?")
		help := oneScreenText(m)
		if !strings.Contains(help, "Esc") || !strings.Contains(help, "close this panel") {
			t.Errorf(":%s then ? does not say Esc closes it:\n%s", word, help)
		}
		if strings.Contains(help, "1-5") {
			t.Errorf(":%s then ? lists the numbered views:\n%s", word, help)
		}
		press(m, "esc") // the list
		press(m, "esc") // the panel
		if m.one.overlay != ovNone {
			t.Fatalf(":%s did not close (overlay %d)", word, m.one.overlay)
		}
	}
}

// ---- the keys inside an overlay come from the key table ----

// A key waits for the overlay to be drawn: a key that comes before the panel
// was drawn does nothing.
func TestOneScreenOverlayHoldsKeysUntilDrawn(t *testing.T) {
	m := oneSceneKeys(t, 120, 30).m
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(",")}) // opened, not drawn yet
	for m.keys.Tab() != settingsview.TabTheme {
		m.keys.MoveTab(m.settingsHost(), 1)
	}
	*m.keys.Cursor() = rowHere(m, settingsview.RowVim)
	vim := m.keys.Settings.Vim
	press(m, " ") // before the panel is drawn: dropped
	if m.keys.Settings.Vim != vim {
		t.Fatal("space changed the Vim row before the Settings panel was drawn")
	}
	m.View()
	press(m, " ")
	if m.keys.Settings.Vim == vim {
		t.Errorf("space did nothing after the panel was drawn (notice %q)", m.notice)
	}
}

// With the one screen on the digits do nothing, in an overlay too.
func TestOneScreenDigitsDoNothingInAnOverlay(t *testing.T) {
	m := oneSceneKeys(t, 120, 30).m
	colon(m, "settings")
	for _, key := range []string{"1", "2", "4", "5"} {
		press(m, key)
		if m.view != common.ViewSettings || m.one.overlay != ovSettings {
			t.Errorf("%s moved away from the Settings panel (view %v)", key, m.view)
		}
	}
}

// ---- Settings, Identities ----

func TestOneScreenSettingsOverlayKeysWork(t *testing.T) {
	m := oneSceneKeys(t, 120, 30).m
	colon(m, "settings")
	for _, key := range []string{"]", "[", "j", "k", "tab"} {
		if !pressChanges(m, key) {
			t.Errorf("%s does nothing in the Settings panel", key)
		}
	}
	// ] [ move the tabs to Theme; the Vim row changes with space.
	m.keys.MoveTab(m.settingsHost(), 0)
	for m.keys.Tab() != settingsview.TabTheme {
		press(m, "]")
	}
	vim := m.keys.Settings.Vim
	onRow(m, settingsview.RowVim)
	press(m, " ")
	if m.keys.Settings.Vim == vim {
		t.Error("space did not change the Vim row in the Settings panel")
	}
	press(m, "enter")
	if m.keys.Settings.Vim != vim {
		t.Error("enter did not change the Vim row back")
	}
	press(m, "esc")
	if m.one.overlay != ovNone {
		t.Error("Esc did not close Settings")
	}
}

// ---- usage ----

// withUsage gives the scene a Claude week at 42% (and a 5-hour window at 12%) and
// a Codex 5-hour window at 3%.
func withUsage(m *Model) {
	far := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	seen := time.Unix(1_700_000_000, 0)
	m.usage = map[string]llm.UsageWindow{
		"five_hour": {Key: "five_hour", Label: "5 hours", Used: 0.12, ResetsAt: far, SeenAt: seen},
		"seven_day": {Key: "seven_day", Label: "week", Used: 0.42, ResetsAt: far, SeenAt: seen},
	}
	m.codexUse.Limits = &codexcli.Limits{
		Primary:   &codexcli.Window{UsedPercent: 3, Minutes: 300, ResetsAt: far},
		Secondary: &codexcli.Window{UsedPercent: 1, Minutes: 10080, ResetsAt: far},
	}
	m.keys.Settings.UsagePins = []string{"claudecode", "codex"}
}

// The usage figure sits at the right end of the list's top border, in the longest
// form that fits, and is saved as a golden screen.
func TestOneScreenUsageFigureInTheBorder(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		w, h := size[0], size[1]
		sc := oneScene(t, w, h)
		withUsage(sc.m)
		screen := oneScreenText(sc.m)
		top := strings.Split(screen, "\n")[0]
		want := "Claude 42%, just now · Codex 3%" // the longest form does not fit beside "arbor · inbox 1"
		if w < 120 {
			// The forms that say "used" do not fit a 30 column list, and the
			// inbox count beside the title is kept before the longer forms.
			want = "42% · 3%"
		}
		if !strings.Contains(top, want) {
			t.Errorf("%dx%d: the top border has no %q: %q", w, h, want, top)
		}
		if !strings.Contains(top, "inbox 1") {
			t.Errorf("%dx%d: the figure pushed the inbox count out: %q", w, h, top)
		}
		if !strings.HasPrefix(top, "╭") || !strings.Contains(top, "─╮") {
			t.Errorf("%dx%d: the figure broke the border: %q", w, h, top)
		}
		if ansi.StringWidth(strings.Split(top, "╮")[0]) > w {
			t.Errorf("%dx%d: the border is too wide: %q", w, h, top)
		}
		checkOneGolden(t, fmt.Sprintf("usage_%dx%d", w, h), strings.ReplaceAll(screen, sc.a.Name, "proj-NNN"))
	}
}

// With no figure the border is as it was, and a window that has reset is not
// shown. Drawing reads memory only.
func TestOneScreenUsageFigureLeavesOutWhatIsNotKnown(t *testing.T) {
	sc := oneScene(t, 160, 45)
	if top := strings.Split(oneScreenText(sc.m), "\n")[0]; strings.Contains(top, "%") {
		t.Errorf("a figure with nothing known: %q", top)
	}
	withUsage(sc.m)
	for k, w := range sc.m.usage {
		w.ResetsAt = time.Unix(1_600_000_000, 0) // long ago: rolled over
		sc.m.usage[k] = w
	}
	top := strings.Split(oneScreenText(sc.m), "\n")[0]
	if strings.Contains(top, "42%") || !strings.Contains(top, "Claude –") || !strings.Contains(top, "Codex 5h 3% used") {
		t.Errorf("a rolled-over Claude window is shown, or Codex is not: %q", top)
	}
}

// :usage shows the details and :usage refresh asks for a fresh figure.
func TestOneScreenUsageDetails(t *testing.T) {
	m := oneSceneKeys(t, 120, 30).m
	withUsage(m)
	colon(m, "usage")
	text := oneScreenText(m)
	for _, want := range []string{"Claude Code", "week", "42% used", "12% used", "5 hours", "Codex", "5h", "3% used", "1% used", "usage refresh"} {
		if !strings.Contains(text, want) {
			t.Errorf("the usage panel lacks %q:\n%s", want, text)
		}
	}
	press(m, "j") // nothing in this panel acts on the list behind it
	if m.one.overlay != ovUsage {
		t.Error("a key closed the usage panel")
	}
	press(m, "esc")
	if m.one.overlay != ovNone {
		t.Error("Esc did not close the usage panel")
	}
}

// ---- the palette ----

// Arbor's worker role is "Crew worker" and still found as
// "worker"; Claude Code's agents sit under their own heading.
func TestOneScreenIdentitiesAreCleanedUp(t *testing.T) {
	sc := oneSceneKeys(t, 120, 40)
	m := sc.m
	lead := filepath.Join(sc.userHome, ".claude", "lead-prompt.md")
	if err := os.MkdirAll(filepath.Dir(lead), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lead, []byte("Be a lead.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.ws.WriteRoleExamples(lead); err != nil {
		t.Fatal(err)
	}
	agents := filepath.Join(sc.userHome, ".claude", "agents")
	if err := os.MkdirAll(agents, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agents, "worker.md"), []byte("---\nname: worker\ndescription: Does one task\n---\nGo.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	colon(m, "identities")
	text := oneScreenText(m)
	for _, want := range []string{"Crew worker", "From Claude Code (read-only)", "Background jobs"} {
		if !strings.Contains(text, want) {
			t.Errorf("the Identities panel lacks %q:\n%s", want, text)
		}
	}
	if strings.Index(text, "From Claude Code (read-only)") < strings.Index(text, "Crew worker") {
		t.Errorf("the heading is not above the Claude Code agents:\n%s", text)
	}
	roles, _, err := sc.ws.LoadRoles()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"worker", "Crew worker"} {
		if _, ok := workspace.FindRole(roles, name); !ok {
			t.Errorf("the role is not found as %q", name)
		}
	}
}

// The panels opened from ":" are drawn like the one screen: no reverse video
// (the old cursors and tabs), at both sizes.
func TestOneScreenOverlaysUseNoReverseVideo(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	reverse := regexp.MustCompile(`\x1b\[(?:[0-9]+;)*7(?:;[0-9]+)*m`)
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		for _, word := range []string{"settings", "identities", "usage"} {
			sc := oneSceneKeys(t, size[0], size[1])
			colon(sc.m, word)
			if got := sc.m.View(); reverse.MatchString(got) {
				t.Errorf("%dx%d :%s uses reverse video: %q", size[0], size[1], word, reverse.FindString(got))
			}
		}
	}
}

// The overlays and what each is for: the word, a text its screen has, and the
// state that says it is open.
var overlayCases = []struct {
	word   string
	marker string
	open   func(m *Model) bool
}{
	{"settings", "Permissions: ", func(m *Model) bool { return m.one.overlay == ovSettings && m.view == common.ViewSettings }},
	{"identities", "Identities", func(m *Model) bool {
		return m.one.overlay == ovIdentities && m.keys.Tab() == settingsview.TabRoles
	}},
	{"usage", "How much of each usage window", func(m *Model) bool { return m.one.overlay == ovUsage }},
	{"brief", "There is no brief file yet", func(m *Model) bool { return m.one.overlay == ovBrief }},
	{"team", "Arbor keeps this file", func(m *Model) bool { return m.one.overlay == ovTeam }},
	{"project", "", func(m *Model) bool { return m.switcherOpen() }},
}

// Every overlay is reachable from ":" and closes with Esc, at both sizes.
func TestOneScreenEveryOverlayOpensFromTheColonAndClosesWithEsc(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		for _, c := range overlayCases {
			sc := oneSceneKeys(t, size[0], size[1])
			m := sc.m
			colon(m, c.word)
			if !c.open(m) {
				t.Errorf("%dx%d :%s did not open it (notice %q, overlay %d, view %v)", size[0], size[1], c.word, m.notice, m.one.overlay, m.view)
				continue
			}
			screen := oneScreenText(m)
			if c.marker != "" && !strings.Contains(screen, c.marker) {
				t.Errorf("%dx%d :%s: the screen has no %q:\n%s", size[0], size[1], c.word, c.marker, screen)
			}
			if lines := strings.Split(screen, "\n"); len(lines) != size[1] {
				t.Errorf("%dx%d :%s: the screen is %d rows", size[0], size[1], c.word, len(lines))
			}
			for i, l := range strings.Split(screen, "\n") {
				if ansi.StringWidth(l) > size[0] {
					t.Errorf("%dx%d :%s: row %d is %d wide", size[0], size[1], c.word, i, ansi.StringWidth(l))
				}
			}
			press(m, "esc")
			if m.one.overlay != ovNone || m.switcherOpen() || m.view != common.ViewAgents {
				t.Errorf("%dx%d :%s: Esc did not close it (overlay %d, view %v)", size[0], size[1], c.word, m.one.overlay, m.view)
			}
			if !m.oneShowing() || !strings.Contains(oneScreenText(m), "needs you") {
				t.Errorf("%dx%d :%s: the list is not back after Esc:\n%s", size[0], size[1], c.word, oneScreenText(m))
			}
		}
	}
}

// Every form that is not the short fallback says "used" for both products.
func TestOneUsageFigureFormsSayUsed(t *testing.T) {
	m := oneScene(t, 160, 45).m
	withUsage(m)
	forms, _ := m.oneUsageFigure()
	if len(forms) != 5 {
		t.Fatalf("forms = %q", forms)
	}
	for _, f := range forms[:2] {
		if strings.Count(f, "used") != 2 || !strings.Contains(f, "Claude") || !strings.Contains(f, "Codex") {
			t.Errorf("a long form without \"used\" for both: %q", f)
		}
	}
	if forms[0] != "Claude wk 42% used, just now · Codex 5h 3% used" || forms[4] != "42% · 3%" {
		t.Errorf("forms = %q", forms)
	}
}

// The narrowest list the tests use (80 columns) still shows a figure.
func TestOneUsageFigureAtNarrowestList(t *testing.T) {
	sc := oneScene(t, 80, 24)
	withUsage(sc.m)
	top := strings.Split(oneScreenText(sc.m), "\n")[0]
	if !strings.Contains(top, "42%") || !strings.Contains(top, "3%") {
		t.Errorf("no figure at 80 columns: %q", top)
	}
}

// The Codex lines of :usage show how old the figure is, from a fixed clock, and
// no age when the read time is unknown.
func TestOneUsageDetailsCodexAge(t *testing.T) {
	read := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	m := oneSceneKeys(t, 120, 30).m
	withUsage(m)
	m.one.now = func() time.Time { return read.Add(12 * time.Minute) }
	m.codexUse.ReadAt = read
	if got := m.oneUsageDetails(80); !strings.Contains(got, "read 12 minutes ago") {
		t.Errorf("no age:\n%s", got)
	}
	m.codexUse.ReadAt = time.Time{}
	if got := m.oneUsageDetails(80); strings.Contains(got, "read ") {
		t.Errorf("an age without a read time:\n%s", got)
	}
}

// , opens Settings from inside every other overlay too: it closes the
// overlay first (the way the old :settings word did). The Identities panel is the
// Settings page itself, where : never worked either, so it is not here.
func TestOneScreenCommaOpensSettingsFromEveryOverlay(t *testing.T) {
	for _, word := range []string{"usage", "brief", "team", "sweep", "autopilot"} {
		sc := oneSceneKeys(t, 120, 30)
		m := sc.m
		colon(m, word)
		if !m.oneOverlayOpen() || m.one.overlay == ovSettings {
			t.Fatalf(":%s did not open an overlay (notice %q)", word, m.notice)
		}
		before := m.one.overlay
		press(m, ",")
		m.View()
		if m.one.overlay != ovSettings || m.view != common.ViewSettings {
			t.Errorf(", inside :%s (overlay %d) did not open Settings (overlay now %d, view %v, notice %q)", word, before, m.one.overlay, m.view, m.notice)
		}
	}
}
