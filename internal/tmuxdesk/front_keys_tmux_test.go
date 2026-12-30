package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	keysPrompt = "keen> "
	slashIdle  = slashTranscript + slashRule + "\n❯ \n" + slashRule + "\n  Sonnet 5.5 · ctx 4%\n"
	slashPlain = slashTranscript + slashRule + "\n❯ /close\n" + slashRule + "\n  Sonnet 5.5 · ctx 4%\n"
)

type keysRig struct {
	*foundShell
	bin    string
	target Target
	log    string
	group  int
}

type keysAgent struct {
	below, tick string
	deaf        bool
	frames      []string
}

func buildFrames(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "claude")
	if out, err := exec.Command("go", "build", "-o", bin, "./testdata/fakeframes").CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in: %v %s", err, out)
	}
	return bin
}

func newKeysRig(t *testing.T, bin string, a keysAgent) *keysRig {
	t.Helper()
	r := &keysRig{foundShell: newFoundShell(t), bin: bin}
	r.d.Timeout, r.d.EnterDelay = 20*time.Second, 200*time.Millisecond
	dir := t.TempDir()
	r.log = filepath.Join(dir, "keys")
	reads := "reads"
	if a.deaf {
		reads = "deaf"
	}
	line := fmt.Sprintf("'%s' '%s' %s %s", bin, r.log, a.tick, reads)
	for i, arg := range a.frames {
		if i%2 == 0 {
			path := filepath.Join(dir, strconv.Itoa(i))
			if err := os.WriteFile(path, []byte(arg), 0o600); err != nil {
				t.Fatal(err)
			}
			arg = path
		}
		line += " '" + arg + "'"
	}
	script := filepath.Join(dir, "run.sh")
	start := script
	if a.below == "its own name in front" {
		line = "exec " + line
	} else {
		start = "'" + shellOf(t, r) + "' " + script
	}
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+line+"\nstty sane\ntrue\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.typed("PS1='" + keysPrompt + "'")
	r.typed(start)
	pid := 0
	for deadline := time.Now().Add(20 * time.Second); pid <= 1; time.Sleep(20 * time.Millisecond) {
		data, _ := os.ReadFile(r.log + ".pid")
		pid, _ = strconv.Atoi(string(data))
		if time.Now().After(deadline) {
			t.Fatalf("the stand-in did not start:\n%s", r.run("capture-pane", "-p", "-t", r.pane))
		}
	}
	group, err := syscall.Getpgid(pid)
	if err != nil || group == r.pid {
		t.Fatalf("group %d of %d: %v", group, pid, err)
	}
	r.group = group
	t.Cleanup(func() { _ = syscall.Kill(-group, syscall.SIGKILL) })
	r.target = Target{PaneID: r.pane, Session: "keen", PID: pid}
	time.Sleep(200 * time.Millisecond)
	front := r.run("display-message", "-p", "-t", r.pane, "#{pane_current_command}")
	if (front == "claude") != (a.below == "its own name in front") {
		t.Fatalf("%q is in front, %s", front, a.below)
	}
	return r
}

func shellOf(t *testing.T, r *keysRig) string {
	t.Helper()
	path, err := exec.LookPath(r.run("display-message", "-p", "-t", r.pane, "#{pane_current_command}"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func (r *keysRig) signalAt(nth int, signal string, after bool) {
	r.t.Helper()
	dir, whom := r.t.TempDir(), strconv.Itoa(r.target.PID)
	if signal == "STOP" {
		whom = "-" + strconv.Itoa(r.group)
	}
	first, last := "", "exec '"+r.d.TmuxBin+"' \"$@\""
	if after {
		first, last = "'"+r.d.TmuxBin+"' \"$@\" || exit\n\t\tsleep 0.3", "exit 0"
	}
	script := fmt.Sprintf(`#!/bin/sh
case "$*" in
*"send-keys -t "*)
	echo key >> '%[1]s/keys'
	if [ "$(wc -l < '%[1]s/keys')" -eq %[2]d ]; then
		%[3]s
		kill -s %[4]s -- %[5]s
		n=0
		while [ $n -lt 200 ]; do
			case "$(ps -o stat= -p %[6]d)" in *+*) break ;; esac
			n=$((n + 1))
			sleep 0.05
		done
		sleep 0.3
		%[7]s
	fi ;;
esac
exec '%[8]s' "$@"
`, dir, nth, first, signal, whom, r.pid, last, r.d.TmuxBin)
	wrapper := filepath.Join(dir, "tmux")
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		r.t.Fatal(err)
	}
	r.d.TmuxBin = wrapper
	r.t.Cleanup(func() {
		if data, _ := os.ReadFile(filepath.Join(dir, "keys")); strings.Count(string(data), "key") < nth {
			r.t.Errorf("only %q keys were tried", data)
		}
	})
}

func (r *keysRig) took() string {
	data, _ := os.ReadFile(r.log)
	return string(data)
}

func (r *keysRig) shellLine(want string) {
	r.t.Helper()
	time.Sleep(300 * time.Millisecond)
	r.run("send-keys", "-t", r.pane, "-l", "QQ")
	time.Sleep(200 * time.Millisecond)
	screen := r.run("capture-pane", "-p", "-t", r.pane)
	rows := strings.Split(strings.TrimRight(screen, " \n"), "\n")
	if last := rows[len(rows)-1]; !strings.HasSuffix(last, keysPrompt+want+"QQ") || strings.Count(screen, strings.TrimSpace(keysPrompt)) != 1 {
		r.t.Errorf("the shell's line is %q, want %q alone; screen:\n%s", last, keysPrompt+want+"QQ", screen)
	}
	r.shellStays()
}

func eachBelow(t *testing.T, run func(t *testing.T, below string)) {
	for _, below := range []string{"its own name in front", "a script with the shell's name in front"} {
		t.Run(below, func(t *testing.T) { run(t, below) })
	}
}

func TestNoKeyOfACommandGoesToTheShellWhenTheAgentEndsOrStops(t *testing.T) {
	bin := buildFrames(t)
	frames := []string{slashIdle, "/close", slashMenu, "\r", slashCompleted, "\r", slashRunning}
	eachBelow(t, func(t *testing.T, below string) {
		for _, c := range []struct {
			when, signal string
			nth          int
			took         string
			is, not      []error
		}{
			{"before the command", "KILL", 1, "", []error{ErrNotAgent}, []error{ErrPasteTried}},
			{"before the command", "STOP", 1, "", []error{ErrNotAgent}, []error{ErrPasteTried}},
			{"before Enter", "KILL", 2, "/close", []error{ErrEndedInBox, ErrPasteTried}, []error{ErrEnterPressed, ErrLeftInBox}},
			{"before Enter", "STOP", 2, "/close", []error{ErrLeftInBox, ErrPasteTried}, []error{ErrEnterPressed}},
			{"between the Enters", "KILL", 3, "/close\r", []error{ErrEnterPressed, ErrEndedWhilePasting}, []error{ErrLeftInBox}},
			{"between the Enters", "STOP", 3, "/close\r", []error{ErrEnterPressed, ErrScreenChanged}, []error{ErrLeftInBox}},
		} {
			t.Run(c.when+" "+c.signal, func(t *testing.T) {
				r := newKeysRig(t, bin, keysAgent{below: below, tick: "1h", frames: frames})
				r.signalAt(c.nth, c.signal, false)
				err := r.d.SlashCommand(context.Background(), r.target, "/close")
				for _, want := range c.is {
					if !errors.Is(err, want) {
						t.Errorf("err = %v, want %v", err, want)
					}
				}
				for _, not := range c.not {
					if errors.Is(err, not) {
						t.Errorf("err = %v is %v", err, not)
					}
				}
				if got := r.took(); got != c.took {
					t.Errorf("the agent took %q, want %q", got, c.took)
				}
				r.shellLine("")
			})
		}
	})
}

func TestAReplySeenInTheBoxIsSaidToBeThereWhenTheAgentEndsOrStopsBeforeItsEnter(t *testing.T) {
	bin := buildFrames(t)
	frames := []string{slashIdle, "hello there", strings.Replace(slashPlain, "/close", "hello there", 1), "\r", slashRunning}
	eachBelow(t, func(t *testing.T, below string) {
		for signal, want := range map[string]error{"KILL": ErrEndedInBox, "STOP": ErrLeftInBox} {
			t.Run(signal, func(t *testing.T) {
				r := newKeysRig(t, bin, keysAgent{below: below, tick: "1h", frames: frames})
				r.signalAt(1, signal, false)
				_, err := r.d.Reply(context.Background(), r.target, ProgramClaude, "hello there")
				if !errors.Is(err, want) || !errors.Is(err, ErrPasteTried) || signal == "STOP" && errors.Is(err, ErrEndedWhilePasting) {
					t.Errorf("err = %v, want %v", err, want)
				}
				if got := r.took(); got != "hello there" {
					t.Errorf("the agent took %q", got)
				}
				r.shellLine("")
			})
		}
	})
}

func TestACommandThatReachedTheShellsLineGetsNoEnterAndIsSaid(t *testing.T) {
	bin := buildFrames(t)
	eachBelow(t, func(t *testing.T, below string) {
		for signal, want := range map[string]error{"KILL": ErrTypedAtShell, "STOP": ErrStoppedAtShell} {
			stopped := signal == "STOP"
			t.Run(signal, func(t *testing.T) {
				r := newKeysRig(t, bin, keysAgent{below: below, tick: "1h", deaf: true, frames: []string{slashIdle}})
				r.signalAt(1, signal, true)
				err := r.d.SlashCommand(context.Background(), r.target, "/close")
				if !errors.Is(err, want) || errors.Is(err, ErrStoppedAtShell) != stopped || !errors.Is(err, ErrPasteTried) || errors.Is(err, ErrLeftInBox) || errors.Is(err, ErrEnterPressed) {
					t.Errorf("err = %v, want %v", err, want)
				}
				r.shellLine("/close")
			})
		}
	})
}

func TestACommandGetsItsEntersOnceThoughTheScreenKeepsChanging(t *testing.T) {
	bin := buildFrames(t)
	eachBelow(t, func(t *testing.T, below string) {
		for name, c := range map[string]struct {
			frames []string
			want   string
		}{
			"two Enters": {[]string{slashIdle, "/close", slashMenu, "\r", slashCompleted, "\r", slashRunning}, "/close\r\r"},
			"one Enter":  {[]string{slashIdle, "/close", slashPlain, "\r", slashRunning}, "/close\r"},
		} {
			t.Run(name, func(t *testing.T) {
				for i := range 5 {
					r := newKeysRig(t, bin, keysAgent{below: below, tick: "60ms", frames: c.frames})
					if err := r.d.SlashCommand(context.Background(), r.target, "/close"); err != nil {
						t.Errorf("round %d: %v", i, err)
					}
					time.Sleep(300 * time.Millisecond)
					if got := r.took(); got != c.want {
						t.Errorf("round %d: the agent took %q, want %q", i, got, c.want)
					}
				}
			})
		}
	})
}

func TestNoKeyOfAStartQuestionGoesToTheShellWhenTheAgentEndsOrStops(t *testing.T) {
	bin := buildFrames(t)
	for name, c := range map[string]struct {
		screens  []string
		key, seq string
	}{
		"trust":     {[]string{claudeTrustOnNo, claudeTrustReal}, "1", "\x1b[A"},
		"Code Mode": {[]string{codeModeAsk, codeModeAskOn}, "2", "\x1b[B"},
	} {
		frames := []string{c.screens[0], c.seq, c.screens[1], "\r", slashIdle}
		n, _ := strconv.Atoi(c.key)
		for _, signal := range []string{"KILL", "STOP"} {
			for nth, took := range map[int]string{1: "", 2: c.seq} {
				t.Run(fmt.Sprintf("%s %s before key %d", name, signal, nth), func(t *testing.T) {
					r := newKeysRig(t, bin, keysAgent{below: "its own name in front", tick: "1h", frames: frames})
					p := r.question()
					r.signalAt(nth, signal, false)
					want, not := ErrNotAgent, ErrArrowSent
					if nth == 2 {
						want, not = not, want
					}
					if label, err := r.d.AnswerChoice(context.Background(), r.target, p, n); !errors.Is(err, want) || errors.Is(err, not) || errors.Is(err, ErrSendTried) {
						t.Errorf("label %q, err %v, want %v", label, err, want)
					}
					if got := r.took(); got != took {
						t.Errorf("the agent took %q, want %q", got, took)
					}
					r.shellLine("")
				})
			}
		}
		t.Run(name+" answered", func(t *testing.T) {
			r := newKeysRig(t, bin, keysAgent{below: "a script with the shell's name in front", tick: "60ms", frames: frames})
			if label, err := r.d.AnswerChoice(context.Background(), r.target, r.question(), n); err != nil || !strings.HasPrefix(label, c.key+" ") {
				t.Errorf("label %q, err %v", label, err)
			}
			time.Sleep(300 * time.Millisecond)
			if got := r.took(); got != c.seq+"\r" {
				t.Errorf("the agent took %q", got)
			}
		})
	}
}

func (r *keysRig) question() Prompt {
	r.t.Helper()
	screen, err := r.d.CapturePaneByID(context.Background(), r.pane, answerLines)
	if err != nil {
		r.t.Fatal(err)
	}
	p := ParsePrompt(screen)
	if !p.Answerable() {
		r.t.Fatalf("no question is read: %+v; screen:\n%s", p, screen)
	}
	p.PaneID = r.pane
	return p
}
