package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

func (e *homeEnv) otherWindowSaves(t *testing.T, change func(*keys.Settings)) {
	t.Helper()
	s := settingsOnDisk(t, e.settingsPath)
	change(&s)
	if err := keys.SaveSettings(e.settingsPath, s); err != nil {
		t.Fatal(err)
	}
}

func sharedHome(t *testing.T, set keys.Settings) *homeEnv {
	t.Helper()
	e := homeEnvAt(t, set, 120, 40)
	if err := keys.SaveSettings(e.settingsPath, set); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestAPollTakesInWhatAnotherWindowSaved(t *testing.T) {
	set := keys.DefaultSettings()
	set.DefaultPermissions = keys.PermissionsSkip
	set.LeadsStartWorkers = true
	e := sharedHome(t, set)
	h := agentsHost{e.m}
	if !h.DefaultSkipSetting() {
		t.Fatal("this window does not start on skip")
	}
	e.otherWindowSaves(t, func(s *keys.Settings) {
		s.DefaultPermissions, s.LeadsStartWorkers = "", false
		s.PollSeconds, s.ListWidth, s.Accent, s.Vim = 7, 50, "pink", false
	})
	send(e.m, agentsview.ClaudePollMsg{})
	if h.DefaultSkipSetting() || e.m.keys.settings.WorkersStartAlone() {
		t.Error("new agents still skip permissions, or workers still start alone")
	}
	if every, _ := h.PollSetting(); every != 7*time.Second {
		t.Errorf("refresh every %v", every)
	}
	if e.m.oneShare() != 50 || e.m.keys.Settings.AccentColour() != keys.AccentPresets["pink"] || e.m.Vim() {
		t.Errorf("list %d%%, accent %q, vim %v", e.m.oneShare(), e.m.keys.Settings.Accent, e.m.Vim())
	}
}

func TestTheTickTakesInWhatAnotherWindowSaved(t *testing.T) {
	e := sharedHome(t, keys.DefaultSettings())
	e.otherWindowSaves(t, func(s *keys.Settings) { s.DefaultPermissions = keys.PermissionsSkip })
	send(e.m, agentsview.ClaudeTickMsg{})
	if !(agentsHost{e.m}).DefaultSkipSetting() {
		t.Error("the tick did not take the change in")
	}
}

func TestAPollLeavesTheSettingBeingTypedAlone(t *testing.T) {
	e := sharedHome(t, keys.DefaultSettings())
	pressDrawn(e.m, ",", "[")
	for range e.m.keys.RowCount() {
		if r, _ := e.m.keys.Row(); r == settingsview.RowEditor {
			break
		}
		pressDrawn(e.m, "j")
	}
	pressDrawn(e.m, "enter")
	if !e.m.keys.Editing() {
		t.Fatalf("no text box:\n%s", screenText(e.m))
	}
	pressDrawn(e.m, "n", "a")
	e.otherWindowSaves(t, func(s *keys.Settings) { s.Editor, s.TeamOff = "vi", true })
	send(e.m, agentsview.ClaudePollMsg{})
	if !e.m.keys.Editing() || e.m.keys.EditInput().Value() != "na" {
		t.Fatalf("editing %v, typed %q", e.m.keys.Editing(), e.m.keys.EditInput().Value())
	}
	if e.m.keys.settings.TeamFile() {
		t.Error("the open text box kept the other window's change out")
	}
	pressDrawn(e.m, "n", "o", "enter")
	if s := settingsOnDisk(t, e.settingsPath); s.Editor != "nano" || s.TeamFile() {
		t.Errorf("editor %q, team %v (%q)", s.Editor, s.TeamFile(), e.m.notice)
	}
}

func TestAPollKeepsTheSettingsWhenTheFileIsDamagedOrGone(t *testing.T) {
	e := sharedHome(t, keys.DefaultSettings())
	e.m.keys.Settings.Editor = "code -w"
	writeFile(t, e.settingsPath, "{")
	send(e.m, agentsview.ClaudePollMsg{})
	if e.m.keys.Settings.Editor != "code -w" {
		t.Errorf("editor %q", e.m.keys.Settings.Editor)
	}
	press(e.m, "s")
	if !strings.Contains(e.m.notice, "Could not save") {
		t.Errorf("notice %q", e.m.notice)
	}
}

func TestAnotherWindowsListWidthSizesTheShownPaneOnceEvenUnderAPanel(t *testing.T) {
	e := newDiffEnv(t)
	oneOnAt(e.m, 160, 45)
	path := filepath.Join(t.TempDir(), "settings.json")
	set := keys.DefaultSettings()
	if err := keys.SaveSettings(path, set); err != nil {
		t.Fatal(err)
	}
	e.m.openSettings(settingsOnDisk(t, path), path)
	e.m.closeOverlay()
	shown := &fakeShown{origins: map[string]string{"%400": "arbor-live-one"}}
	e.m.agents.UseLiveSidebar(shown)
	e.pick(t, "arbor-live-one")
	send(e.m, agentsview.ClaudeTickMsg{})
	shown.sizes = nil
	other := func(width int) {
		t.Helper()
		set.ListWidth = width
		if err := keys.SaveSettings(path, set); err != nil {
			t.Fatal(err)
		}
		send(e.m, agentsview.ClaudeTickMsg{})
		send(e.m, agentsview.ClaudeTickMsg{})
	}
	other(45)
	if !slices.Equal(shown.sizes, []int{45}) {
		t.Fatalf("sized %v, want once to 45", shown.sizes)
	}
	e.key("D")
	if !shown.wide {
		t.Fatal("the diff did not widen the pane")
	}
	other(55)
	if !slices.Equal(shown.sizes, []int{45, 55}) || !shown.wide {
		t.Errorf("sized %v, wide %v; want 55 under the panel and the panel still wide", shown.sizes, shown.wide)
	}
}
