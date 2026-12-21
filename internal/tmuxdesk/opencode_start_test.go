package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openCodeDesk(t *testing.T) (*Desk, string, string) {
	t.Helper()
	d, log := fakeDesk(t, false)
	bin := t.TempDir()
	stand := filepath.Join(bin, "opencode")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	d.OpenCodeConfigDir = filepath.Join(t.TempDir(), "home", "opencode")
	return d, log, stand
}

func newSession(t *testing.T, log string) []string {
	t.Helper()
	for _, c := range calls(t, log) {
		if len(c) > 0 && c[0] == "new-session" {
			return c
		}
	}
	t.Fatal("no new-session call")
	return nil
}

func TestAnOpenCodeAgentStartsStandaloneWithItsModelInAFileArborWrote(t *testing.T) {
	d, log, stand := openCodeDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), Model: "opencode/big-pickle", ExtraEnv: map[string]string{"ARBOR_X": "1"}}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	tail := args[len(args)-3:]
	if tail[0] != "ARBOR_X=1" || tail[1] != stand || tail[2] != "--standalone" || args[4] != "-e" || !strings.HasPrefix(args[5], "OPENCODE_CONFIG=") {
		t.Fatalf("args %q", args)
	}
	if n := strings.Count(strings.Join(args, " "), "OPENCODE_CONFIG"); n != 1 {
		t.Errorf("OPENCODE_CONFIG appears %d times: %q", n, args)
	}
	path := strings.TrimPrefix(args[5], "OPENCODE_CONFIG=")
	if filepath.Dir(path) != d.OpenCodeConfigDir {
		t.Errorf("config %q is not in %q", path, d.OpenCodeConfigDir)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{"model":"opencode/big-pickle"}` {
		t.Errorf("config %q %v", data, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("config mode %v", info.Mode())
	}
	if info, _ := os.Stat(d.OpenCodeConfigDir); info.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %v", info.Mode())
	}
	for _, a := range args {
		if a == "--model" || a == "-m" {
			t.Errorf("a model flag was given: %q", args)
		}
	}
	if entries, _ := os.ReadDir(d.OpenCodeConfigDir); len(entries) != 1 {
		t.Errorf("left in the folder: %v", entries)
	}
}

func TestAnOpenCodeAgentWithNoModelGetsNoFile(t *testing.T) {
	d, log, stand := openCodeDesk(t)
	if _, err := d.StartRecorded(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	if args[len(args)-2] != stand || args[len(args)-1] != "--standalone" || strings.Contains(strings.Join(args, " "), "OPENCODE_CONFIG") {
		t.Errorf("args %q", args)
	}
	if _, err := os.Stat(d.OpenCodeConfigDir); !os.IsNotExist(err) {
		t.Errorf("the folder was made: %v", err)
	}
}

func TestAnOpenCodeStartRefusesWhatItCantHonour(t *testing.T) {
	cases := map[string]StartOptions{
		"variant":          {Model: "opencode/big-pickle#high"},
		"anthropic model":  {Model: "openrouter/anthropic/claude-x"},
		"not a model":      {Model: "big-pickle"},
		"skip":             {SkipPermissions: true},
		"effort":           {Effort: "high"},
		"args":             {Args: []string{"--verbose"}},
		"extra flags":      {ExtraFlags: []string{"--x"}},
		"fork":             {Fork: &ForkOptions{From: "a", Instruction: "b"}},
		"resume":           {Resume: "abc"},
		"its own variable": {ExtraEnv: map[string]string{"OPENCODE_CONFIG": "/tmp/x.json"}},
		"permission":       {Permission: "plan"},
		"sandbox":          {Sandbox: "read-only"},
		"conversation id":  {SessionID: "0123abcd-0123-4abc-8abc-0123456789ab"},
	}
	for name, o := range cases {
		d, log, _ := openCodeDesk(t)
		o.Program, o.Name, o.Dir = ProgramOpenCode, "oc", t.TempDir()
		if _, err := d.Start(context.Background(), o); err == nil {
			t.Errorf("%s: started", name)
		}
		if got := calls(t, log); len(got) != 0 {
			t.Errorf("%s: reached tmux: %q", name, got)
		}
		if _, err := os.Stat(d.OpenCodeConfigDir); !os.IsNotExist(err) {
			t.Errorf("%s: the folder was made", name)
		}
	}
	d, log, _ := openCodeDesk(t)
	d.OpenCodeConfigDir = ""
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), Model: "opencode/big-pickle"}); err == nil || len(calls(t, log)) != 0 {
		t.Errorf("no home: %v", err)
	}
	if _, _, err := d.RestoreRecorded(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir()}, 0); err == nil || err.Error() != "Arbor brings back OpenCode only into a session it named, and none was given" || len(calls(t, log)) != 0 {
		t.Errorf("restore: %v", err)
	}
}

func TestAMissingOpenCodeIsNamed(t *testing.T) {
	d, _ := fakeDesk(t, false)
	d.OpenCodeBin = "/nonexistent/opencode"
	_, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "x", Dir: t.TempDir()})
	if err == nil || !strings.HasPrefix(err.Error(), "opencode was not found: ") {
		t.Errorf("err = %v", err)
	}
}

func TestAnOpenCodeStartRecordsNoMCPList(t *testing.T) {
	withMCPHook(t)
	if got := startMCPPrint(StartOptions{Program: ProgramOpenCode}, []string{"opencode", "--standalone"}); got != "" {
		t.Errorf("%q", got)
	}
}

func TestIsOpenCodeCommand(t *testing.T) {
	for start, want := range map[string]bool{
		"/usr/bin/env -u A OPENCODE_CONFIG=/h/x.json /opt/bin/opencode --standalone":                                     true,
		"/usr/bin/env -u A /opt/bin/opencode --standalone":                                                               true,
		"/usr/bin/env -u A \"OPENCODE_CONFIG=/Users/x/Library/Application Support/arbor/opencode/abc.json\" /o/opencode": true,
		"/usr/bin/env \"/Users/x/Application Support/bin/opencode\" --standalone":                                        true,
		"/usr/bin/env \"A=x y'z\\\\q é\\tt\" /o/opencode --standalone":                                                   true,
		"/usr/bin/env \"A=\\\"run\\\" x\" /o/opencode":                                                                   true,
		"/usr/bin/env 'A=b c' /o/opencode run x":                                                                         false,
		"/usr/bin/env \"/Users/x/Application Support/bin/opencode\" serve":                                               false,
		"/usr/bin/env \"OPENCODE_CONFIG=/a b/opencode.json\" /o/codex":                                                   false,
		"opencode":                     true,
		"opencode mini":                true,
		"opencode run hello":           false,
		"opencode serve --stdio":       false,
		"opencode models --standalone": false,
		"codex":                        false,
		"vim opencode":                 false,
	} {
		if got := IsOpenCodeCommand("zsh", start); got != want {
			t.Errorf("%q: %v", start, got)
		}
	}
	if !IsOpenCodeCommand("/usr/local/bin/opencode", "zsh") || IsOpenCodeCommand("opencoded", "zsh") || IsCodexCommand("opencode", "opencode") {
		t.Error("current command")
	}
	out := pane("a", "%1", "codex", "/w", "1", "codex") + pane("b", "%2", "opencode", "/w", "1", "env opencode --standalone") + pane("c", "%3", "zsh", "/w", "1", "zsh")
	if got := parsePanes(out, IsOpenCodeCommand); len(got) != 1 || got[0].Session != "b" || got[0].PaneID != "%2" {
		t.Errorf("%+v", got)
	}
	if got := parseCodexPanes(out); len(got) != 1 || got[0].Session != "a" {
		t.Errorf("codex %+v", got)
	}
}

func TestATmuxWithoutNewSessionEIsNamedForAnOpenCodeAgentWithAModel(t *testing.T) {
	d, _, _ := openCodeDesk(t)
	old := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\ncase \" $* \" in *\" new-session \"*) echo 'new-session: unknown option -- e' >&2 ;; esac\nexit 1\n"
	if err := os.WriteFile(old, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d.TmuxBin = old
	for _, start := range []func(StartOptions) error{
		func(o StartOptions) error { _, err := d.Start(context.Background(), o); return err },
		func(o StartOptions) error { _, err := d.StartRecorded(context.Background(), o); return err },
	} {
		err := start(StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), Model: "opencode/big-pickle"})
		if err == nil || !strings.HasPrefix(err.Error(), "an OpenCode agent with a model needs tmux 3.2 or later") {
			t.Errorf("err = %v", err)
		}
		err = start(StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir()})
		if err == nil || strings.Contains(err.Error(), "3.2") {
			t.Errorf("no model: err = %v", err)
		}
	}
}
