package tmuxdesk

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func openCodeSettingsOf(t *testing.T, args []string) map[string]any {
	t.Helper()
	i := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "OPENCODE_CONFIG=") })
	if i < 0 {
		t.Fatalf("no OpenCode settings in the start: %q", args)
	}
	data, err := os.ReadFile(strings.TrimPrefix(args[i], "OPENCODE_CONFIG="))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("settings %q: %v", data, err)
	}
	return got
}

func instructionsOf(got map[string]any) []string {
	list, _ := got["instructions"].([]any)
	var out []string
	for _, v := range list {
		s, _ := v.(string)
		out = append(out, s)
	}
	return out
}

func TestAnOpenCodeIdentityStartNamesItsPromptFileInOpenCodesInstructions(t *testing.T) {
	d, log, stand := openCodeDesk(t)
	prompt := writeFile(t, "You are the reviewer.")
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), PromptFile: prompt}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	if args[len(args)-2] != stand || args[len(args)-1] != "--standalone" {
		t.Errorf("the prompt went on the command line: %q", args)
	}
	if strings.Contains(strings.Join(args, " "), "You are the reviewer") {
		t.Errorf("the prompt's text is in the start: %q", args)
	}
	got := openCodeSettingsOf(t, args)
	abs, _ := filepath.Abs(prompt)
	if !slices.Equal(instructionsOf(got), []string{abs}) || got["model"] != nil || len(got) != 1 {
		t.Errorf("settings %v", got)
	}
}

func TestAnOpenCodeIdentityWithAModelGetsBothInOneFile(t *testing.T) {
	d, log, _ := openCodeDesk(t)
	prompt := writeFile(t, "p")
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), Model: "opencode/big-pickle", PromptFile: prompt}); err != nil {
		t.Fatal(err)
	}
	got := openCodeSettingsOf(t, newSession(t, log))
	abs, _ := filepath.Abs(prompt)
	if got["model"] != "opencode/big-pickle" || !slices.Equal(instructionsOf(got), []string{abs}) {
		t.Errorf("settings %v", got)
	}
	if entries, _ := os.ReadDir(d.OpenCodeConfigDir); len(entries) != 1 {
		t.Errorf("left in the folder: %v", entries)
	}
}

func TestEveryStartAgainOfAnOpenCodeIdentityNamesItsPromptFileAgain(t *testing.T) {
	d, log, _ := openCodeDesk(t)
	prompt := writeFile(t, "p")
	id, err := NewOpenCodeSessionID()
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []StartOptions{{Resume: id}, {SessionID: id}} {
		o.Program, o.Name, o.Dir, o.PromptFile, o.NoLeftover = ProgramOpenCode, "oc", t.TempDir(), prompt, true
		if _, _, err := d.RestoreRecorded(context.Background(), o, 0); err != nil {
			t.Fatal(err)
		}
	}
	var made [][]string
	for _, c := range calls(t, log) {
		if len(c) > 0 && c[0] == "new-session" {
			made = append(made, c)
		}
	}
	if len(made) != 2 {
		t.Fatalf("starts %q", made)
	}
	abs, _ := filepath.Abs(prompt)
	for _, args := range made {
		if !slices.Equal(instructionsOf(openCodeSettingsOf(t, args)), []string{abs}) || !slices.Contains(args, id) {
			t.Errorf("start %q", args)
		}
	}
}

func TestAnOpenCodeIdentityWhosePromptFileOpenCodeWouldReadAsAPatternIsRefused(t *testing.T) {
	d, log, _ := openCodeDesk(t)
	dir := t.TempDir()
	prompt := filepath.Join(dir, "rev[1].md")
	if err := os.WriteFile(prompt, []byte("p"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), PromptFile: prompt})
	if err == nil || !strings.Contains(err.Error(), "as a pattern") || len(calls(t, log)) != 0 {
		t.Errorf("err %v calls %q", err, calls(t, log))
	}
}

func TestOnlyTheFileNameOfAnOpenCodeIdentitysPromptFileIsReadAsAPattern(t *testing.T) {
	for name, c := range map[string]struct {
		dir, base string
		refused   bool
	}{
		"glob in the name":       {base: "rev*.md", refused: true},
		"brace in the name":      {base: "rev{1}.md", refused: true},
		"leading ! in the name":  {base: "!rev.md", refused: true},
		"! inside the name":      {base: "rev!.md"},
		"brackets in the folder": {dir: "team[1]", base: "rev.md"},
		"! in the folder":        {dir: "!team", base: "rev.md"},
	} {
		d, log, _ := openCodeDesk(t)
		dir := filepath.Join(t.TempDir(), c.dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		prompt := filepath.Join(dir, c.base)
		if err := os.WriteFile(prompt, []byte("p"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), PromptFile: prompt})
		if c.refused {
			if err == nil || !strings.Contains(err.Error(), "as a pattern") || len(calls(t, log)) != 0 {
				t.Errorf("%s: err %v calls %q", name, err, calls(t, log))
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := instructionsOf(openCodeSettingsOf(t, newSession(t, log))); len(got) != 1 || filepath.Base(got[0]) != c.base {
			t.Errorf("%s: instructions %q", name, got)
		}
	}
}

func ownersTmux(t *testing.T, d *Desk, both bool) {
	t.Helper()
	wrap := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\n\"$OWNERS_TMUX_REAL\" \"$@\"\nrc=$?\nfor a in \"$@\"; do last=\"$a\"; done\n" +
		"case \" $* \" in *\" show-environment \"*)\n" +
		"  case \"$last\" in\n" +
		"    OPENCODE_CONFIG) echo \"OPENCODE_CONFIG=/owner/opencode.json\" ;;\n" +
		"    OPENCODE_CONFIG_CONTENT) if [ -n \"$OWNERS_TMUX_BOTH\" ]; then echo 'OPENCODE_CONFIG_CONTENT={}'; else echo \"unknown variable: $last\" >&2; exit 1; fi ;;\n" +
		"  esac ;;\n" +
		"esac\nexit $rc\n"
	if err := os.WriteFile(wrap, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OWNERS_TMUX_REAL", d.TmuxBin)
	if both {
		t.Setenv("OWNERS_TMUX_BOTH", "1")
	}
	d.TmuxBin = wrap
}

func TestAnOpenCodeStartKeepsTheOwnersOwnSettingsFileAndAddsArborsBesideIt(t *testing.T) {
	prompt := writeFile(t, "p")
	abs, _ := filepath.Abs(prompt)
	id, err := NewOpenCodeSessionID()
	if err != nil {
		t.Fatal(err)
	}
	for name, start := range map[string]func(d *Desk, o StartOptions) error{
		"start": func(d *Desk, o StartOptions) error { _, err := d.Start(context.Background(), o); return err },
		"start again": func(d *Desk, o StartOptions) error {
			o.Resume, o.NoLeftover = id, true
			_, _, err := d.RestoreRecorded(context.Background(), o, 0)
			return err
		},
	} {
		d, log, _ := openCodeDesk(t)
		ownersTmux(t, d, false)
		if err := start(d, StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), Model: "opencode/big-pickle", PromptFile: prompt}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		args := newSession(t, log)
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "OPENCODE_CONFIG=") {
			t.Errorf("%s: the owner's OPENCODE_CONFIG was replaced: %q", name, args)
		}
		i := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "OPENCODE_CONFIG_CONTENT=") })
		if i < 1 || args[i-1] != "-e" {
			t.Fatalf("%s: no settings beside the owner's: %q", name, args)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(args[i], "OPENCODE_CONFIG_CONTENT=")), &got); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got["model"] != "opencode/big-pickle" || !slices.Equal(instructionsOf(got), []string{abs}) || len(got) != 2 {
			t.Errorf("%s: settings %v", name, got)
		}
	}
}

func TestAnOpenCodeStartRefusesWhenTheOwnerSetsBothOfOpenCodesSettingsVariables(t *testing.T) {
	d, log, _ := openCodeDesk(t)
	ownersTmux(t, d, true)
	_, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), PromptFile: writeFile(t, "p")})
	if err == nil || !strings.Contains(err.Error(), "sets both OPENCODE_CONFIG and OPENCODE_CONFIG_CONTENT") {
		t.Errorf("err %v", err)
	}
	for _, c := range calls(t, log) {
		if len(c) > 0 && c[0] == "new-session" {
			t.Errorf("started anyway: %q", c)
		}
	}
}

func TestAnOpenCodeStartWithNothingToSetAsksTmuxNothing(t *testing.T) {
	d, log, _ := openCodeDesk(t)
	ownersTmux(t, d, false)
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls(t, log) {
		if len(c) > 0 && c[0] == "show-environment" {
			t.Errorf("asked tmux %q", c)
		}
	}
	if strings.Contains(strings.Join(newSession(t, log), " "), "OPENCODE_CONFIG") {
		t.Errorf("settings given: %q", newSession(t, log))
	}
}

func TestAnOpenCodeIdentityStartWithoutArborsSettingsFolderSaysTheIdentityCantBeGiven(t *testing.T) {
	d, log, _ := openCodeDesk(t)
	d.OpenCodeConfigDir = ""
	_, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), PromptFile: writeFile(t, "p")})
	if err == nil || !strings.Contains(err.Error(), "the identity can't be given") || len(calls(t, log)) != 0 {
		t.Errorf("err %v", err)
	}
}

func TestAnOpenCodeIdentityStillRefusesWhatOpenCodeCantHonour(t *testing.T) {
	prompt := writeFile(t, "p")
	for name, o := range map[string]StartOptions{
		"skip":   {SkipPermissions: true},
		"effort": {Effort: "high"},
		"args":   {Args: []string{"You are x."}},
	} {
		d, log, _ := openCodeDesk(t)
		o.Program, o.Name, o.Dir, o.PromptFile = ProgramOpenCode, "oc", t.TempDir(), prompt
		if _, err := d.Start(context.Background(), o); err == nil || len(calls(t, log)) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}
