package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func handRunDesk(t *testing.T, current string, argv []string) *Desk {
	t.Helper()
	dir := t.TempDir()
	panes := writeFile(t, pane("typed", "%7", current, "/w", "1", "-zsh"))
	script := "#!/bin/sh\nif [ \"$1\" = -u ]; then shift; fi\ncase \"$*\" in\n*pane_pid*) printf '%%7\\t4242\\n' ;;\n*) cat '" + panes + "' ;;\nesac\n"
	bin := filepath.Join(dir, "tmux")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d, _ := fakeDesk(t, false)
	d.TmuxBin = bin
	d.ReadForeground = func(_ context.Context, pids []int) (map[int]int, error) {
		if len(pids) != 1 || pids[0] != 4242 {
			return nil, errors.New("not the pane's shell")
		}
		return map[int]int{4242: 5150}, nil
	}
	d.ReadArgv = func(pid int) ([]string, error) {
		if pid != 5150 {
			return nil, errors.New("not the foreground job")
		}
		return argv, nil
	}
	return d
}

func TestAHandRunOneShotIsNoAgentRow(t *testing.T) {
	cases := []struct {
		current     string
		argv        []string
		codex, open bool
	}{
		{"codex", []string{"node", "/opt/homebrew/bin/codex"}, true, false},
		{"codex", []string{"codex"}, true, false},
		{"codex", []string{"codex", "resume", "--last"}, true, false},
		{"codex", []string{"codex", "fork"}, true, false},
		{"codex", []string{"codex", "-m", "gpt-5", "fix the bug"}, true, false},
		{"codex", []string{"codex", "review the auth change"}, true, false},
		{"codex", []string{"codex", "debug the failing build"}, true, false},
		{"codex", []string{"codex", "update the readme"}, true, false},
		{"codex", []string{"codex", "apply the patch"}, true, false},
		{"codex", []string{"codex", "help me with this"}, true, false},
		{"codex", []string{"codex", "-i", "shot.png", "exec"}, true, false},
		{"codex", []string{"codex", "--weird", "exec", "fix"}, true, false},
		{"codex", []string{"codex", "exec", "fix the bug"}, false, false},
		{"codex", []string{"codex", "e", "fix the bug"}, false, false},
		{"codex", []string{"node", "/opt/homebrew/bin/codex", "exec", "--json", "fix"}, false, false},
		{"codex", []string{"codex", "-m", "gpt-5", "exec", "fix"}, false, false},
		{"codex", []string{"codex", "review", "--uncommitted"}, false, false},
		{"codex", []string{"codex", "--version"}, false, false},
		{"opencode", []string{"opencode"}, false, true},
		{"opencode", []string{"opencode", "--standalone"}, false, true},
		{"opencode", []string{"opencode", "mini"}, false, true},
		{"opencode", []string{"opencode", "/work/a project/run"}, false, true},
		{"opencode", []string{"opencode", "run the tests"}, false, true},
		{"opencode", []string{"opencode", "run", "fix the bug"}, false, false},
		{"opencode", []string{"opencode", "--standalone", "run", "fix"}, false, false},
		{"opencode", []string{"opencode", "models"}, false, false},
		{"opencode", []string{"opencode", "--help"}, false, false},
	}
	for _, c := range cases {
		d := handRunDesk(t, c.current, c.argv)
		codex, open, err := d.AgentPanes(context.Background())
		if err != nil || (len(codex) == 1) != c.codex || (len(open) == 1) != c.open {
			t.Errorf("%s %q: codex rows %d, opencode rows %d, err %v; want codex %v, opencode %v", c.current, c.argv, len(codex), len(open), err, c.codex, c.open)
		}
	}
}

func TestAHandRunPaneStaysListedWhenItsArgumentsCannotBeRead(t *testing.T) {
	for name, set := range map[string]func(*Desk){
		"no foreground reader": func(d *Desk) { d.ReadForeground = nil },
		"no argument reader":   func(d *Desk) { d.ReadArgv = nil },
		"foreground error": func(d *Desk) {
			d.ReadForeground = func(context.Context, []int) (map[int]int, error) { return nil, errors.New("ps timed out") }
		},
		"foreground missing": func(d *Desk) {
			d.ReadForeground = func(context.Context, []int) (map[int]int, error) { return map[int]int{}, nil }
		},
		"argument error": func(d *Desk) {
			d.ReadArgv = func(int) ([]string, error) { return nil, errors.New("the argument list was cut off") }
		},
	} {
		d := handRunDesk(t, "codex", []string{"codex", "exec", "fix"})
		set(d)
		codex, _, err := d.AgentPanes(context.Background())
		if err != nil || len(codex) != 1 {
			t.Errorf("%s: %d codex rows, err %v; want the row kept", name, len(codex), err)
		}
	}
}

func TestAHandRunPollReadsTheProcessesOnceForAllPanes(t *testing.T) {
	d := handRunDesk(t, "codex", []string{"codex", "exec", "fix"})
	reads := 0
	read := d.ReadForeground
	d.ReadForeground = func(ctx context.Context, pids []int) (map[int]int, error) {
		reads++
		return read(ctx, pids)
	}
	if _, _, err := d.AgentPanes(context.Background()); err != nil || reads != 1 {
		t.Errorf("%d process reads, err %v; want 1", reads, err)
	}
}

func TestAnAgentArborStartedIsNeverHiddenByItsFlags(t *testing.T) {
	d := handRunDesk(t, "node", []string{"codex", "exec", "fix"})
	t.Setenv("FAKE_TMUX_PANES", writeFile(t, pane("started", "%7", "node", "/w", "1",
		"/usr/bin/env -u OPENAI_API_KEY /opt/bin/codex --dangerously-bypass-approvals-and-sandbox -m gpt-5")))
	panes := writeFile(t, pane("started", "%7", "node", "/w", "1",
		"/usr/bin/env -u OPENAI_API_KEY /opt/bin/codex --dangerously-bypass-approvals-and-sandbox -m gpt-5"))
	script := "#!/bin/sh\ncat '" + panes + "'\n"
	if err := os.WriteFile(d.TmuxBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	codex, _, err := d.AgentPanes(context.Background())
	if err != nil || len(codex) != 1 {
		t.Errorf("%d codex rows, err %v; want the started agent kept", len(codex), err)
	}
}
