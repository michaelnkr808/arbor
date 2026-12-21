package programs_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestANewProgramIsOneRowAndStartsWithoutTmuxdeskKnowingIt(t *testing.T) {
	row := programs.NewRowForTest(programs.Kind{
		ID: "zed", Runtime: "zed", Program: "zedcode", Name: "Zed Code",
		AsksByDefault: true,
		Tracking:      programs.TrackByRowKey,
		FirstPrompt:   programs.PromptArg,
		Support:       programs.SupportBasic,
	}, programs.Launch{
		Fixed:      []string{"--tui"},
		Order:      []programs.Part{programs.PartSkip, programs.PartPromptArg},
		SkipFlag:   "--yes",
		PromptFlag: "--prompt",
		StripEnv:   []string{"ZED_API_KEY"},
	})
	defer programs.AddRowForTest(row)()

	bin := t.TempDir()
	program := filepath.Join(bin, "zedcode")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	calls := filepath.Join(t.TempDir(), "tmux-calls")
	tmux := filepath.Join(bin, "fake-tmux")
	script := "#!/bin/sh\nif [ \"$2\" = has-session ]; then exit 1; fi\nprintf '%s\\n' \"$@\" > '" + calls + "'\n"
	if err := os.WriteFile(tmux, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	d := tmuxdesk.New()
	d.TmuxBin = tmux
	dir := t.TempDir()
	name, err := d.Start(context.Background(), tmuxdesk.StartOptions{Program: "zedcode", Name: "zed1", Dir: dir, SkipPermissions: true, Args: []string{"build it"}})
	if err != nil || name != "zed1" {
		t.Fatalf("start: %q %v", name, err)
	}
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	want := []string{"-u", "new-session", "-d", "-s", "zed1", "-c", dir, "--", "/usr/bin/env",
		"-u", "ANTHROPIC_API_KEY", "-u", "ANTHROPIC_AUTH_TOKEN", "-u", "OPENAI_API_KEY", "-u", "GEMINI_API_KEY",
		"-u", "GOOGLE_API_KEY", "-u", "CODEX_API_KEY", "-u", "CLAUDE_CODE_USE_BEDROCK", "-u", "CLAUDE_CODE_USE_VERTEX",
		"-u", "CLAUDE_CODE_USE_FOUNDRY", "-u", "ZED_API_KEY",
		program, "--tui", "--yes", "--prompt", "build it"}
	if !slices.Equal(got, want) {
		t.Errorf("tmux got\n%s\nwant\n%s", strings.Join(got, " "), strings.Join(want, " "))
	}

	if _, err := d.Start(context.Background(), tmuxdesk.StartOptions{Program: "zedcode", Name: "zed2", Dir: dir, Model: "m1"}); err == nil {
		t.Error("a basic program's start took a model")
	}
}
