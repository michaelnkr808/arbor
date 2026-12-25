package programs

import (
	"strings"
	"testing"
)

func TestMuseCodeIsABasicProgramStartedFromThePickerOrAnIdentity(t *testing.T) {
	k := ByID(IDMuse)
	if !k.Known() || !k.Limited() || k.Program != "muse" || k.Runtime != "muse" || k.Name != "Muse Code" || k.Process() != "muse" {
		t.Fatalf("row %+v", k)
	}
	if ByProgram("muse").ID != IDMuse || ByRuntime("muse").ID != IDMuse {
		t.Error("lookups")
	}
	if !k.AsksByDefault || k.Tracking != TrackByRowKey || k.State != StateFromScreen || k.FirstPrompt != PromptArg || k.PromptFlag() != "" {
		t.Errorf("facts %+v", k)
	}
	if k.SkipFlag() != "--disable-approval" {
		t.Errorf("skip flag %q", k.SkipFlag())
	}
	if k.Mark != "❖" || k.Letter != "M" {
		t.Errorf("mark %q letter %q", k.Mark, k.Letter)
	}
	if !k.Allows(StartPicker) || !k.Allows(StartIdentity) {
		t.Error("the picker or an identity can't start it")
	}
	for _, a := range Actions() {
		if a != StartPicker && a != StartIdentity && a != Reply && a != Notify && a != Delete && a != Pause && a != Close && a != Restart && a != BringBack && a != Lead && k.Allows(a) {
			t.Errorf("action %d is allowed", a)
		}
	}
	if note := k.SupportNote(); !strings.Contains(note, "Muse Code") {
		t.Errorf("note %q", note)
	}
}

func TestAMuseOneShotRunIsNotAnAgent(t *testing.T) {
	k := ByID(IDMuse)
	for _, c := range []struct {
		command []string
		oneShot bool
	}{
		{[]string{"muse"}, false},
		{[]string{"muse", "fix the bug"}, false},
		{[]string{"muse", "--model", "x", "--", "exec"}, false},
		{[]string{"muse", "--disable-approval", "review this"}, false},
		{[]string{"muse", "exec", "fix it"}, true},
		{[]string{"muse", "--model", "x", "exec"}, true},
		{[]string{"muse", "--version"}, true},
		{[]string{"muse", "-h"}, true},
		{[]string{"muse", "sessions"}, true},
		{[]string{"/opt/homebrew/bin/muse", "usage"}, true},
	} {
		if got := k.OneShot(c.command); got != c.oneShot {
			t.Errorf("%q: one-shot %v, want %v", c.command, got, c.oneShot)
		}
	}
}
