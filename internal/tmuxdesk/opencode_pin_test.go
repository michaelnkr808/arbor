package tmuxdesk

import (
	"context"
	"strings"
	"testing"
)

func TestOnlyArborNamesReachClaudeAndCodexEnvironments(t *testing.T) {
	for _, program := range []string{"", ProgramClaude, ProgramCodex} {
		d, log := fakeDesk(t, false)
		d.CodexBin = d.ClaudeBin
		_, err := d.Start(context.Background(), StartOptions{Program: program, Name: "x", Dir: t.TempDir(), ExtraEnv: map[string]string{"OPENCODE_CONFIG": "/tmp/x.json"}})
		if err == nil || !strings.Contains(err.Error(), "only ARBOR_ names") {
			t.Errorf("program %q: err = %v", program, err)
		}
		if got := calls(t, log); len(got) != 0 {
			t.Errorf("program %q: refused options reached tmux: %q", program, got)
		}
	}
}

func TestAMissingClaudeIsNamed(t *testing.T) {
	d, _ := fakeDesk(t, false)
	d.ClaudeBin = "/nonexistent/claude"
	_, err := d.Start(context.Background(), StartOptions{Name: "x", Dir: t.TempDir()})
	if err == nil || !strings.HasPrefix(err.Error(), "claude was not found: ") {
		t.Errorf("err = %v", err)
	}
}

func TestStartArgsOfClaudeAndCodexPin(t *testing.T) {
	dir := t.TempDir()
	claude := strings.Join(startArgs("a", "/bin/claude", StartOptions{Program: ProgramClaude, Dir: dir, Model: "m", ExtraEnv: map[string]string{"ARBOR_X": "1"}, openCodeConfig: "/h/x.json"}), " ")
	codex := strings.Join(startArgs("b", "/bin/codex", StartOptions{Program: ProgramCodex, Dir: dir, Model: "m", openCodeConfig: "/h/x.json"}), " ")
	if !strings.HasSuffix(claude, " ARBOR_X=1 /bin/claude --model m") || !strings.HasPrefix(claude, "new-session -d -s a -c "+dir+" -- ") {
		t.Errorf("claude: %q", claude)
	}
	if !strings.HasSuffix(codex, " /bin/codex -m m") || strings.Contains(codex, "OPENCODE") || strings.Contains(claude, "OPENCODE") {
		t.Errorf("codex: %q", codex)
	}
}
