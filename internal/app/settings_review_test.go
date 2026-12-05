package app

import (
	"os"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

func TestValidModelNames(t *testing.T) {
	good := []string{"", "sonnet", "claude-sonnet-5-5", "gpt-5.1", "a_b", "_x", "Opus4"}
	bad := []string{"-flag", ".hidden", "two words", "a/b", "a;b", "--model", "x\ty", "é"}
	for _, g := range good {
		if !settingsview.ValidModelName(g) {
			t.Errorf("%q should be allowed", g)
		}
	}
	for _, b := range bad {
		if settingsview.ValidModelName(b) {
			t.Errorf("%q should be refused", b)
		}
	}
}

func TestModelRowRefusesFlagLikeNamesAndKeepsTheBoxOpen(t *testing.T) {
	for _, name := range []string{"-x", ".x", "a/b"} {
		e := settingsEnv(t)
		onRow(e.m, settingsview.RowModel)
		press(e.m, "enter")
		backspaces(e.m, 40)
		typeLine(e.m, name)
		if !e.m.keys.Editing() || e.m.notice != settingsview.BadModelNotice {
			t.Errorf("%q: editing %v, notice %q", name, e.m.keys.Editing(), e.m.notice)
		}
		if _, err := os.Stat(e.settingsPath); err == nil {
			t.Errorf("%q was saved", name)
		}
	}
}

func TestEffortNoneRemovesTheEntryFromTheFile(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowEffort)
	for i := 0; i < len(settingsview.EffortChoices); i++ { // a full cycle ends on none
		press(e.m, " ")
	}
	got := savedSettings(t, e)
	if _, there := got.Efforts[keys.ClaudeCode]; there {
		t.Errorf("efforts = %v, want no entry for none", got.Efforts)
	}
}

func TestHandBuiltSettingsStartWithVimOff(t *testing.T) {
	e := newHomeEnv(t, true, keys.Settings{Provider: keys.ClaudeCode, Models: map[string]string{}, Efforts: map[string]string{}})
	if e.m.Vim() {
		t.Error("a struct literal should start with vim off")
	}
	e2 := newHomeEnv(t, true, testSettings(nil))
	if !e2.m.Vim() {
		t.Error("testSettings should start with vim on")
	}
}
