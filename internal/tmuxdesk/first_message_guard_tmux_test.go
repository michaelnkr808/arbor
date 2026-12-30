package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func (f *foundShell) beforeTyping(nth int, do string) {
	f.t.Helper()
	dir := f.t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
case "$*" in
*send-keys*|*paste-buffer*)
	echo key >> '%[1]s/keys'
	if [ "$(wc -l < '%[1]s/keys')" -eq %[2]d ]; then
		%[3]s
		sleep 0.3
	fi ;;
esac
exec '%[4]s' "$@"
`, dir, nth, do, f.d.TmuxBin)
	wrapper := filepath.Join(dir, "tmux")
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		f.t.Fatal(err)
	}
	f.d.TmuxBin = wrapper
	f.t.Cleanup(func() {
		if data, _ := os.ReadFile(filepath.Join(dir, "keys")); strings.Count(string(data), "key") < nth {
			f.t.Errorf("only %q were typed", data)
		}
	})
}

func (r *frontRig) endsBeforeTyping(nth, pid int, signal string) {
	r.t.Helper()
	group, err := syscall.Getpgid(pid)
	if err != nil || group == r.pid {
		r.t.Fatalf("group %d of %d: %v", group, pid, err)
	}
	r.t.Cleanup(func() { _ = syscall.Kill(-group, syscall.SIGKILL) })
	r.beforeTyping(nth, fmt.Sprintf(`kill -s %s -- -%d
		n=0
		while [ $n -lt 200 ]; do
			case "$(ps -o stat= -p %d)" in *+*) break ;; esac
			n=$((n + 1))
			sleep 0.05
		done`, signal, group, r.pid))
}

func (f *foundShell) shellGotNothing() {
	f.t.Helper()
	time.Sleep(500 * time.Millisecond)
	screen := f.run("capture-pane", "-p", "-t", f.pane)
	bare, prompt := 0, strings.TrimSpace(keysPrompt)
	for _, row := range strings.Split(screen, "\n") {
		if rest, ok := strings.CutPrefix(row, prompt); ok && (rest == "" || strings.HasPrefix(rest, "  ")) {
			bare++
		}
	}
	if bare != 1 {
		f.t.Errorf("%d empty shell prompts, want 1; screen:\n%s", bare, screen)
	}
	f.shellStays()
}

func TestNoFirstMessageGoesToTheShellWhenTheAgentEndsOrStops(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		if r.k.FirstPrompt != programs.PromptTyped {
			t.Skip("its first message goes in as a reply does")
		}
		bin := r.bin
		for _, c := range []struct {
			when, signal string
			nth          int
			want         error
			tried        bool
		}{
			{"before the text", "KILL", 1, ErrNotAgent, false},
			{"before the text", "STOP", 1, ErrNotAgent, false},
			{"before Enter", "KILL", 2, ErrPasteTried, true},
			{"before Enter", "STOP", 2, ErrPasteTried, true},
		} {
			t.Run(c.when+" "+c.signal, func(t *testing.T) {
				r := &frontRig{foundShell: newFoundShell(t), k: r.k, bin: bin}
				r.d.Timeout, r.d.EnterDelay = 20*time.Second, 200*time.Millisecond
				r.typed("PS1='" + keysPrompt + "'")
				agent, dir := r.begin(0)
				ran := filepath.Join(t.TempDir(), "ran")
				r.endsBeforeTyping(c.nth, agent.PID, c.signal)
				err := r.d.TypeFirstMessage(context.Background(), Target{PaneID: r.pane, Session: "keen", RecordPID: agent.PID, RecordStart: agent.Start}, "touch "+ran)
				if !errors.Is(err, c.want) || errors.Is(err, ErrPasteTried) != c.tried {
					t.Errorf("err = %v, want %v", err, c.want)
				}
				r.shellGotNothing()
				if _, err := os.Stat(ran); err == nil {
					t.Error("the shell ran the message")
				}
				if got := took(t, dir); strings.Contains(got, ran) {
					t.Errorf("the agent was sent %q", got)
				}
			})
		}
	})
}

func TestAHealthyAgentGetsEveryLongFirstMessageWholeAndOnce(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		if r.k.FirstPrompt != programs.PromptTyped {
			t.Skip("its first message goes in as a reply does")
		}
		r.withAMovingHelper()
		r.d.Timeout, r.d.EnterDelay = 20*time.Second, 200*time.Millisecond
		agent, dir := r.begin(0)
		target := Target{PaneID: r.pane, Session: "keen", RecordPID: agent.PID, RecordStart: agent.Start}
		want := ""
		for i := range 20 {
			text := fmt.Sprintf("round %d: it's \"quoted\", $(false) `false` #{pane_id} ; and 100%%\n", i)
			for n := 0; len(text) < MaxSendBytes-100*(i%2+1); n++ {
				text += fmt.Sprintf("line %d of the task;\n", n)
			}
			r.waits("an empty box", func() bool {
				typed, found := CodexInputText(r.run("capture-pane", "-p", "-e", "-t", r.pane))
				return found && typed == ""
			})
			if err := r.d.TypeFirstMessage(context.Background(), target, text); err != nil {
				t.Fatalf("round %d: %v", i, err)
			}
			want += CleanSendText(text) + "\n"
			r.waits(fmt.Sprintf("took message %d", i), func() bool {
				got, _ := os.ReadFile(filepath.Join(dir, "codex-got"))
				return len(got) >= len(want)
			})
			if got, _ := os.ReadFile(filepath.Join(dir, "codex-got")); string(got) != want {
				t.Fatalf("round %d: it took %d bytes, want %d", i, len(got), len(want))
			}
		}
	})
}

func TestNoQuitKeyGoesToTheShellWhenTheAgentEndsOrStops(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		if !r.k.Quit().Set() {
			t.Skip("Arbor types no quit into it")
		}
		bin, args := r.bin, r.args
		for _, nth := range []int{1, 2} {
			for _, signal := range []string{"KILL", "STOP"} {
				t.Run(fmt.Sprintf("%s before key %d", signal, nth), func(t *testing.T) {
					screens, err := filepath.Abs(filepath.Join("testdata", "opencode"))
					if err != nil {
						t.Fatal(err)
					}
					r := &frontRig{foundShell: newFoundShell(t, "STANDIN_SCREENS="+screens, "STANDIN_START=home-empty-120"), k: r.k, bin: bin, args: args}
					r.d.Timeout = 20 * time.Second
					r.typed("PS1='" + keysPrompt + "'")
					agent, _ := r.begin(0)
					r.waits("ready to quit", func() bool {
						why, ok := r.d.quitCheck(context.Background(), r.pane, r.k.Quit())
						return ok && why == ""
					})
					r.endsBeforeTyping(nth, agent.PID, signal)
					try, _ := r.d.EndFound(context.Background(), "keen", r.pane, agent, r.k)
					want := map[string]string{"KILL": "its program has already ended", "STOP": "it was stopped"}[signal]
					if try.Entered || !strings.HasSuffix(try.Why, ": "+want) {
						t.Errorf("try %+v, want %q", try, want)
					}
					r.shellGotNothing()
				})
			}
		}
	})
}

const quitNotInFrontWords = "not running in front"

func TestNoQuitKeyGoesToAnEditorTheAgentOpened(t *testing.T) {
	stand, err := filepath.Abs(filepath.Join("testdata", "quit-editor-standin.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for nth, typed := range map[int]string{1: "", 2: "/exit"} {
		t.Run(strconv.Itoa(nth), func(t *testing.T) {
			f := newFoundShell(t)
			f.d.Timeout = 20 * time.Second
			dir := t.TempDir()
			f.run("respawn-pane", "-k", "-t", f.pane, "/bin/sh", stand, dir)
			pid, err := f.d.PanePID(context.Background(), f.pane)
			if err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				if why, ok := f.d.quitCheck(context.Background(), f.pane, agyQuit); ok && why == "" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the stand-in is not idle:\n%s", f.run("capture-pane", "-p", "-t", f.pane))
				}
			}
			f.beforeTyping(nth, fmt.Sprintf(`touch '%[1]s/open'
		n=0
		while [ $n -lt 200 ] && [ ! -e '%[1]s/opened' ]; do
			n=$((n + 1))
			sleep 0.05
		done`, dir))
			try := f.d.tryQuit(context.Background(), "keen", f.pane, pid, agyQuit)
			if try.Entered || !strings.Contains(try.Why, quitNotInFrontWords) {
				t.Errorf("try %+v", try)
			}
			time.Sleep(300 * time.Millisecond)
			if _, err := os.Stat(filepath.Join(dir, "opened")); err != nil {
				t.Error("the editor never opened")
			}
			if got, _ := os.ReadFile(filepath.Join(dir, "editor")); len(got) != 0 {
				t.Errorf("the editor got %q", got)
			}
			if got, _ := os.ReadFile(filepath.Join(dir, "agent")); string(got) != typed {
				t.Errorf("the agent got %q, want %q", got, typed)
			}
		})
	}
}
