package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

const cardStart = "Thu Dec 10 17:00:00 2026"

var shellTarget = Target{PaneID: "%7", Session: "ag", PID: 100}

func writeCards(t *testing.T, d *Desk, cards map[int]string) string {
	t.Helper()
	dir := t.TempDir()
	starts := map[int]string{}
	for pid, conv := range cards {
		body := fmt.Sprintf(`{"pid":%d,"sessionId":%q,"procStart":%q,"kind":"interactive"}`, pid, conv, cardStart)
		if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(pid)+".json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		starts[pid] = cardStart
	}
	d.ReadStart = startsOf(starts)
	return dir
}

func argsOf(lines map[int]string) func(context.Context, []int) (map[int]string, error) {
	return func(_ context.Context, pids []int) (map[int]string, error) {
		out := map[int]string{}
		for _, p := range pids {
			if l, ok := lines[p]; ok {
				out[p] = l
			}
		}
		return out, nil
	}
}

func jobsOf(jobs map[int]Job) func(context.Context, int) (Job, error) {
	return func(_ context.Context, pid int) (Job, error) {
		if j, ok := jobs[pid]; ok {
			return j, nil
		}
		return Job{}, errors.New("ps: no such process")
	}
}

var wrapperFront = Job{PGID: 100, TPGID: 100, TTY: "ttys009"}

func wrapperDesk(t *testing.T, procs map[int]int, args map[int]string, jobs map[int]Job, screens ...string) (*Desk, string, Target) {
	t.Helper()
	d, log := answerDesk(t, screens...)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tzsh\t100\tzsh")
	t.Setenv("FAKE_TMUX_OWN", "/dev/ttys009")
	table := map[int]int{100: 1, 4242: 100}
	for p, parent := range procs {
		table[p] = parent
	}
	d.ReadProcessTable = func(context.Context) (map[int]int, error) { return table, nil }
	d.ReadArgs = argsOf(args)
	d.ReadJob = jobsOf(jobs)
	tg := shellTarget
	tg.Cards = writeCards(t, d, map[int]string{4242: "conv-1", 4243: "conv-2"})
	return d, log, tg
}

func TestAReplyToAWrappersShellGoesToTheOneForegroundClaudeBelowIt(t *testing.T) {
	d, log, tg := wrapperDesk(t, nil, map[int]string{100: "-zsh", 4242: "claude --model haiku"}, map[int]Job{4242: wrapperFront}, claudeIdle, typedIdle("hello"))
	if _, err := d.ReplyMessage(context.Background(), tg, ProgramClaude, "hello"); err != nil {
		t.Fatalf("reply to the wrapper's shell: %v", err)
	}
	if !pressedEnter(pasteCalls(t, log)) {
		t.Fatalf("the reply was not typed and sent: %q", typed(t, log))
	}
}

func TestAReplyToAWrapperScriptNamedClaudeFindsTheRealProgramBelowIt(t *testing.T) {
	d, log, tg := wrapperDesk(t, map[int]int{4243: 4242},
		map[int]string{100: "-zsh", 4242: "bash /usr/local/bin/claude --model haiku", 4243: "/opt/real/claude.real --model haiku"},
		map[int]Job{4243: wrapperFront}, claudeIdle, typedIdle("hello"))
	if _, err := d.ReplyMessage(context.Background(), tg, ProgramClaude, "hello"); err != nil {
		t.Fatalf("reply: %v", err)
	}
	if !pressedEnter(pasteCalls(t, log)) {
		t.Fatalf("the reply was not sent: %q", typed(t, log))
	}
}

func TestAReplyToAShellIsRefusedUnlessExactlyOneClaudeBelowItIsInFront(t *testing.T) {
	fg := wrapperFront
	for name, c := range map[string]struct {
		procs map[int]int
		args  map[int]string
		jobs  map[int]Job
		setup func(t *testing.T, d *Desk)
		want  error
	}{
		"two claudes": {
			procs: map[int]int{4243: 100},
			args:  map[int]string{100: "-zsh", 4242: "claude", 4243: "claude --resume x"},
			jobs:  map[int]Job{4242: fg, 4243: fg},
			want:  ErrNotAgent,
		},
		"a claude started by the claude below": {
			procs: map[int]int{4243: 4242},
			args:  map[int]string{100: "-zsh", 4242: "claude", 4243: "claude -p hi"},
			jobs:  map[int]Job{4242: fg, 4243: fg},
			want:  ErrNotAgent,
		},
		"claude in the background, the shell prompt in front": {
			args: map[int]string{100: "-zsh", 4242: "claude"},
			jobs: map[int]Job{4242: {PGID: 4242, TPGID: 100, TTY: "ttys009"}},
			want: ErrNotAgent,
		},
		"only the shell prompt": {
			args: map[int]string{100: "-zsh", 4242: "sleep 5"},
			jobs: map[int]Job{4242: {PGID: 4242, TPGID: 100, TTY: "ttys009"}},
			want: ErrNotAgent,
		},
		"a non-claude program in front, claude behind it": {
			procs: map[int]int{4243: 100},
			args:  map[int]string{100: "-zsh", 4242: "claude", 4243: "vim notes.txt"},
			jobs:  map[int]Job{4242: {PGID: 4242, TPGID: 4243, TTY: "ttys009"}, 4243: {PGID: 4243, TPGID: 4243, TTY: "ttys009"}},
			want:  ErrNotAgent,
		},
		"a non-claude program in front, no claude": {
			args: map[int]string{100: "-zsh", 4242: "vim claude.md"},
			jobs: map[int]Job{4242: fg},
			want: ErrNotAgent,
		},
		"the claude on another terminal": {
			args: map[int]string{100: "-zsh", 4242: "claude"},
			jobs: map[int]Job{4242: {PGID: 250, TPGID: 250, TTY: "ttys010"}},
			want: ErrNotAgent,
		},
		"an Arbor between the shell and the claude": {
			procs: map[int]int{4242: 4205, 4205: 100},
			args:  map[int]string{100: "-zsh", 4205: "arbor", 4242: "claude -p x"},
			jobs:  map[int]Job{4242: fg},
			want:  errArborPane,
		},
		"ps fails reading the command lines": {
			setup: func(_ *testing.T, d *Desk) {
				d.ReadArgs = func(context.Context, []int) (map[int]string, error) { return nil, errors.New("ps: exit 1") }
			},
			jobs: map[int]Job{4242: fg},
			want: ErrProcessUnread,
		},
		"ps fails reading the job": {
			args: map[int]string{100: "-zsh", 4242: "claude"},
			want: ErrNotAgent,
		},
		"no command line reader": {
			setup: func(_ *testing.T, d *Desk) { d.ReadArgs = nil },
			jobs:  map[int]Job{4242: fg},
			want:  ErrNotAgent,
		},
		"the pid reused between the reads": {
			setup: func(_ *testing.T, d *Desk) {
				n := 0
				d.ReadArgs = func(_ context.Context, pids []int) (map[int]string, error) {
					n++
					if n == 1 {
						return map[int]string{4242: "claude"}, nil
					}
					return map[int]string{4242: "/usr/bin/vim notes.txt"}, nil
				}
			},
			jobs: map[int]Job{4242: fg},
			want: ErrNotAgent,
		},
		"the pane's terminal unknown": {
			args:  map[int]string{100: "-zsh", 4242: "claude"},
			jobs:  map[int]Job{4242: fg},
			setup: func(t *testing.T, _ *Desk) { t.Setenv("FAKE_TMUX_OWN", "") },
			want:  ErrNotAgent,
		},
	} {
		t.Run(name, func(t *testing.T) {
			d, log, tg := wrapperDesk(t, c.procs, c.args, c.jobs, claudeIdle, typedIdle("hello"))
			if c.setup != nil {
				c.setup(t, d)
			}
			_, err := d.ReplyMessage(context.Background(), tg, ProgramClaude, "hello")
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			if got := typed(t, log); len(got) != 0 {
				t.Fatalf("something was typed: %q", got)
			}
		})
	}
}

func TestAReplyToAShellIsRefusedWhenTmuxOrTheProcessTableFails(t *testing.T) {
	args, jobs := map[int]string{100: "-zsh", 4242: "claude"}, map[int]Job{4242: wrapperFront}
	t.Run("process table", func(t *testing.T) {
		d, log, tg := wrapperDesk(t, nil, args, jobs, claudeIdle, typedIdle("hello"))
		d.ReadProcessTable = func(context.Context) (map[int]int, error) { return nil, errors.New("ps: exit 1") }
		if _, err := d.ReplyMessage(context.Background(), tg, ProgramClaude, "hello"); err == nil {
			t.Fatal("typed with no process table")
		}
		if got := typed(t, log); len(got) != 0 {
			t.Fatalf("something was typed: %q", got)
		}
	})
	t.Run("tmux", func(t *testing.T) {
		d, log, tg := wrapperDesk(t, nil, args, jobs, claudeIdle, typedIdle("hello"))
		d.TmuxBin = filepath.Join(t.TempDir(), "no-tmux")
		if _, err := d.ReplyMessage(context.Background(), tg, ProgramClaude, "hello"); err == nil {
			t.Fatal("typed while tmux failed")
		}
		if got := typed(t, log); len(got) != 0 {
			t.Fatalf("something was typed: %q", got)
		}
	})
}

func TestAReplyToAShellWhoseClaudeHasNotDrawnItsBoxTypesNothing(t *testing.T) {
	d, log, tg := wrapperDesk(t, nil, map[int]string{100: "-zsh", 4242: "claude"}, map[int]Job{4242: wrapperFront}, "\n\n")
	if _, err := d.ReplyMessage(context.Background(), tg, ProgramClaude, "hello"); !errors.Is(err, ErrScreenChanged) {
		t.Fatalf("err = %v, want ErrScreenChanged", err)
	}
	if got := typed(t, log); len(got) != 0 {
		t.Fatalf("something was typed before the box was drawn: %q", got)
	}
}

func TestAReplyToAShellCountsOnlyAClaudeWithALiveSessionCard(t *testing.T) {
	fg := wrapperFront
	send := func(t *testing.T, d *Desk, tg Target) error {
		_, err := d.ReplyMessage(context.Background(), tg, ProgramClaude, "hello")
		return err
	}
	t.Run("a plugin server below the agent is not a second claude", func(t *testing.T) {
		d, log, tg := wrapperDesk(t, map[int]int{4250: 4242},
			map[int]string{100: "-zsh", 4242: "claude", 4250: "node /Users/me/.claude/plugins/cache/x/claude-mcp/server.js"},
			map[int]Job{4242: fg, 4250: fg}, claudeIdle, typedIdle("hello"))
		if err := send(t, d, tg); err != nil || !pressedEnter(pasteCalls(t, log)) {
			t.Fatalf("err = %v, typed %q", err, typed(t, log))
		}
	})
	t.Run("a helper with claude in its path and no card is not picked", func(t *testing.T) {
		d, log, tg := wrapperDesk(t, map[int]int{4250: 100},
			map[int]string{100: "-zsh", 4250: "node /Users/me/claude-tools/restart-prompt.js"},
			map[int]Job{4250: fg}, claudeIdle, typedIdle("hello"))
		if err := send(t, d, tg); !errors.Is(err, ErrNotAgent) || len(typed(t, log)) != 0 {
			t.Fatalf("err = %v, typed %q", err, typed(t, log))
		}
	})
	t.Run("a claude whose card is not written yet", func(t *testing.T) {
		d, log, tg := wrapperDesk(t, map[int]int{4260: 100},
			map[int]string{100: "-zsh", 4260: "claude --resume conv-1"},
			map[int]Job{4260: fg}, claudeIdle, typedIdle("hello"))
		if err := send(t, d, tg); !errors.Is(err, ErrNotAgent) || len(typed(t, log)) != 0 {
			t.Fatalf("err = %v, typed %q", err, typed(t, log))
		}
	})
	t.Run("a card that cannot be read", func(t *testing.T) {
		d, log, tg := wrapperDesk(t, nil, map[int]string{100: "-zsh", 4242: "claude"}, map[int]Job{4242: fg}, claudeIdle, typedIdle("hello"))
		if err := os.WriteFile(filepath.Join(tg.Cards, "4242.json"), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := send(t, d, tg); !errors.Is(err, ErrProcessUnread) || len(typed(t, log)) != 0 {
			t.Fatalf("err = %v, typed %q", err, typed(t, log))
		}
	})
	t.Run("a card left by an earlier process with that pid", func(t *testing.T) {
		d, log, tg := wrapperDesk(t, nil, map[int]string{100: "-zsh", 4242: "claude"}, map[int]Job{4242: fg}, claudeIdle, typedIdle("hello"))
		d.ReadStart = startsOf(map[int]string{4242: "Thu Dec 10 17:05:00 2026"})
		if err := send(t, d, tg); !errors.Is(err, ErrNotAgent) || len(typed(t, log)) != 0 {
			t.Fatalf("err = %v, typed %q", err, typed(t, log))
		}
	})
	t.Run("the process start cannot be read", func(t *testing.T) {
		d, log, tg := wrapperDesk(t, nil, map[int]string{100: "-zsh", 4242: "claude"}, map[int]Job{4242: fg}, claudeIdle, typedIdle("hello"))
		d.ReadStart = startsOf(nil)
		if err := send(t, d, tg); !errors.Is(err, ErrProcessUnread) || len(typed(t, log)) != 0 {
			t.Fatalf("err = %v, typed %q", err, typed(t, log))
		}
	})
	t.Run("another conversation's card", func(t *testing.T) {
		d, log, tg := wrapperDesk(t, nil, map[int]string{100: "-zsh", 4242: "claude"}, map[int]Job{4242: fg}, claudeIdle, typedIdle("hello"))
		tg.Conversation = "conv-other"
		if err := send(t, d, tg); !errors.Is(err, ErrNotAgent) || len(typed(t, log)) != 0 {
			t.Fatalf("err = %v, typed %q", err, typed(t, log))
		}
		tg.Conversation = "conv-1"
		if err := send(t, d, tg); err != nil || !pressedEnter(pasteCalls(t, log)) {
			t.Fatalf("its own conversation: err = %v, typed %q", err, typed(t, log))
		}
	})
	t.Run("no card folder", func(t *testing.T) {
		d, log, tg := wrapperDesk(t, nil, map[int]string{100: "-zsh", 4242: "claude"}, map[int]Job{4242: fg}, claudeIdle, typedIdle("hello"))
		tg.Cards = ""
		if err := send(t, d, tg); !errors.Is(err, ErrNotAgent) || len(typed(t, log)) != 0 {
			t.Fatalf("err = %v, typed %q", err, typed(t, log))
		}
	})
	t.Run("a non-interactive claude below is not a second claude", func(t *testing.T) {
		d, log, tg := wrapperDesk(t, map[int]int{4270: 4242}, map[int]string{100: "-zsh", 4242: "claude", 4270: "claude -p hi"}, map[int]Job{4242: fg, 4270: fg}, claudeIdle, typedIdle("hello"))
		body := fmt.Sprintf(`{"pid":4270,"sessionId":"conv-3","procStart":%q,"kind":"print"}`, cardStart)
		if err := os.WriteFile(filepath.Join(tg.Cards, "4270.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		d.ReadStart = startsOf(map[int]string{4242: cardStart, 4270: cardStart})
		if err := send(t, d, tg); err != nil || !pressedEnter(pasteCalls(t, log)) {
			t.Fatalf("err = %v, typed %q", err, typed(t, log))
		}
	})
}
