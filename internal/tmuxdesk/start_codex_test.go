package tmuxdesk

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
)

// TestStartCodexExactArgs checks the exact tmux call for each shape of Codex
// agent. The fake claude script stands in for the codex program too.
func TestStartCodexExactArgs(t *testing.T) {
	d, log := fakeDesk(t, false)
	d.CodexBin = d.ClaudeBin // any executable file will do
	dir := t.TempDir()
	codex := d.CodexBin

	cases := []struct {
		name string
		opts StartOptions
		tail []string
	}{
		{"plain", StartOptions{Program: "codex", Name: "c1", Dir: dir}, []string{codex}},
		{"model effort sandbox", StartOptions{Program: "codex", Name: "c1", Dir: dir,
			Model: "gpt-6-luna", Effort: "low", Sandbox: "read-only"},
			[]string{codex, "-m", "gpt-6-luna", "-c", "model_reasoning_effort=low", "--sandbox", "read-only"}},
		{"skip permissions", StartOptions{Program: "codex", Name: "c1", Dir: dir, SkipPermissions: true},
			[]string{codex, "--dangerously-bypass-approvals-and-sandbox"}},
		{"full access with skip", StartOptions{Program: "codex", Name: "c1", Dir: dir,
			Sandbox: "danger-full-access", SkipPermissions: true},
			[]string{codex, "--sandbox", "danger-full-access", "--dangerously-bypass-approvals-and-sandbox"}},
	}
	for _, c := range cases {
		if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if _, err := d.Start(context.Background(), c.opts); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := calls(t, log)
		want := append([]string{"new-session", "-d", "-s", "c1", "-c", dir, "--"}, keyArgs...)
		want = append(want, c.tail...)
		if len(got) != 2 || !reflect.DeepEqual(got[1], want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, want)
		}
	}
}

// TestStartCodexNeverBypassesByDefault checks the dangerous flag appears only
// when SkipPermissions is set.
func TestStartCodexNeverBypassesByDefault(t *testing.T) {
	d, log := fakeDesk(t, false)
	d.CodexBin = d.ClaudeBin
	opts := StartOptions{Program: "codex", Name: "c1", Dir: t.TempDir(), Model: "m", Effort: "high", Sandbox: "workspace-write"}
	if _, err := d.Start(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls(t, log) {
		if strings.Contains(strings.Join(c, " "), "dangerously") {
			t.Errorf("bypass flag in %q", c)
		}
	}
}

// TestStartCodexRefusals lists the options Start must refuse for Codex, and
// the Codex-only fields for Claude.
func TestStartCodexRefusals(t *testing.T) {
	d, log := fakeDesk(t, false)
	d.CodexBin = d.ClaudeBin
	prompt := writeFile(t, "prompt")
	cases := []struct {
		name string
		opts StartOptions
		want string
	}{
		{"prompt file", StartOptions{Program: "codex", PromptFile: prompt}, "no system-prompt flag"},
		{"permission", StartOptions{Program: "codex", Permission: "plan"}, "Permission is for Claude"},
		{"args", StartOptions{Program: "codex", Args: []string{"--verbose"}}, "Args"},
		{"bad sandbox", StartOptions{Program: "codex", Sandbox: "none"}, "not allowed"},
		{"full access alone", StartOptions{Program: "codex", Sandbox: "danger-full-access"}, "needs SkipPermissions"},
		{"flag-like effort", StartOptions{Program: "codex", Effort: "--x"}, "plain word"},
		{"flag-like model", StartOptions{Program: "codex", Model: "-m"}, "not allowed"},
		{"unknown program", StartOptions{Program: "gemini"}, "not supported"},
		{"effort for claude", StartOptions{Effort: "low"}, "for Codex"},
		{"sandbox for claude", StartOptions{Program: "claude", Sandbox: "read-only"}, "for Codex"},
	}
	for _, c := range cases {
		c.opts.Name, c.opts.Dir = "x", t.TempDir()
		_, err := d.Start(context.Background(), c.opts)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want text %q", c.name, err, c.want)
		}
	}
	if got := calls(t, log); len(got) != 0 {
		t.Errorf("refused options still reached tmux: %q", got)
	}
}

// TestStartCodexMissingProgram says so plainly when codex is not installed.
func TestStartCodexMissingProgram(t *testing.T) {
	d, _ := fakeDesk(t, false)
	d.CodexBin = "/nonexistent/codex"
	_, err := d.Start(context.Background(), StartOptions{Program: "codex", Name: "x", Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "codex was not found") {
		t.Errorf("err = %v", err)
	}
}

// With no tmux server, Start stops with a plain message and never calls
// new-session (a server started here would load the owner's configuration).
func TestStartRefusesWithNoServer(t *testing.T) {
	for _, program := range []string{"claude", "codex"} {
		d, log := fakeDesk(t, false)
		d.CodexBin = d.ClaudeBin
		t.Setenv("FAKE_TMUX_NOSERVER", "1")
		_, err := d.Start(context.Background(), StartOptions{Program: program, Name: "x", Dir: t.TempDir()})
		if err != ErrNoServer || !strings.Contains(err.Error(), "start one first (for example `tmux new -d`)") {
			t.Errorf("%s: err = %v", program, err)
		}
		for _, c := range calls(t, log) {
			if c[0] == "new-session" {
				t.Errorf("%s: new-session was called", program)
			}
		}
	}
}
