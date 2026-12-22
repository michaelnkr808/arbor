package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func pinScene(t *testing.T) (*Model, string) {
	t.Helper()
	m := oneSceneKeys(t, 160, 45).m
	path := filepath.Join(t.TempDir(), "settings.json")
	m.keys = newKeySetup(&settingsview.State{Settings: keys.DefaultSettings(), SettingsPath: path})
	withUsage(m)
	m.keys.Settings.UsagePins = nil
	return m, path
}

func topBorder(m *Model) string { return strings.Split(oneScreenText(m), "\n")[0] }

func TestUsageTopBorderShowsNothingUntilPinned(t *testing.T) {
	m, _ := pinScene(t)
	if forms, _ := m.oneUsageFigure(); forms != nil {
		t.Errorf("figures with nothing pinned: %q", forms)
	}
	if top := topBorder(m); strings.Contains(top, "%") || strings.Contains(top, "Claude") || strings.Contains(top, "Codex") {
		t.Errorf("a usage counter at the top by default: %q", top)
	}
}

func TestUsagePagePKeyPinsTheProgramUnderTheCursorAndSavesIt(t *testing.T) {
	m, path := pinScene(t)
	colon(m, "usage")
	press(m, "j")
	press(m, "p")
	if !slices.Equal(m.keys.Settings.UsagePins, []string{programs.IDCodex}) {
		t.Fatalf("pins after j p: %q (notice %q)", m.keys.Settings.UsagePins, m.notice)
	}
	if !strings.Contains(m.notice, "Pinned Codex") {
		t.Errorf("notice %q", m.notice)
	}
	loaded, err := keys.LoadSettings(path)
	if err != nil || !slices.Equal(loaded.UsagePins, []string{programs.IDCodex}) {
		t.Errorf("the pin was not saved: %q, %v", loaded.UsagePins, err)
	}
	if m.one.overlay != ovUsage {
		t.Error("p closed the usage page")
	}
	if text := oneScreenText(m); !strings.Contains(text, "pinned") {
		t.Errorf("the page does not mark the pinned program:\n%s", text)
	}
	press(m, "esc")
	top := topBorder(m)
	if !strings.Contains(top, "Codex") || strings.Contains(top, "Claude") {
		t.Errorf("only Codex is pinned, the border says %q", top)
	}
	colon(m, "usage")
	press(m, "p")
	if len(m.keys.Settings.UsagePins) != 0 {
		t.Errorf("p again did not unpin: %q", m.keys.Settings.UsagePins)
	}
}

func TestUsagePinsShowInTheProgramsTableOrder(t *testing.T) {
	m, _ := pinScene(t)
	colon(m, "usage pin codex")
	colon(m, "usage pin Claude Code")
	forms, _ := m.oneUsageFigure()
	if len(forms) == 0 || forms[0] != "Claude wk 42% used, just now · Codex 5h 3% used" {
		t.Errorf("forms = %q", forms)
	}
	colon(m, "usage unpin claudecode")
	if forms, _ := m.oneUsageFigure(); len(forms) == 0 || forms[0] != "Codex 5h 3% used" {
		t.Errorf("after unpin: %q", forms)
	}
}

func TestUsagePinWithNothingToShowIsAQuietPlaceholder(t *testing.T) {
	m, _ := pinScene(t)
	colon(m, "usage pin opencode")
	colon(m, "usage pin antigravity")
	forms, warn := m.oneUsageFigure()
	if len(forms) == 0 || forms[0] != "OpenCode – · Antigravity –" || warn {
		t.Errorf("forms = %q warn %v", forms, warn)
	}
	m.usage = nil
	m.codexUse.Limits = nil
	colon(m, "usage pin codex")
	if forms, _ := m.oneUsageFigure(); len(forms) == 0 || forms[0] != "Codex – · OpenCode – · Antigravity –" {
		t.Errorf("a pinned program with no figure: %q", forms)
	}
	if strings.Contains(strings.ToLower(m.notice), "error") || strings.Contains(m.notice, "not") {
		t.Errorf("a notice for a missing figure: %q", m.notice)
	}
}

func TestUsagePinOfAProgramWithoutWindowsAddsUpItsAgents(t *testing.T) {
	m, _ := pinScene(t)
	oc := programs.ByID(programs.IDOpenCode)
	in := m.agents.Inner()
	in.Tokens = map[string]tokens.Figure{
		oc.RowKey("a"):           {Tokens: 1, Spent: tokens.Spent{In: 9000, Out: 500}},
		oc.RowKey("b"):           {Tokens: 1, Spent: tokens.Spent{In: 2000, Out: 500, CacheRead: 70000}},
		programs.ClaudeKey("cc"): {Tokens: 5000},
	}
	colon(m, "usage pin opencode")
	forms, _ := m.oneUsageFigure()
	if len(forms) != 5 || forms[0] != "OpenCode 12k tokens" || forms[4] != "O 12k tok" {
		t.Errorf("forms = %q", forms)
	}
	colon(m, "usage")
	if text := oneScreenText(m); !strings.Contains(text, "2 agents on the list now used") || !strings.Contains(text, "12k tokens") {
		t.Errorf("the usage page lacks the OpenCode total:\n%s", text)
	}
}

func TestUsagePinRefusesAProgramWithoutAUsageReader(t *testing.T) {
	m, path := pinScene(t)
	for _, word := range []string{"usage pin nonsense", "usage pin muse", "usage pin"} {
		colon(m, word)
		if !strings.Contains(m.notice, "opencode") || len(m.keys.Settings.UsagePins) != 0 {
			t.Errorf(":%s: notice %q, pins %q", word, m.notice, m.keys.Settings.UsagePins)
		}
	}
	if loaded, err := keys.LoadSettings(path); err == nil && len(loaded.UsagePins) != 0 {
		t.Errorf("pins saved: %q", loaded.UsagePins)
	}
}

func TestUsagePageListsEveryProgramWithAUsageRule(t *testing.T) {
	m, _ := pinScene(t)
	colon(m, "usage")
	text := oneScreenText(m)
	for _, k := range programs.All() {
		if !k.Known() {
			continue
		}
		has := strings.Contains(text, k.Name)
		if k.Allows(programs.Usage) != has {
			t.Errorf("%s: usage rule %v, on the page %v", k.Name, k.Allows(programs.Usage), has)
		}
	}
	if !strings.Contains(text, "p pin or unpin") {
		t.Errorf("the page's keys do not name p:\n%s", text)
	}
	press(m, "?")
	if help := oneScreenText(m); !strings.Contains(help, "pin or unpin the program under the cursor") {
		t.Errorf("? on the usage page does not list p:\n%s", help)
	}
}

func TestUsagePageHintsHowToPinWhileNothingIsPinned(t *testing.T) {
	m, _ := pinScene(t)
	colon(m, "usage")
	if text := oneScreenText(m); !strings.Contains(text, "Nothing is pinned") || !strings.Contains(text, ":usage pin NAME") {
		t.Errorf("no pin hint with nothing pinned:\n%s", text)
	}
	press(m, "p")
	if text := oneScreenText(m); strings.Contains(text, "Nothing is pinned") {
		t.Errorf("the pin hint stays after a pin:\n%s", text)
	}
}

func TestUsageTokenCountersAlwaysSayTokensAndTheShortestFormNamesEachProgram(t *testing.T) {
	m, _ := pinScene(t)
	oc := programs.ByID(programs.IDOpenCode)
	m.agents.Inner().Tokens = map[string]tokens.Figure{oc.RowKey("a"): {Tokens: 1, Spent: tokens.Spent{In: 14000, Out: 500, Reasoning: 500}}}
	for _, word := range []string{"claudecode", "codex", "opencode", "antigravity"} {
		colon(m, "usage pin "+word)
	}
	forms, _ := m.oneUsageFigure()
	if len(forms) != 5 {
		t.Fatalf("forms = %q", forms)
	}
	for i, f := range forms {
		if !strings.Contains(f, "15k tok") {
			t.Errorf("form %d has no unit on the token figure: %q", i, f)
		}
	}
	if forms[4] != "C 42% · X 3% · O 15k tok · A –" {
		t.Errorf("shortest form = %q", forms[4])
	}
}

func TestUsagePageTokenBreakdownAddsUpToTheTotal(t *testing.T) {
	m, _ := pinScene(t)
	ag := programs.ByID(programs.IDAntigravity)
	m.agents.Inner().Tokens = map[string]tokens.Figure{ag.RowKey("a"): {Tokens: 1, Spent: tokens.Spent{In: 12000, Out: 500, Reasoning: 2500, CacheRead: 9000}}}
	colon(m, "usage pin antigravity")
	if forms, _ := m.oneUsageFigure(); len(forms) == 0 || forms[0] != "Antigravity 15k tokens" {
		t.Errorf("forms = %q", forms)
	}
	colon(m, "usage")
	text := oneScreenText(m)
	for _, want := range []string{"1 agent on the list now used 15k tokens", "12k in · 500 out · 3k reasoning", "agents on the list now"} {
		if !strings.Contains(text, want) {
			t.Errorf("the page lacks %q:\n%s", want, text)
		}
	}
}
