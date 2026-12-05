package tmuxdesk

import (
	"slices"
	"strings"
	"testing"
)

func TestWithClaudeEffortReplacesOrRemovesTheFlag(t *testing.T) {
	cases := []struct {
		name  string
		args  []string
		level string
		want  string
	}{
		{"added", nil, "high", "--effort high"},
		{"replaced", []string{"--effort", "low"}, "max", "--effort max"},
		{"others kept", []string{"--verbose", "--effort", "low", "--name", "x"}, "xhigh", "--verbose --name x --effort xhigh"},
		{"removed", []string{"--effort", "low"}, "", ""},
		{"nothing", nil, "", ""},
	}
	for _, c := range cases {
		in := slices.Clone(c.args)
		got := strings.Join(WithClaudeEffort(c.args, c.level), " ")
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if !slices.Equal(in, c.args) {
			t.Errorf("%s: the input was changed: %v", c.name, c.args)
		}
	}
}

// Every level the picker offers goes through the Args allow-list and reaches
// the claude command line as "--effort <level>"; Codex gets none of it.
func TestEffortReachesTheClaudeCommandLine(t *testing.T) {
	dir := t.TempDir()
	for _, level := range []string{"low", "medium", "high", "xhigh", "max"} {
		o := StartOptions{Dir: dir, Args: WithClaudeEffort(nil, level)}
		if err := checkArgs(o.Args); err != nil {
			t.Fatalf("%s: %v", level, err)
		}
		args := strings.Join(startArgs("c1", "/bin/claude", o), " ")
		if !strings.HasSuffix(args, "--effort "+level) {
			t.Errorf("%s: claude call = %s", level, args)
		}
	}
	none := strings.Join(startArgs("c1", "/bin/claude", StartOptions{Dir: dir, Args: WithClaudeEffort(nil, "")}), " ")
	if strings.Contains(none, "--effort") {
		t.Errorf("no effort still passed the flag: %s", none)
	}
	codex := strings.Join(startArgs("c1", "/bin/codex", StartOptions{Program: ProgramCodex, Dir: dir}), " ")
	if strings.Contains(codex, "--effort") {
		t.Errorf("codex got --effort: %s", codex)
	}
}
