package app

import (
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// These tests use the fake claude script and a temporary Arbor home (see
// newHomeEnv). Nothing touches the real settings file or a model.

// testSettings is keys.DefaultSettings() with edits applied. Use it instead of
// a keys.Settings literal, which would start with vim off and no poll or lead
// prompt file.
func testSettings(edit func(*keys.Settings)) keys.Settings {
	s := keys.DefaultSettings()
	if edit != nil {
		edit(&s)
	}
	return s
}

// settingsEnv is a Home environment already showing the Settings page, with
// claude on the pretend PATH and the default settings (so the subscription).
func settingsEnv(t *testing.T) *homeEnv {
	t.Helper()
	e := newHomeEnv(t, true, keys.DefaultSettings())
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	goView(e.m, common.ViewAgents)
	openSettings(e.m)
	if e.m.view != common.ViewSettings {
		t.Fatalf("view = %v, want Settings", e.m.view)
	}
	return e
}

// curRow is the settings.json row under the cursor.
func curRow(m *Model) settingsview.SettingRow {
	r, _ := m.keys.Row()
	return r
}

// onRow switches to the tab that has the row and moves the cursor to it with
// j and k.
func onRow(m *Model, r settingsview.SettingRow) {
	want := rowHere(m, r)
	for i := 0; want < 0 && i < int(settingsview.TabCount); i++ {
		press(m, "]")
		want = rowHere(m, r)
	}
	for *m.keys.Cursor() < want {
		press(m, "j")
	}
	for *m.keys.Cursor() > want {
		press(m, "k")
	}
}

func rowHere(m *Model, r settingsview.SettingRow) int {
	cursor := m.keys.Cursor()
	was := *cursor
	defer func() { *cursor = was }()
	for i := range m.keys.RowCount() {
		*cursor = i
		if got, ok := m.keys.Row(); ok && got == r {
			return i
		}
	}
	return -1
}

// savedSettings reads settings.json back from disk.
func savedSettings(t *testing.T, e *homeEnv) keys.Settings {
	t.Helper()
	s, err := keys.LoadSettings(e.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// backspaces presses Backspace n times, to empty a text box that starts with
// the current value.
func backspaces(m *Model, n int) {
	for i := 0; i < n; i++ {
		send(m, tea.KeyMsg{Type: tea.KeyBackspace})
	}
}

// typeLine types text into the open text box and presses enter.
func typeLine(m *Model, text string) {
	for _, r := range text {
		press(m, string(r))
	}
	press(m, "enter")
}

// ---- the numbering ----

func TestZeroIsNoLongerAViewKey(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	goView(e.m, common.ViewSettings)
	press(e.m, "0")
	if e.m.view != common.ViewSettings {
		t.Errorf("0 changed the view to %v", e.m.view)
	}
}

// ---- opening and leaving the page ----

// ---- moving ----

// ---- vim mode ----

func TestVimDefaultsOnAndSpaceTogglesAndSaves(t *testing.T) {
	e := settingsEnv(t)
	if !e.m.Vim() {
		t.Fatal("vim should default to on")
	}
	onRow(e.m, settingsview.RowVim)
	press(e.m, " ")
	if e.m.Vim() || savedSettings(t, e).Vim {
		t.Errorf("vim still on after space (model %v)", e.m.Vim())
	}
	if e.m.notice != "Saved" {
		t.Errorf("notice = %q", e.m.notice)
	}
	press(e.m, " ")
	if !e.m.Vim() || !savedSettings(t, e).Vim {
		t.Error("second space should turn vim back on")
	}
}

func TestVimIsOnWithoutSettings(t *testing.T) {
	if !newTestModel(t).Vim() {
		t.Error("with no settings vim should be on")
	}
}

// ---- the poll interval ----

func TestSpaceCyclesThePollInterval(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowPoll)
	for _, want := range []int{5, 10, 2, 3} {
		press(e.m, " ")
		if got := savedSettings(t, e).PollSeconds; got != want {
			t.Errorf("poll = %d, want %d", got, want)
		}
	}
}

func TestPollIntervalTakesEffectInTheNextTick(t *testing.T) {
	e := settingsEnv(t)
	e.m.agents.Inner().PollEvery = 0 // the test env shortens it; use the setting
	if got := e.m.agents.PollDelay(); got != 3*time.Second {
		t.Errorf("default delay = %v", got)
	}
	onRow(e.m, settingsview.RowPoll)
	press(e.m, " ") // 3 -> 5
	if got := e.m.agents.PollDelay(); got != 5*time.Second {
		t.Errorf("delay after the change = %v, want 5s", got)
	}
	e.m.agents.Inner().PollEvery = time.Millisecond
	if got := e.m.agents.PollDelay(); got != time.Millisecond {
		t.Errorf("the test override should win, got %v", got)
	}
}

func TestPollDelayWithoutSettingsIsTheDefault(t *testing.T) {
	m := newTestModel(t)
	if got := m.agents.PollDelay(); got != agentsview.PollInterval {
		t.Errorf("delay = %v", got)
	}
}

// ---- effort ----

func TestEffortCyclesOnClaudeCodeAndIsSaved(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowEffort)
	for _, want := range []string{"low", "medium", "high", "xhigh", "max", ""} {
		press(e.m, " ")
		if got := savedSettings(t, e).Effort(keys.ClaudeCode); got != want {
			t.Errorf("effort = %q, want %q", got, want)
		}
	}
}

func TestEffortBelongsToTheSelectedSubscription(t *testing.T) {
	e := settingsEnv(t)
	e.m.keys.Settings.Provider = keys.Codex
	onRow(e.m, settingsview.RowEffort)
	press(e.m, " ")
	s := savedSettings(t, e)
	if s.Effort(keys.Codex) != "low" || s.Effort(keys.ClaudeCode) != "" {
		t.Errorf("efforts = %v", s.Efforts)
	}
}

// ---- the provider ----

func TestProviderRowAndSSwitchLikeHome(t *testing.T) {
	e := settingsEnv(t)
	e.m.keys.HandleCodexStatus(settingsview.CodexStatusMsg{Why: "not logged in"})
	onRow(e.m, settingsview.RowProvider)
	press(e.m, "enter") // on the Provider row, but Codex is not ready
	if !strings.Contains(e.m.notice, "Codex is not ready (not logged in)") || e.m.keys.Settings.Provider != keys.ClaudeCode {
		t.Errorf("refusal wrong: notice %q, provider %s", e.m.notice, e.m.keys.Settings.Provider)
	}
	e.m.keys.HandleCodexStatus(settingsview.CodexStatusMsg{Why: ""})
	press(e.m, "enter")
	if s := savedSettings(t, e); s.Provider != keys.Codex {
		t.Errorf("after enter: provider %s", s.Provider)
	}
	press(e.m, "s") // and back with s, from any row
	if got := savedSettings(t, e).Provider; got != keys.ClaudeCode {
		t.Errorf("after s: provider %s", got)
	}
	onRow(e.m, settingsview.RowVim)
	press(e.m, "s")
	if got := savedSettings(t, e).Provider; got != keys.Codex {
		t.Errorf("s on another row: provider %s", got)
	}
}

func TestSpaceOnTheProviderRowDoesNotSwitch(t *testing.T) {
	e := settingsEnv(t)
	e.m.keys.HandleCodexStatus(settingsview.CodexStatusMsg{Why: ""})
	onRow(e.m, settingsview.RowProvider)
	press(e.m, " ")
	if e.m.keys.Settings.Provider != keys.ClaudeCode {
		t.Error("space switched the provider")
	}
}

// ---- the model ----

func TestModelIsEditedForTheSelectedProviderAndSaved(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowModel)
	press(e.m, "enter")
	if !e.m.keys.Editing() {
		t.Fatal("enter should open the text box")
	}
	// The box starts with the current model; clear it and type a new one.
	backspaces(e.m, 40)
	typeLine(e.m, "opus")
	if e.m.keys.Editing() {
		t.Fatal("the box should close after a good model")
	}
	s := savedSettings(t, e)
	if s.Models[keys.ClaudeCode] != "opus" || s.Model(keys.Codex) != keys.DefaultModel(keys.Codex) {
		t.Errorf("models = %v", s.Models)
	}
}

func TestModelWithSpacesIsRefusedAndTheBoxStaysOpen(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowModel)
	press(e.m, "enter")
	typeLine(e.m, " two words")
	if !e.m.keys.Editing() || !strings.Contains(e.m.notice, "letters, digits, dots and dashes") {
		t.Errorf("editing %v, notice %q", e.m.keys.Editing(), e.m.notice)
	}
	if _, err := os.Stat(e.settingsPath); err == nil {
		t.Error("a refused model was saved")
	}
}

func TestEmptyModelGoesBackToTheDefault(t *testing.T) {
	e := settingsEnv(t)
	e.m.keys.Settings.Models[keys.ClaudeCode] = "opus"
	onRow(e.m, settingsview.RowModel)
	press(e.m, "enter")
	backspaces(e.m, 40)
	press(e.m, "enter")
	if got := savedSettings(t, e).Model(keys.ClaudeCode); got != keys.DefaultModel(keys.ClaudeCode) {
		t.Errorf("model = %q, want the default", got)
	}
}

func TestEscCancelsAnEditWithoutSaving(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowEditor)
	pressAll(e.m, "enter", "n", "a", "n", "o", "esc")
	if e.m.keys.Editing() || e.m.keys.Settings.Editor != "" {
		t.Errorf("editing %v, editor %q", e.m.keys.Editing(), e.m.keys.Settings.Editor)
	}
	if _, err := os.Stat(e.settingsPath); err == nil {
		t.Error("a cancelled edit wrote the file")
	}
}

func TestTypingInTheBoxNeverReachesTheViewKeys(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowEditor)
	press(e.m, "enter")
	pressAll(e.m, "h", "1", "5", "q", "o", ",", "s", "j")
	if e.m.view != common.ViewSettings || e.m.switcherOpen() || !e.m.keys.Editing() {
		t.Fatalf("a typed key escaped the box: view %v", e.m.view)
	}
	press(e.m, "enter")
	if got := e.m.keys.Settings.Editor; got != "h15qo,sj" {
		t.Errorf("editor = %q", got)
	}
}

// ---- the editor ----

func TestEditorSettingIsSavedAndClearedByAnEmptyLine(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowEditor)
	press(e.m, "enter")
	typeLine(e.m, "code -w")
	if got := savedSettings(t, e).Editor; got != "code -w" {
		t.Errorf("editor = %q", got)
	}
	press(e.m, "enter")
	backspaces(e.m, 20)
	press(e.m, "enter")
	if got := savedSettings(t, e).Editor; got != "" {
		t.Errorf("editor = %q, want it cleared", got)
	}
}

func TestEditorSettingBeatsEDITORWhichBeatsVi(t *testing.T) {
	t.Setenv("EDITOR", "envedit -x")
	t.Setenv("VISUAL", "")
	if got := strings.Join(common.EditorCommand("myed --wait", "/f.md").Args, "|"); got != "myed|--wait|/f.md" {
		t.Errorf("setting set: %s", got)
	}
	if got := strings.Join(common.EditorCommand("  ", "/f.md").Args, "|"); got != "envedit|-x|/f.md" {
		t.Errorf("setting blank: %s", got)
	}
	t.Setenv("EDITOR", "")
	t.Setenv("VISUAL", "")
	t.Setenv("PATH", t.TempDir()) // no nvim on it either
	if got := strings.Join(common.EditorCommand("", "/f.md").Args, "|"); got != "vi|/f.md" {
		t.Errorf("both empty: %s", got)
	}
}

func TestEditorUsesTheSavedSetting(t *testing.T) {
	t.Setenv("EDITOR", "envedit")
	e := settingsEnv(t)
	e.m.keys.Settings.Editor = "myed"
	if got := e.m.editorSetting(); got != "myed" {
		t.Errorf("editorSetting = %q", got)
	}
	if got := newTestModel(t).editorSetting(); got != "" {
		t.Errorf("editorSetting with the default settings = %q", got)
	}
}

// ---- the lead prompt file ----

func TestLeadPromptFileMustExistAndMayStartWithTilde(t *testing.T) {
	e := settingsEnv(t)
	e.m.userHome = realDir(t)
	if err := os.WriteFile(filepath.Join(e.m.userHome, "lead.md"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	onRow(e.m, settingsview.RowLeadPrompt)

	press(e.m, "enter")
	backspaces(e.m, 40)
	typeLine(e.m, "~/nope.md")
	if !e.m.keys.Editing() || !strings.Contains(e.m.notice, "not found") {
		t.Errorf("a missing file: editing %v notice %q", e.m.keys.Editing(), e.m.notice)
	}
	if _, err := os.Stat(e.settingsPath); err == nil {
		t.Error("a missing file was saved")
	}

	backspaces(e.m, 40)
	typeLine(e.m, "~/lead.md")
	if e.m.keys.Editing() {
		t.Fatalf("a good file was refused: %q", e.m.notice)
	}
	if got := savedSettings(t, e).LeadPromptFile; got != "~/lead.md" {
		t.Errorf("saved = %q, want the text as typed", got)
	}
}

func TestLeadPromptFolderIsRefusedAndEmptyResetsToTheDefault(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowLeadPrompt)
	press(e.m, "enter")
	backspaces(e.m, 40)
	typeLine(e.m, realDir(t))
	if !e.m.keys.Editing() || !strings.Contains(e.m.notice, "folder") {
		t.Errorf("a folder: editing %v notice %q", e.m.keys.Editing(), e.m.notice)
	}
	backspaces(e.m, 200)
	press(e.m, "enter")
	if got := savedSettings(t, e).LeadPromptFile; got != keys.DefaultLeadPromptFile {
		t.Errorf("saved = %q, want the default", got)
	}
}

// ---- saving ----

func TestAFailedSaveKeepsTheOldValueAndSaysSo(t *testing.T) {
	e := settingsEnv(t)
	// A regular file where the settings folder should be makes every save fail.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.m.keys.SettingsPath = filepath.Join(blocker, "settings.json")
	onRow(e.m, settingsview.RowVim)
	press(e.m, " ")
	if !e.m.Vim() {
		t.Error("vim changed although the save failed")
	}
	if !strings.Contains(e.m.notice, "Could not save") {
		t.Errorf("notice = %q", e.m.notice)
	}
}

// Motion memory (a search, a half-typed key) does not survive a change of Vim mode made
// on the Settings page, in either direction.
func TestSettingsVimRowResetsAHalfTypedMotion(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowVim)
	for _, wantVim := range []bool{false, true} {
		e.m.motion.query = "abc" // motion memory that must not outlive the mode (a pending g would eat the key)
		e.m.View()               // a key waits for the panel to be drawn
		press(e.m, " ")
		if e.m.Vim() != wantVim || savedSettings(t, e).Vim != wantVim {
			t.Fatalf("vim: model %v saved %v, want %v (notice %q)", e.m.Vim(), savedSettings(t, e).Vim, wantVim, e.m.notice)
		}
		if e.m.motion != (motionState{}) {
			t.Errorf("vim %v: the half-typed motion survived: %+v", wantVim, e.m.motion)
		}
	}
}

func TestEverySettingRoundTripsThroughTheFile(t *testing.T) {
	e := settingsEnv(t)
	e.m.userHome = realDir(t)
	prompt := filepath.Join(e.m.userHome, "p.md")
	if err := os.WriteFile(prompt, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	onRow(e.m, settingsview.RowEffort)
	press(e.m, " ") // low
	onRow(e.m, settingsview.RowVim)
	press(e.m, " ") // off
	onRow(e.m, settingsview.RowPoll)
	press(e.m, " ") // 5
	onRow(e.m, settingsview.RowEditor)
	press(e.m, "enter")
	typeLine(e.m, "nano")
	onRow(e.m, settingsview.RowLeadPrompt)
	press(e.m, "enter")
	backspaces(e.m, 40)
	typeLine(e.m, prompt)

	got := savedSettings(t, e)
	if got.Effort(keys.ClaudeCode) != "low" || got.Vim || got.PollSeconds != 5 || got.Editor != "nano" || got.LeadPromptFile != prompt {
		t.Errorf("reloaded settings = %+v", got)
	}
	raw, err := os.ReadFile(e.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"vim": false`, `"poll_seconds": 5`, `"editor": "nano"`, `"lead_prompt_file"`} {
		if !strings.Contains(string(raw), field) {
			t.Errorf("settings.json lacks %s:\n%s", field, raw)
		}
	}
}

// ---- layout ----

func TestSettingsEditBoxFitsAt80x24(t *testing.T) {
	e := settingsEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 24})
	onRow(e.m, settingsview.RowEditor)
	press(e.m, "enter")
	for i := 0; i < 120; i++ {
		press(e.m, "x")
	}
	assertFits(t, e.m.View(), 80, 24)
}

func TestJAndKMoveAndStopAtTheEnds(t *testing.T) {
	e := settingsEnv(t)
	press(e.m, "k")
	if curRow(e.m) != settingsview.RowAgentModel {
		t.Errorf("k at the top moved to %d", curRow(e.m))
	}
	for i := 0; i < 30; i++ {
		press(e.m, "j")
	}
	if curRow(e.m) != settingsview.RowLeadWorkers {
		t.Errorf("j at the bottom: row = %d", curRow(e.m))
	}
	press(e.m, "up")
	if curRow(e.m) != settingsview.RowRetire {
		t.Errorf("up: row = %d", curRow(e.m))
	}
}
