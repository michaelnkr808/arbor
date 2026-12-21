package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// wrapScene is the owner's case: the agent's pane was relaunched by typing
// "zsh launch.sh" into it, and the script runs claude as a child (no exec).
// tmux names the script's shell as the pane's program; claude (pid 201) runs
// below it on the pane's terminal. job is what ps says about claude.
func wrapScene(t *testing.T, job Job, jobErr error) *scene {
	t.Helper()
	sc := newScene(t)
	p := &sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)]
	p.Cmd = "zsh"
	p.TTY = "/dev/ttys009"
	sc.start(sc.arbor)
	sc.d.ReadArgs = func(_ context.Context, pids []int) (map[int]string, error) {
		return map[int]string{201: "claude --model haiku", 200: "-zsh"}, nil
	}
	sc.d.ReadJob = func(_ context.Context, pid int) (Job, error) {
		if pid != 201 {
			t.Errorf("ReadJob asked about pid %d, want the agent's 201", pid)
		}
		return job, jobErr
	}
	return sc
}

func TestAWrappedForegroundClaudeIsAccepted(t *testing.T) {
	sc := wrapScene(t, Job{PGID: 250, TPGID: 250, TTY: "ttys009"}, nil)
	if err := sc.d.checkTarget(context.Background(), sc.claudeTarget(), programs.ByProgram(ProgramClaude)); err != nil {
		t.Fatalf("checkTarget: %v", err)
	}
	// Enter shows it beside Arbor.
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
}

// :close types /close through SlashCommand: it goes into a wrapped agent too,
// and Enter is pressed.
func TestSlashCommandTypesIntoAWrappedAgent(t *testing.T) {
	sc := wrapScene(t, Job{PGID: 250, TPGID: 250, TTY: "ttys009"}, nil)
	sc.srv.reload()
	sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)].Screens = []string{claudeIdle, typedIdle("/close")}
	sc.srv.save()
	sc.d.EnterDelay = 0
	if err := sc.d.SlashCommand(context.Background(), sc.claudeTarget(), "/close"); err != nil {
		t.Fatalf("SlashCommand on the wrapped agent: %v", err)
	}
	if !sc.srv.ranAny("send-keys -t " + sc.claude + " Enter") {
		t.Fatal("Enter was not pressed")
	}
	// Backgrounded behind the shell: nothing is typed.
	sc2 := wrapScene(t, Job{PGID: 201, TPGID: 200, TTY: "ttys009"}, nil)
	sc2.d.EnterDelay = 0
	if err := sc2.d.SlashCommand(context.Background(), sc2.claudeTarget(), "/close"); !errors.Is(err, ErrNotAgent) {
		t.Fatalf("backgrounded: err = %v, want ErrNotAgent", err)
	}
	if sc2.srv.ranAny("send-keys") {
		t.Fatal("something was typed into a backgrounded agent's pane")
	}
}

func TestAShellPaneIsRefusedUnlessTheAgentIsItsForegroundJob(t *testing.T) {
	for name, c := range map[string]struct {
		job Job
		err error
	}{
		// claude & behind an interactive shell: the shell's group has the terminal.
		"backgrounded":       {Job{PGID: 201, TPGID: 200, TTY: "ttys009"}, nil},
		"another terminal":   {Job{PGID: 250, TPGID: 250, TTY: "ttys010"}, nil},
		"no terminal":        {Job{PGID: 250, TPGID: 0, TTY: "??"}, nil},
		"group 0":            {Job{PGID: 0, TPGID: 0, TTY: "ttys009"}, nil},
		"ps fails":           {Job{}, errors.New("ps: exit 1")},
		"empty terminal":     {Job{PGID: 250, TPGID: 250, TTY: ""}, nil},
		"tty only by prefix": {Job{PGID: 250, TPGID: 250, TTY: "ttys00"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			sc := wrapScene(t, c.job, c.err)
			if err := sc.d.checkTarget(context.Background(), sc.claudeTarget(), programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
				t.Fatalf("err = %v, want ErrNotAgent", err)
			}
			if _, err := sc.toggle(sc.claudeTarget(), ProgramClaude); !errors.Is(err, ErrNotAgent) {
				t.Fatalf("Toggle err = %v, want ErrNotAgent", err)
			}
			if sc.srv.ranAny("join-pane") || sc.srv.ranAny("swap-pane") || sc.srv.ranAny("move-pane") {
				t.Fatal("a refused pane was moved")
			}
		})
	}
}

// The rest of the checks still hold when the pane runs a shell, even with a
// ps answer that would pass: the pane's tty unknown, the agent not below the
// pane, the agent being the shell itself, the agent process gone, and Codex.
func TestAShellPaneKeepsEveryOtherRefusal(t *testing.T) {
	fg := Job{PGID: 250, TPGID: 250, TTY: "ttys009"}
	t.Run("pane tty unknown", func(t *testing.T) {
		sc := wrapScene(t, fg, nil)
		sc.srv.reload()
		sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)].TTY = ""
		sc.srv.save()
		if err := sc.d.checkTarget(context.Background(), sc.claudeTarget(), programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("plain shell, agent elsewhere", func(t *testing.T) {
		sc := wrapScene(t, fg, nil)
		tg := Target{PaneID: sc.shell, Session: "plain", PID: 201}
		if err := sc.d.checkTarget(context.Background(), tg, programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("the shell itself, with no claude below it", func(t *testing.T) {
		sc := wrapScene(t, fg, nil)
		sc.procs[200] = 1
		sc.d.ReadJob = func(context.Context, int) (Job, error) { return fg, nil }
		sc.d.ReadArgs = func(context.Context, []int) (map[int]string, error) {
			return map[int]string{201: "sleep 5", 200: "-zsh"}, nil
		}
		tg := sc.claudeTarget()
		tg.PID = 200 // the pane's own process
		if err := sc.d.checkTarget(context.Background(), tg, programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("agent gone", func(t *testing.T) {
		sc := wrapScene(t, fg, nil)
		sc.d.ReadJob = func(context.Context, int) (Job, error) { return fg, nil }
		tg := sc.claudeTarget()
		tg.PID = 999
		if err := sc.d.checkTarget(context.Background(), tg, programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("pid reused by another program", func(t *testing.T) {
		sc := wrapScene(t, fg, nil)
		sc.d.ReadArgs = func(context.Context, []int) (map[int]string, error) {
			return map[int]string{201: "/usr/bin/vim notes.txt"}, nil
		}
		if err := sc.d.checkTarget(context.Background(), sc.claudeTarget(), programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
			t.Fatalf("err = %v", err)
		}
		if _, err := sc.toggle(sc.claudeTarget(), ProgramClaude); !errors.Is(err, ErrNotAgent) {
			t.Fatalf("Toggle err = %v, want ErrNotAgent", err)
		}
	})
	t.Run("pid gone from ps", func(t *testing.T) {
		sc := wrapScene(t, fg, nil)
		sc.d.ReadArgs = func(context.Context, []int) (map[int]string, error) { return map[int]string{}, nil }
		if err := sc.d.checkTarget(context.Background(), sc.claudeTarget(), programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no ReadJob", func(t *testing.T) {
		sc := wrapScene(t, fg, nil)
		sc.d.ReadJob = nil
		if err := sc.d.checkTarget(context.Background(), sc.claudeTarget(), programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("codex under a shell", func(t *testing.T) {
		sc := wrapScene(t, fg, nil)
		sc.srv.reload()
		p := &sc.srv.model.Panes[sc.srv.model.paneIdx(sc.codex)]
		p.Cmd, p.TTY = "zsh", "/dev/ttys009"
		sc.srv.save()
		if err := sc.d.checkTarget(context.Background(), sc.codexTarget(), programs.ByProgram(ProgramCodex)); !errors.Is(err, ErrNotAgent) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestIsClaudeArgs(t *testing.T) {
	for line, want := range map[string]bool{
		"claude --model haiku":                                        true,
		"/Users/x/.local/bin/claude":                                  true,
		"node /usr/lib/node_modules/@anthropic-ai/claude-code/cli.js": true,
		"":                                     false,
		"zsh launch.sh":                        false,
		"vim claude.md":                        false,
		"node server.js":                       false,
		"claudex":                              false,
		"/opt/real/claude.real --model sonnet": true,
		"/opt/real/claude-original":            false,
		"claude-code-router":                   false,
		"claude.":                              false,
		"claudette":                            false,
		"claude-code --model sonnet":           true,
		"node cli.js --model sonnet":           true,
		"bun /opt/claude/run.js":               true,
		"sh /home/me/wrap/claude --model x":    false,
		"node":                                 false,
		"nodejs /usr/lib/claude-code/cli.js":   true,
	} {
		if got := isClaudeArgs(line); got != want {
			t.Errorf("isClaudeArgs(%q) = %v, want %v", line, got, want)
		}
	}
}

func TestParseJob(t *testing.T) {
	if j, err := parseJob("  250   250 ttys009\n"); err != nil || j != (Job{PGID: 250, TPGID: 250, TTY: "ttys009"}) {
		t.Errorf("parseJob = %+v, %v", j, err)
	}
	for _, bad := range []string{"", "250 250", "x 250 ttys1", "250 y ttys1", "1 2 3 4"} {
		if _, err := parseJob(bad); err == nil {
			t.Errorf("parseJob(%q) passed", bad)
		}
	}
}

// The real ps takes the columns psJob asks for.
func TestPsJobReadsThisProcess(t *testing.T) {
	j, err := New().psJob(context.Background(), os.Getpid())
	if err != nil {
		t.Fatalf("psJob: %v", err)
	}
	if j.PGID <= 0 || j.TTY == "" {
		t.Errorf("psJob = %+v", j)
	}
}
