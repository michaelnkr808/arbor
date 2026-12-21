package settingsview

import (
	"os"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// The Summary model row cycles haiku, sonnet, off and is
// saved.
func TestSummaryModelRowCyclesAndSaves(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	if got := s.SettingValue(RowSummaryModel); got != "haiku" {
		t.Fatalf("default = %q", got)
	}
	for _, want := range []string{"sonnet", "off (your own model)", "haiku"} {
		s.cycleSummaryModel(h)
		if got := s.SettingValue(RowSummaryModel); got != want {
			t.Errorf("after a cycle: %q, want %q", got, want)
		}
	}
	s.cycleSummaryModel(h)
	s.cycleSummaryModel(h) // off
	saved, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || saved.SummaryModel != keys.SummaryModelOff {
		t.Errorf("saved = %+v %v", saved, err)
	}
	found := false
	for _, r := range tabSettingRows(TabAdvanced) {
		found = found || r == RowSummaryModel
	}
	if !found {
		t.Error("the Advanced tab does not list the Summary model row")
	}
}

// No Settings text points at API keys or the key screen any more: Arbor's own
// jobs run only on the two subscriptions.
func TestNoSettingsTextMentionsKeys(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil) // claude is missing, so ReadyNotice has text
	texts := []string{s.ReadyNotice(), backendExplanation("anthropic")}
	for _, r := range allSettingRows() {
		texts = append(texts, r.explanation(), r.keysHint(), s.SettingValue(r))
	}
	for _, r := range allSettingRows() {
		texts = append(texts, r.explanation(), r.keysHint())
	}
	for _, text := range texts {
		low := strings.ToLower(text)
		if strings.Contains(low, ":keys") || strings.Contains(low, "key screen") || strings.Contains(low, "api key") || strings.Contains(low, "keychain") {
			t.Errorf("stale hint: %q", text)
		}
	}
	if got := s.ReadyNotice(); got != "Claude Code is not ready (claude not found on PATH)" {
		t.Errorf("ready notice = %q", got)
	}
}

// onRow shows the tab that lists a row and puts its cursor on the row.
func onRow(t *testing.T, s *State, r SettingRow) {
	t.Helper()
	for _, tab := range searchTabs {
		if i := slices.Index(tabSettingRows(tab), r); i >= 0 {
			s.page.tab = tab
			*s.Cursor() = i
			return
		}
	}
	t.Fatalf("no tab lists row %d", r)
}

// typeInBox types text into the open setting text box and presses Enter.
func typeInBox(s *State, h Host, text string) {
	s.page.input.SetValue(text)
	s.handleSettingEdit(h, tea.KeyMsg{Type: tea.KeyEnter})
}

func TestAgentModelRowCyclesAndSaves(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	if got := s.SettingValue(RowAgentModel); got != "sonnet" {
		t.Fatalf("default = %q", got)
	}
	for _, want := range []string{"opus", "fable", "haiku", "default"} {
		s.cycleAgentModel(h)
		if got := s.SettingValue(RowAgentModel); got != want {
			t.Errorf("after a cycle: %q, want %q", got, want)
		}
	}
	// the stop after "default" is "other…": it opens a text box, saves nothing yet
	onRow(t, s, RowAgentModel)
	s.cycleAgentModel(h)
	if !s.Editing() || s.SettingValue(RowAgentModel) != "default" {
		t.Fatalf("other… did not open the box (editing %v, value %q)", s.Editing(), s.SettingValue(RowAgentModel))
	}
	for _, bad := range []string{"", "two words", "a;b", "-x", "$(y)"} {
		typeInBox(s, h, bad)
		if !s.Editing() || s.SettingValue(RowAgentModel) != "default" {
			t.Errorf("%q was accepted", bad)
		}
	}
	typeInBox(s, h, "  claude-opus-4-1 ")
	if s.Editing() || s.SettingValue(RowAgentModel) != "claude-opus-4-1" {
		t.Fatalf("editing %v, value %q", s.Editing(), s.SettingValue(RowAgentModel))
	}
	saved, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || saved.NewAgentModel() != "claude-opus-4-1" {
		t.Errorf("saved = %+v %v", saved, err)
	}
	// from a typed name the cycle goes back to the first choice
	s.cycleAgentModel(h)
	if got := s.SettingValue(RowAgentModel); got != "sonnet" {
		t.Errorf("after a typed name: %q", got)
	}
}

func TestEscInTheOtherModelBoxMovesOnInsteadOfStickingAtDefault(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	onRow(t, s, RowAgentModel)
	s.Settings.AgentModel = keys.AgentModelDefault
	s.cycleAgentModel(h) // other…
	s.handleSettingEdit(h, tea.KeyMsg{Type: tea.KeyEsc})
	if s.Editing() || s.SettingValue(RowAgentModel) != "default" {
		t.Fatalf("Esc: editing %v, value %q", s.Editing(), s.SettingValue(RowAgentModel))
	}
	s.cycleAgentModel(h)
	if got := s.SettingValue(RowAgentModel); got != "sonnet" || s.Editing() {
		t.Errorf("the next press: value %q, editing %v", got, s.Editing())
	}
}

func TestAgentEffortRowCyclesSavesAndOldFilesLoad(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	if !slices.Contains(tabSettingRows(TabAgents), RowAgentEffort) {
		t.Fatal("the Agents tab does not list the Agent effort row")
	}
	if got := s.SettingValue(RowAgentEffort); got != "none" {
		t.Fatalf("default = %q", got)
	}
	for _, want := range []string{"low", "medium", "high", "xhigh", "max", "none"} {
		s.cycleAgentEffort(h)
		if got := s.SettingValue(RowAgentEffort); got != want {
			t.Errorf("after a cycle: %q, want %q", got, want)
		}
	}
	s.cycleAgentEffort(h)
	saved, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || saved.AgentEffort != "low" || saved.NewAgentEffort() != "low" {
		t.Errorf("saved = %+v %v", saved, err)
	}
	// a file from before the setting existed loads with none
	if err := os.WriteFile(s.SettingsPath, []byte(`{"provider":"claudecode","models":{},"agent_model":"opus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	old, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || old.AgentEffort != "" || old.NewAgentEffort() != "" || old.NewAgentModel() != "opus" {
		t.Errorf("an old file: %+v %v", old, err)
	}
}
