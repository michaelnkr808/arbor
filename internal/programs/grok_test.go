package programs

import (
	"strings"
	"testing"
)

func TestGrokBuildIsABasicProgramAPersonStartsFromThePicker(t *testing.T) {
	g := ByID(IDGrok)
	if !g.Known() || g.Basic() || g.Support != SupportScreen || g.Program != "grok" || g.Runtime != "grok" || g.Name != "Grok Build" {
		t.Fatalf("row %+v", g)
	}
	if ByProgram("grok").ID != IDGrok || ByRuntime("grok").ID != IDGrok {
		t.Error("lookups")
	}
	if !g.AsksByDefault || g.Warning != "" || g.Tracking != TrackByRowKey || g.State != StateFromScreen || g.FirstPrompt != PromptArg || g.ModelsArgs() != nil {
		t.Errorf("facts %+v", g)
	}
	if g.SkipFlag() != "--always-approve" {
		t.Errorf("skip flag %q", g.SkipFlag())
	}
	if !g.Allows(StartPicker) || !g.Allows(StartIdentity) {
		t.Error("the picker or an identity can't start it")
	}
	for _, a := range Actions() {
		if a != StartPicker && a != StartIdentity && a != Reply && a != Notify && a != Delete && a != Pause && a != Restart && a != BringBack && a != Close && a != Usage && a != Lead && a != Branch && g.Allows(a) {
			t.Errorf("action %d is allowed", a)
		}
	}
	if note := g.SupportNote(); !strings.Contains(note, "partial support for Grok Build") || !strings.Contains(note, "reads working, idle or needs you from its screen") {
		t.Errorf("note %q", note)
	}
}

func TestNoProgramIsBasicNow(t *testing.T) {
	var basic []string
	for _, k := range All() {
		if k.Basic() {
			basic = append(basic, k.ID)
		}
	}
	if len(basic) != 0 {
		t.Errorf("basic %v", basic)
	}
	for _, k := range []Kind{ByID(IDClaudeCode), ByID(IDCodex), ByID(IDOpenCode), ByID("nope")} {
		if k.Basic() || k.SupportNote() != "" || k.SkipFlag() != "" {
			t.Errorf("%s is basic", k.Name)
		}
	}
}

func TestGrokBuildOneShots(t *testing.T) {
	g := ByID(IDGrok)
	for words, want := range map[string]bool{
		"grok":                                false,
		"/opt/homebrew/bin/grok":              false,
		"grok --always-approve":               false,
		"grok fix the bug":                    false,
		"grok -m grok-4 fix it":               false,
		"grok --resume":                       false,
		"grok -r abc":                         false,
		"grok -p hello":                       true,
		"grok --single":                       true,
		"grok --prompt-file x":                true,
		"grok --version":                      true,
		"grok login":                          true,
		"grok models":                         true,
		"grok agent run":                      true,
		"grok --cwd /w mcp list":              true,
		"grok --leader-socket /s --help":      true,
		"grok --no-such-flag":                 false,
		"codex exec":                          false,
		"/usr/bin/env -u XAI_API_KEY grok -p": false,
	} {
		if got := g.OneShot(strings.Fields(words)); got != want {
			t.Errorf("%q: %v", words, got)
		}
	}
}
