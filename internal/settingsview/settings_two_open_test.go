package settingsview

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func twoWindows(t *testing.T, mod func(*keys.Settings)) (*fakeHost, *State, *State) {
	t.Helper()
	h := &fakeHost{ws: &fakeWS{}}
	one := newState(t, h, mod)
	if err := keys.SaveSettings(one.SettingsPath, one.Settings); err != nil {
		t.Fatal(err)
	}
	return h, one, anotherWindow(t, h, one.SettingsPath)
}

func anotherWindow(t *testing.T, h *fakeHost, path string) *State {
	t.Helper()
	return New(h, onDisk(t, path), path)
}

func onDisk(t *testing.T, path string) keys.Settings {
	t.Helper()
	s, err := keys.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPermissionsSetToAskStayAskWhenAnOlderWindowSavesAnotherSetting(t *testing.T) {
	h, one, two := twoWindows(t, func(s *keys.Settings) { s.DefaultPermissions = keys.PermissionsSkip })
	one.changeSetting(h, RowPermissions, false)
	if onDisk(t, one.SettingsPath).SkipByDefault() {
		t.Fatal("the first window did not save ask")
	}
	two.changeSetting(h, RowSweep, false)
	if s := onDisk(t, one.SettingsPath); s.SkipByDefault() || s.AutoSweep() {
		t.Errorf("skip %v, sweep %v; want ask and the sweep off", s.SkipByDefault(), s.AutoSweep())
	}
	if two.Settings.SkipByDefault() {
		t.Error("the older window still starts agents that skip permissions")
	}
}

func TestTwoWindowsKeepEachOthersChangesInBothOrders(t *testing.T) {
	for _, flip := range []bool{false, true} {
		h, one, two := twoWindows(t, nil)
		first, second := one, two
		if flip {
			first, second = two, one
		}
		first.changeSetting(h, RowTeam, false)
		second.changeSetting(h, RowNextAfterAnswer, false)
		first.changeSetting(h, RowSweep, false)
		if s := onDisk(t, one.SettingsPath); s.TeamFile() || !s.NextAfterAnswer || s.AutoSweep() {
			t.Errorf("flip %v: team %v, next %v, sweep %v", flip, s.TeamFile(), s.NextAfterAnswer, s.AutoSweep())
		}
		if !first.Settings.NextAfterAnswer {
			t.Errorf("flip %v: the window does not hold the other's change after its own save", flip)
		}
	}
}

func TestSwitchingTheProviderKeepsAnotherWindowsChangeInBothOrders(t *testing.T) {
	for _, switchFirst := range []bool{false, true} {
		h, one, two := twoWindows(t, nil)
		setClaude(t, true)
		one.HandleCodexStatus(CodexStatusMsg{})
		if switchFirst {
			one.ToggleProvider(h)
			two.changeSetting(h, RowPermissions, false)
		} else {
			two.changeSetting(h, RowPermissions, false)
			one.ToggleProvider(h)
		}
		if s := onDisk(t, one.SettingsPath); s.Provider != keys.Codex || !s.SkipByDefault() {
			t.Errorf("switch first %v: provider %s, skip %v (%q)", switchFirst, s.Provider, s.SkipByDefault(), h.notice)
		}
	}
}

func TestAPressOnAnOldScreenEndsAsThatScreenPromised(t *testing.T) {
	typed := map[SettingRow]bool{RowProvider: true, RowRules: true, RowModel: true, RowEditor: true, RowLeadPrompt: true, RowCheckerCommand: true, RowCheckerEnv: true}
	tried := 0
	for _, tab := range []Tab{TabAgents, TabTheme, TabAutopilot, TabAdvanced} {
		for _, r := range tabSettingRows(tab) {
			if typed[r] || r.isBackendRow() {
				continue
			}
			tried++
			h, one, two := twoWindows(t, nil)
			before := two.SettingValue(r)
			alone := newState(t, h, nil)
			alone.changeSetting(h, r, false)
			want := alone.SettingValue(r)
			if want == before {
				t.Errorf("%s: a press changes nothing", r.Title())
			}
			one.changeSetting(h, r, false)
			two.changeSetting(h, r, false)
			three := anotherWindow(t, h, one.SettingsPath)
			if two.SettingValue(r) != want || three.SettingValue(r) != want {
				t.Errorf("%s showed %q, pressed: %q on screen, %q in the file, want %q", r.Title(), before, two.SettingValue(r), three.SettingValue(r), want)
			}
		}
	}
	if tried < 15 {
		t.Errorf("only %d rows tried", tried)
	}
}

func TestTwoProvidersModelsAndEffortsSetInTwoWindowsBothStay(t *testing.T) {
	h, one, two := twoWindows(t, nil)
	two.Settings.Provider = keys.Codex
	if !one.saveModel(h, "claude-model") || !two.saveModel(h, "codex-model") {
		t.Fatal(h.notice)
	}
	one.Settings.Provider, two.Settings.Provider = keys.ClaudeCode, keys.Codex
	one.cycleEffort(h)
	two.Settings.Provider = keys.Codex
	two.cycleEffort(h)
	s := onDisk(t, one.SettingsPath)
	if s.Models[keys.ClaudeCode] != "claude-model" || s.Models[keys.Codex] != "codex-model" {
		t.Errorf("models %v", s.Models)
	}
	if s.Efforts[keys.ClaudeCode] == "" || s.Efforts[keys.Codex] == "" {
		t.Errorf("efforts %v", s.Efforts)
	}
}

func TestAModelTypedForOneProviderIsNotSavedForTheOther(t *testing.T) {
	h, one, two := twoWindows(t, nil)
	setClaude(t, true)
	one.beginSettingEdit(h, RowModel)
	two.HandleCodexStatus(CodexStatusMsg{})
	two.ToggleProvider(h)
	one.changeSetting(h, RowSweep, false)
	if one.Settings.Provider != keys.Codex {
		t.Fatalf("provider %s", one.Settings.Provider)
	}
	if !one.finishSettingEdit(h, RowModel, "typed-for-claude") {
		t.Fatal(h.notice)
	}
	if s := onDisk(t, one.SettingsPath); s.Models[keys.ClaudeCode] != "typed-for-claude" || s.Models[keys.Codex] != "" {
		t.Errorf("models %v", s.Models)
	}
	if h.notice != "Saved for Claude Code" {
		t.Errorf("notice %q", h.notice)
	}
}

func TestADamagedSettingsFileIsLeftAlone(t *testing.T) {
	h, one, _ := twoWindows(t, nil)
	setClaude(t, true)
	one.HandleCodexStatus(CodexStatusMsg{})
	damaged := []byte("{\"vim\": true,")
	if err := os.WriteFile(one.SettingsPath, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	shown := fmt.Sprintf("%+v", one.Settings)
	for name, save := range map[string]func(){
		"a row":        func() { one.changeSetting(h, RowPermissions, false) },
		"the provider": func() { one.ToggleProvider(h) },
	} {
		h.notice = ""
		save()
		if got, err := os.ReadFile(one.SettingsPath); err != nil || !bytes.Equal(got, damaged) {
			t.Errorf("%s: the file now holds %q, %v", name, got, err)
		}
		if !strings.Contains(h.notice, "Could not save") || !strings.Contains(h.notice, "settings.json can't be read") {
			t.Errorf("%s: notice %q", name, h.notice)
		}
		if now := fmt.Sprintf("%+v", one.Settings); now != shown {
			t.Errorf("%s: the window's settings changed", name)
		}
	}
}

func TestASaveIsRefusedWhileAnotherWindowHoldsTheFile(t *testing.T) {
	h, one, _ := twoWindows(t, nil)
	f, err := os.OpenFile(one.SettingsPath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { one.changeSetting(h, RowPermissions, false); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the save still waits")
	}
	if onDisk(t, one.SettingsPath).SkipByDefault() || one.Settings.SkipByDefault() || !strings.Contains(h.notice, "another Arbor window") {
		t.Errorf("notice %q, shown skip %v", h.notice, one.Settings.SkipByDefault())
	}
}

const (
	sharedWriters = 6
	sharedRounds  = 40
	writerEnv     = "ARBOR_TEST_SETTINGS_WRITER"
)

func writeOwnSetting(path string, writer int) error {
	set, err := keys.LoadSettings(path)
	if err != nil {
		return err
	}
	s := &State{Settings: set, SettingsPath: path}
	h := &fakeHost{ws: &fakeWS{}}
	for round := 1; round <= sharedRounds; round++ {
		saved := s.SaveSetting(h, "one setting", func(st *keys.Settings) { *ownSetting(st, writer) = round })
		for !saved && strings.Contains(h.notice, "another Arbor window") {
			saved = s.SaveSetting(h, "one setting", func(st *keys.Settings) { *ownSetting(st, writer) = round })
		}
		if !saved {
			return fmt.Errorf("writer %d, round %d: %s", writer, round, h.notice)
		}
		if now, err := keys.LoadSettings(path); err != nil || *ownSetting(&now, writer) != round {
			return fmt.Errorf("writer %d saved %d and the file says %d, %v", writer, round, *ownSetting(&now, writer), err)
		}
	}
	return nil
}

func ownSetting(st *keys.Settings, writer int) *int {
	return []*int{&st.PollSeconds, &st.QuietMinutes, &st.ContextWrap, &st.ContextClose, &st.ListWidth, &st.HardCeiling}[writer]
}

func allWritten(t *testing.T, path string) {
	t.Helper()
	s := onDisk(t, path)
	for w := range sharedWriters {
		if got := *ownSetting(&s, w); got != sharedRounds {
			t.Errorf("writer %d's setting is %d, want %d", w, got, sharedRounds)
		}
	}
}

func TestManyWindowsSavingAtOnceLoseNothing(t *testing.T) {
	_, one, _ := twoWindows(t, nil)
	var wg sync.WaitGroup
	for w := range sharedWriters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := writeOwnSetting(one.SettingsPath, w); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	allWritten(t, one.SettingsPath)
}

func TestManyProcessesSavingAtOnceLoseNothing(t *testing.T) {
	if path := os.Getenv(writerEnv); path != "" {
		w, err := strconv.Atoi(os.Getenv(writerEnv + "_NUMBER"))
		if err == nil {
			err = writeOwnSetting(path, w)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	_, one, _ := twoWindows(t, nil)
	var wg sync.WaitGroup
	for w := range sharedWriters {
		cmd := exec.Command(os.Args[0], "-test.run=^TestManyProcessesSavingAtOnceLoseNothing$")
		cmd.Env = append(os.Environ(), writerEnv+"="+one.SettingsPath, writerEnv+"_NUMBER="+strconv.Itoa(w))
		wg.Add(1)
		go func() {
			defer wg.Done()
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("writer %d: %v\n%s", w, err, out)
			}
		}()
	}
	wg.Wait()
	allWritten(t, one.SettingsPath)
}

func TestAnotherWindowsModelChangeDoesNotForgetTheClaudePick(t *testing.T) {
	home := workspace.Open(t.TempDir())
	fh, one, two := twoWindows(t, nil)
	h := memHost{fakeHost: fh, ws: memWS{fakeWS: fh.ws, home: home}}
	one.cycleAgentModel(h)
	if err := home.SavePickerMemory(workspace.PickerMemory{Program: "claudecode", Models: map[string]string{"claudecode": "haiku"}}); err != nil {
		t.Fatal(err)
	}
	two.changeSetting(h, RowSweep, false)
	if got := home.PickerMemory().Models["claudecode"]; got != "haiku" {
		t.Errorf("the pick made after the other window's change is %q", got)
	}
	if two.Settings.AgentModel != one.Settings.AgentModel {
		t.Errorf("model %q, want %q", two.Settings.AgentModel, one.Settings.AgentModel)
	}
}

func TestAMissingSettingsFileIsWrittenWithWhatTheWindowShows(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, func(st *keys.Settings) { st.Editor = "code -w" })
	s.SettingsPath = filepath.Join(filepath.Dir(s.SettingsPath), "new", "settings.json")
	s.changeSetting(h, RowPermissions, false)
	if back := onDisk(t, s.SettingsPath); back.Editor != "code -w" || !back.SkipByDefault() {
		t.Errorf("editor %q, skip %v (%q)", back.Editor, back.SkipByDefault(), h.notice)
	}
}

func TestARefusedSaveDoesNotBringASkippedBoxBack(t *testing.T) {
	h, one, _ := twoWindows(t, func(s *keys.Settings) {
		s.AgentModel, s.Accent = keys.AgentModelDefault, keys.AccentPresetNames[len(keys.AccentPresetNames)-1]
	})
	good, err := os.ReadFile(one.SettingsPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []SettingRow{RowAgentModel, RowAccent} {
		before := one.SettingValue(r)
		one.page.otherSkipped, one.page.accentSkipped = true, true
		if err := os.WriteFile(one.SettingsPath, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		one.changeSetting(h, r, false)
		if !strings.Contains(h.notice, "Could not save") || one.SettingValue(r) != before {
			t.Fatalf("%s: notice %q, value %q", r.Title(), h.notice, one.SettingValue(r))
		}
		if err := os.WriteFile(one.SettingsPath, good, 0o600); err != nil {
			t.Fatal(err)
		}
		one.changeSetting(h, r, false)
		if one.page.editing || h.notice != "Saved" || one.SettingValue(r) == before {
			t.Errorf("%s: the next press opened the box %v, notice %q", r.Title(), one.page.editing, h.notice)
		}
	}
}

func TestAProviderSwitchedInAnotherWindowHasItsReadinessChecked(t *testing.T) {
	h, one, two := twoWindows(t, nil)
	setClaude(t, true)
	one.HandleCodexStatus(CodexStatusMsg{})
	one.changeSetting(h, RowSweep, false)
	two.TakeSaved(h)
	if two.CodexWanted {
		t.Error("a change that is not the provider asked for the check")
	}
	one.ToggleProvider(h)
	two.TakeSaved(h)
	if two.Settings.Provider != one.Settings.Provider || !two.CodexWanted {
		t.Errorf("provider %s, check wanted %v", two.Settings.Provider, two.CodexWanted)
	}
	two.CodexWanted = false
	two.HandleCodexStatus(CodexStatusMsg{})
	one.ToggleProvider(h)
	two.TakeSaved(h)
	if two.CodexWanted {
		t.Error("a known readiness was asked for again")
	}
}
