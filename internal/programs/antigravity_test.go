package programs

import (
	"strings"
	"testing"
)

func TestAntigravityReadsItsScreenButIsNotFullySupported(t *testing.T) {
	a := ByID(IDAntigravity)
	if !a.Known() || !a.Limited() || a.Basic() || a.Program != "agy" || a.Runtime != "agy" || a.Process() != "antigravity" || a.Name != "Antigravity" {
		t.Fatalf("row %+v", a)
	}
	if ByProgram("agy").ID != IDAntigravity || ByRuntime("agy").ID != IDAntigravity {
		t.Error("lookups")
	}
	if !a.AsksByDefault || a.Warning != "" || a.Tracking != TrackByRowKey || a.State != StateFromScreen || a.FirstPrompt != PromptArg || a.ModelsArgs() != nil {
		t.Errorf("facts %+v", a)
	}
	if a.SkipFlag() != "--dangerously-skip-permissions" || a.PromptFlag() != "--prompt-interactive" {
		t.Errorf("flags %q %q", a.SkipFlag(), a.PromptFlag())
	}
	for _, act := range Actions() {
		if want := act == StartPicker || act == StartIdentity || act == Notify || act == Pause || act == Restart || act == BringBack || act == Reply || act == Close || act == Delete || act == Usage || act == Lead; a.Allows(act) != want {
			t.Errorf("action %d allowed %v", act, a.Allows(act))
		}
	}
	if note := a.SupportNote(); !strings.Contains(note, "partial support for Antigravity") || !strings.Contains(note, "reads working, idle or needs you") {
		t.Errorf("note %q", note)
	}
	if a.Article() != "An" || ByID(IDGrok).Article() != "A" {
		t.Error("article")
	}
	if !strings.Contains(a.StartNote, "trust") {
		t.Errorf("start note %q", a.StartNote)
	}
	for _, k := range []Kind{ByID(IDClaudeCode), ByID(IDCodex), ByID(IDOpenCode)} {
		if k.Limited() || k.PromptFlag() != "" || k.Process() != k.Program {
			t.Errorf("%s changed", k.Name)
		}
	}
}

func TestAntigravityOneShots(t *testing.T) {
	a := ByID(IDAntigravity)
	for words, want := range map[string]bool{
		"agy":                                false,
		"/opt/homebrew/bin/agy":              false,
		"agy --dangerously-skip-permissions": false,
		"agy -i hello":                       false,
		"agy --prompt-interactive hello":     false,
		"agy --model m":                      false,
		"agy -c":                             false,
		"agy -p hello":                       true,
		"agy --print hello":                  true,
		"agy login":                          true,
		"agy models":                         true,
		"agy --model m usage":                true,
		"/opt/homebrew/Caskroom/x/antigravity -p": true,
		"/opt/homebrew/Caskroom/x/antigravity":    false,
		"agy --no-such-flag":                      false,
		"grok -p hi":                              false,
	} {
		if got := a.OneShot(strings.Fields(words)); got != want {
			t.Errorf("%q: %v", words, got)
		}
	}
}
