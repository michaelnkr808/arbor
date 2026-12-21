package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func agyDesk(t *testing.T) (*Desk, string, string) {
	t.Helper()
	d, log := fakeDesk(t, false)
	bin := t.TempDir()
	stand := filepath.Join(bin, "agy")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return d, log, stand
}

func TestAnAntigravityStartTakesOnlyItsChoicesAndLosesItsKeys(t *testing.T) {
	for _, c := range []struct {
		o    StartOptions
		want []string
	}{
		{StartOptions{}, nil},
		{StartOptions{SkipPermissions: true}, []string{"--dangerously-skip-permissions"}},
		{StartOptions{Args: []string{"-You are Ag; read the brief."}}, []string{"--prompt-interactive", "-You are Ag; read the brief."}},
		{StartOptions{SkipPermissions: true, Args: []string{"hi"}}, []string{"--dangerously-skip-permissions", "--prompt-interactive", "hi"}},
	} {
		d, log, stand := agyDesk(t)
		o := c.o
		o.Program, o.Name, o.Dir = "agy", "ag", t.TempDir()
		if _, err := d.Start(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		args := newSession(t, log)
		at := slices.Index(args, stand)
		if at < 0 || !slices.Equal(args[at+1:], c.want) && !(len(c.want) == 0 && len(args) == at+1) {
			t.Errorf("%+v: args %q", c.o, args)
		}
		stripped := unsets(args)
		for _, name := range []string{"GEMINI_API_KEY", "GOOGLE_API_KEY", "AGY_ADC_AUTH", "GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_GEMINI_BASE_URL"} {
			if !slices.Contains(stripped, name) {
				t.Errorf("%s kept: %q", name, args)
			}
		}
	}
}

func TestAnAntigravityStartRefusesWhatItCantHonour(t *testing.T) {
	for name, o := range map[string]StartOptions{
		"two args":    {Args: []string{"a", "b"}},
		"extra flags": {ExtraFlags: []string{"--sandbox"}},
		"resume":      {Resume: "abc"},
		"permission":  {Permission: "plan"},
	} {
		d, log, _ := agyDesk(t)
		o.Program, o.Name, o.Dir = "agy", "ag", t.TempDir()
		if _, err := d.Start(context.Background(), o); err == nil {
			t.Errorf("%s: started", name)
		}
		if got := calls(t, log); len(got) != 0 {
			t.Errorf("%s: reached tmux: %q", name, got)
		}
	}
}

func TestAnAntigravityPaneIsFoundByItsProcessName(t *testing.T) {
	for _, c := range []struct {
		current, start string
		want           bool
	}{
		{"antigravity", "", true},
		{"/opt/homebrew/Caskroom/antigravity-cli/1/antigravity", "", true},
		{"agy", "", false},
		{"zsh", "env -u GEMINI_API_KEY /opt/homebrew/bin/agy --prompt-interactive hi", true},
		{"antigravity", "env -u GEMINI_API_KEY /opt/homebrew/bin/agy -p hi", false},
	} {
		if got := IsProgramCommand("agy", c.current, c.start); got != c.want {
			t.Errorf("%q %q: %v", c.current, c.start, got)
		}
	}
}
