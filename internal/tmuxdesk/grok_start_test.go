package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func grokDesk(t *testing.T) (*Desk, string, string) {
	t.Helper()
	d, log := fakeDesk(t, false)
	bin := t.TempDir()
	stand := filepath.Join(bin, "grok")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return d, log, stand
}

func unsets(args []string) []string {
	var out []string
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-u" {
			out = append(out, args[i+1])
		}
	}
	return out
}

func TestAGrokBuildAgentStartsBareWithItsKeysStripped(t *testing.T) {
	d, log, stand := grokDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: "grok", Name: "gk", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	if args[len(args)-1] != stand {
		t.Fatalf("args %q", args)
	}
	stripped := unsets(args)
	for _, name := range append(slices.Clone(keyVariables), "XAI_API_KEY", "GROK_CODE_XAI_API_KEY", "CURSOR_API_KEY") {
		if !slices.Contains(stripped, name) {
			t.Errorf("%s is not stripped: %q", name, args)
		}
	}
	for _, a := range args {
		if a == "--always-approve" || a == "--name" || a == "--settings" || a == "--mcp-config" || a == "--model" || a == "-m" {
			t.Errorf("a flag Arbor must not give: %q", args)
		}
	}
}

func TestAGrokBuildAgentSkipsPermissionsOnlyWhenAsked(t *testing.T) {
	d, log, stand := grokDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: "grok", Name: "gk", Dir: t.TempDir(), SkipPermissions: true}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	if tail := args[len(args)-2:]; tail[0] != stand || tail[1] != "--always-approve" {
		t.Errorf("args %q", args)
	}
}

func TestAClaudeStartDoesNotGetGrokBuildsKeyList(t *testing.T) {
	d, log := fakeDesk(t, false)
	if _, err := d.Start(context.Background(), StartOptions{Name: "cl", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(unsets(newSession(t, log)), "XAI_API_KEY") {
		t.Error("a Claude start strips Grok Build's key")
	}
}

func TestAGrokBuildStartRefusesWhatItCantHonour(t *testing.T) {
	prompt := writeFile(t, "p")
	cases := map[string]StartOptions{
		"prompt file":  {PromptFile: prompt},
		"effort":       {Effort: "ultra"},
		"two args":     {Args: []string{"a", "b"}},
		"empty prompt": {Args: []string{"  "}},
		"extra flags":  {ExtraFlags: []string{"--x"}},
		"fork":         {Fork: &ForkOptions{From: "a", Instruction: "b"}},
		"resume":       {Resume: "abc"},
		"permission":   {Permission: "plan"},
		"sandbox":      {Sandbox: "read-only"},
	}
	for name, o := range cases {
		d, log, _ := grokDesk(t)
		o.Program, o.Name, o.Dir = "grok", "gk", t.TempDir()
		if _, err := d.Start(context.Background(), o); err == nil {
			t.Errorf("%s: started", name)
		}
		if got := calls(t, log); len(got) != 0 {
			t.Errorf("%s: reached tmux: %q", name, got)
		}
	}
	d, log, _ := grokDesk(t)
	if _, _, err := d.RestoreRecorded(context.Background(), StartOptions{Program: "grok", Name: "gk", Dir: t.TempDir()}, 0); err == nil || err.Error() != "Arbor brings back Grok Build only into a session it named, and none was given" || len(calls(t, log)) != 0 {
		t.Errorf("restore: %v", err)
	}
}

func TestAMissingGrokBuildIsNamed(t *testing.T) {
	d, _ := fakeDesk(t, false)
	t.Setenv("PATH", t.TempDir())
	_, err := d.Start(context.Background(), StartOptions{Program: "grok", Name: "x", Dir: t.TempDir()})
	if err == nil || !strings.HasPrefix(err.Error(), "grok was not found: ") {
		t.Errorf("err = %v", err)
	}
}

func TestAGrokBuildStartRecordsNoMCPList(t *testing.T) {
	withMCPHook(t)
	if got := startMCPPrint(StartOptions{Program: "grok"}, []string{"grok"}); got != "" {
		t.Errorf("%q", got)
	}
}

func TestGrokBuildPanesAreFoundApartFromCodexAndOpenCode(t *testing.T) {
	for start, want := range map[string]bool{
		"/usr/bin/env -u XAI_API_KEY /opt/homebrew/bin/grok":                  true,
		"/usr/bin/env -u XAI_API_KEY /opt/homebrew/bin/grok --always-approve": true,
		"grok fix the bug":   true,
		"grok -p hello":      false,
		"grok login":         false,
		"/usr/bin/env codex": false,
		"vim grok":           false,
	} {
		if got := IsProgramCommand("grok", "zsh", start); got != want {
			t.Errorf("%q: %v", start, got)
		}
	}
	if !IsProgramCommand("grok", "/opt/homebrew/bin/grok", "zsh") || IsProgramCommand("grok", "groky", "zsh") || IsCodexCommand("grok", "grok") || IsOpenCodeCommand("grok", "grok") {
		t.Error("current command")
	}
	out := pane("a", "%1", "codex", "/w", "1", "codex") + pane("b", "%2", "opencode", "/w", "1", "env opencode --standalone") +
		pane("c", "%3", "zsh", "/w", "1", "/usr/bin/env -u XAI_API_KEY /o/grok") + pane("d", "%4", "zsh", "/w", "1", "zsh")
	runs := paneRunners()["grok"]
	if runs == nil {
		t.Fatal("no runner for grok")
	}
	if got := parsePanes(out, runs); len(got) != 1 || got[0].Session != "c" {
		t.Errorf("grok %+v", got)
	}
	if got := parsePanes(out, IsOpenCodeCommand); len(got) != 1 || got[0].Session != "b" {
		t.Errorf("opencode %+v", got)
	}
	if got := parseCodexPanes(out); len(got) != 1 || got[0].Session != "a" {
		t.Errorf("codex %+v", got)
	}
}

func TestAllAgentPanesTagsTheBasicOnes(t *testing.T) {
	d, _ := fakeDesk(t, false)
	list := filepath.Join(t.TempDir(), "panes")
	out := pane("a", "%1", "codex", "/w", "1", "codex") + pane("c", "%3", "zsh", "/w", "1", "/usr/bin/env -u XAI_API_KEY /o/grok")
	if err := os.WriteFile(list, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_PANES", list)
	codex, openCode, basic, err := d.AllAgentPanes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(codex) != 1 || len(openCode) != 0 || len(basic) != 1 || basic[0].Session != "c" || basic[0].Program != "grok" || codex[0].Program != "" {
		t.Errorf("codex %+v opencode %+v basic %+v", codex, openCode, basic)
	}
	cx, oc, err := d.AgentPanes(context.Background())
	if err != nil || len(cx) != 1 || len(oc) != 0 {
		t.Errorf("AgentPanes %+v %+v %v", cx, oc, err)
	}
}
