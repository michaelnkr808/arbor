package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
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
		s.PollSeconds, s.Accent, s.Vim = 7, "pink", false
	})
	send(e.m, agentsview.ClaudePollMsg{})
	if h.DefaultSkipSetting() || e.m.keys.settings.WorkersStartAlone() {
		t.Error("new agents still skip permissions, or workers still start alone")
	}
	if every, _ := h.PollSetting(); every != 7*time.Second {
		t.Errorf("refresh every %v", every)
	}
	if e.m.keys.Settings.AccentColour() != keys.AccentPresets["pink"] || e.m.Vim() {
		t.Errorf("accent %q, vim %v", e.m.keys.Settings.Accent, e.m.Vim())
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

func TestAWindowKeepsItsOwnListWidth(t *testing.T) {
	e := newDiffEnv(t)
	oneOnAt(e.m, 160, 45)
	path := filepath.Join(t.TempDir(), "settings.json")
	set := keys.DefaultSettings()
	set.ListWidth = 40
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
	set.ListWidth, set.TeamOff = 56, true
	if err := keys.SaveSettings(path, set); err != nil {
		t.Fatal(err)
	}
	send(e.m, agentsview.ClaudeTickMsg{})
	send(e.m, agentsview.ClaudeTickMsg{})
	if e.m.keys.settings.TeamFile() {
		t.Fatal("the other window's change was not taken in")
	}
	if len(shown.sizes) != 0 || e.m.oneShare() != 40 {
		t.Fatalf("another window's width moved this list: sized %v, %d%%", shown.sizes, e.m.oneShare())
	}
	for _, step := range []struct {
		key  string
		want int
	}{{">", 42}, {"<", 40}, {"<", 38}} {
		e.key(step.key)
		saved := settingsOnDisk(t, path)
		if e.m.oneShare() != step.want || saved.ListWidth != step.want || saved.TeamFile() {
			t.Errorf("%s: list %d%%, saved %d%%, team %v; want %d%% and the team file still off", step.key, e.m.oneShare(), saved.ListWidth, saved.TeamFile(), step.want)
		}
	}
	if !slices.Equal(shown.sizes, []int{42, 40, 38}) {
		t.Errorf("sized %v", shown.sizes)
	}
	next := homeEnvAt(t, settingsOnDisk(t, path), 120, 40)
	if next.m.oneShare() != 38 {
		t.Errorf("a new window starts at %d%%, want the last saved 38%%", next.m.oneShare())
	}
}

func TestARefusedSaveLeavesTheListWidthAndSaysWhy(t *testing.T) {
	for _, c := range []struct {
		name, says string
		block      func(t *testing.T, path string)
	}{
		{"a damaged file", "can't be read", func(t *testing.T, path string) { writeFile(t, path, "{") }},
		{"a held lock", "another Arbor window", func(t *testing.T, path string) {
			f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { f.Close() })
			if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newDiffEnv(t)
			oneOnAt(e.m, 160, 45)
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := keys.SaveSettings(path, keys.DefaultSettings()); err != nil {
				t.Fatal(err)
			}
			e.m.openSettings(settingsOnDisk(t, path), path)
			e.m.closeOverlay()
			shown := &fakeShown{origins: map[string]string{"%400": "arbor-live-one"}}
			e.m.agents.UseLiveSidebar(shown)
			e.pick(t, "arbor-live-one")
			send(e.m, agentsview.ClaudeTickMsg{})
			shown.sizes = nil
			c.block(t, path)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"<", ">"} {
				e.m.notice = ""
				e.key(key)
				if !strings.Contains(e.m.notice, "Could not save List width") || !strings.Contains(e.m.notice, c.says) {
					t.Errorf("%s: notice %q", key, e.m.notice)
				}
				if e.m.oneShare() != 35 || len(shown.sizes) != 0 {
					t.Errorf("%s: the list went to %d%%, the pane was sized %v", key, e.m.oneShare(), shown.sizes)
				}
			}
			if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
				t.Errorf("the file changed to %q, %v", after, err)
			}
		})
	}
}
