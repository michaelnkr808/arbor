package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func pastedInto(call []string, pane, text string) bool {
	return len(call) > 6 && call[0] == "set-buffer" && call[1] == "-b" && call[3] == "--" && call[4] == text && call[5] == ";" &&
		slices.ContainsFunc(call[6:], func(arg string) bool {
			return strings.Contains(arg, "paste-buffer -d -b "+call[2]+" -t "+pane)
		})
}

func eachOwnCodex(t *testing.T, run func(t *testing.T, begin func(t *testing.T, bin string) (*frontRig, string), bin string)) {
	t.Helper()
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		if r.k.FirstPrompt != programs.PromptTyped {
			t.Skip("its first message goes in as a reply does")
		}
		k := r.k
		run(t, func(t *testing.T, bin string) (*frontRig, string) {
			t.Helper()
			r := &frontRig{foundShell: newFoundShell(t), k: k, bin: bin}
			r.d.Timeout, r.d.EnterDelay = 20*time.Second, 200*time.Millisecond
			r.run("set-option", "-p", "-t", r.pane, "remain-on-exit", "on")
			dir := r.startsAs(bin)
			r.waits("an empty box", func() bool {
				typed, found := CodexInputText(r.run("capture-pane", "-p", "-e", "-t", r.pane))
				_, err := os.Stat(filepath.Join(dir, "codex.pid"))
				return found && typed == "" && err == nil
			})
			return r, dir
		}, r.bin)
	})
}

func (r *frontRig) ownPID() int {
	r.t.Helper()
	pid, err := r.d.PanePID(context.Background(), r.pane)
	if err != nil {
		r.t.Fatal(err)
	}
	return pid
}

func (r *frontRig) shellTakesOverBefore(nth int, dir string) {
	r.t.Helper()
	next := filepath.Join(dir, "next.sh")
	if err := os.WriteFile(next, []byte("#!/bin/sh\ntouch '"+dir+"/next'\nwhile read -r line; do echo \"got $line\" >> '"+dir+"/next-got'; done\n"), 0o755); err != nil {
		r.t.Fatal(err)
	}
	r.beforeTyping(nth, fmt.Sprintf(`kill -s KILL %[1]d
		'%[2]s' -L '%[3]s' respawn-pane -k -t '%[4]s' '%[5]s'
		n=0
		while [ $n -lt 200 ] && [ ! -e '%[6]s/next' ]; do n=$((n + 1)); sleep 0.05; done`, r.ownPID(), r.d.TmuxBin, r.socket, r.pane, next, dir))
}

func TestNoFirstMessageGoesToWhatFollowsACodexThatWasThePanesOwnProcess(t *testing.T) {
	eachOwnCodex(t, func(t *testing.T, begin func(*testing.T, string) (*frontRig, string), bin string) {
		for name, argv := range map[string]func(int) ([]string, error){
			"found by its command line": nil,
			"named by tmux only":        func(int) ([]string, error) { return []string{"other"}, nil },
		} {
			for nth, when := range map[int]string{1: "before the text", 2: "before Enter"} {
				t.Run(name+", "+when, func(t *testing.T) {
					r, dir := begin(t, bin)
					if argv != nil {
						r.d.ReadArgv = argv
					}
					r.shellTakesOverBefore(nth, dir)
					err := r.d.SendFirstMessage(context.Background(), "keen", "touch nothing", 20*time.Second)
					if err == nil || errors.Is(err, ErrPasteTried) != (nth == 2) || nth == 1 && !errors.Is(err, ErrNotAgent) {
						t.Errorf("err = %v", err)
					}
					if _, err := os.Stat(filepath.Join(dir, "next")); err != nil {
						t.Fatal("no shell took the pane")
					}
					time.Sleep(500 * time.Millisecond)
					if got, err := os.ReadFile(filepath.Join(dir, "next-got")); err == nil {
						t.Errorf("the shell read %q", got)
					}
					if screen := r.run("capture-pane", "-p", "-t", r.pane); strings.Contains(screen, "touch nothing") {
						t.Errorf("the text is in the shell:\n%s", screen)
					}
				})
			}
		}
	})
}

func TestACodexStoppedAsThePanesOwnProcessGetsTheWholeFirstMessageOrARefusal(t *testing.T) {
	eachOwnCodex(t, func(t *testing.T, begin func(*testing.T, string) (*frontRig, string), bin string) {
		for nth, when := range map[int]string{1: "before the text", 2: "before Enter"} {
			t.Run(when, func(t *testing.T) {
				r, dir := begin(t, bin)
				pid := r.ownPID()
				r.beforeTyping(nth, fmt.Sprintf("kill -s STOP -- -%d", pid))
				err := r.d.SendFirstMessage(context.Background(), "keen", "touch nothing", 20*time.Second)
				r.waits("continued by tmux", func() bool {
					job, err := r.d.ReadJob(context.Background(), pid)
					return err == nil && !job.Stopped
				})
				time.Sleep(500 * time.Millisecond)
				got, _ := os.ReadFile(filepath.Join(dir, "codex-got"))
				if want := map[bool]string{true: "touch nothing\n"}[err == nil]; string(got) != want {
					t.Errorf("err = %v, it took %q, want %q", err, got, want)
				}
				if errors.Is(err, ErrPasteTried) != (err != nil && nth == 2) {
					t.Errorf("err = %v", err)
				}
			})
		}
	})
}

func TestAnOrdinaryStartGetsItsWholeFirstMessageOnce(t *testing.T) {
	long := ""
	for i := 0; len(long) < MaxSendBytes-100; i++ {
		long += fmt.Sprintf("line %d of the task;\n", i)
	}
	eachOwnCodex(t, func(t *testing.T, begin func(*testing.T, string) (*frontRig, string), bin string) {
		for name, text := range map[string]string{
			"short":     "read the brief, then start",
			"long":      long,
			"too long":  long + long,
			"signs":     "it's \"quoted\", $(false) `false` $HOME #{pane_id} C:\\new\\ \\; a; b ; 100% {x} ~",
			"semicolon": "-l run a; b;",
			"backslash": "ends in \\",
		} {
			t.Run(name, func(t *testing.T) {
				r, dir := begin(t, bin)
				if err := r.d.SendFirstMessage(context.Background(), "keen", text, 20*time.Second); err != nil {
					t.Fatal(err)
				}
				want := CleanSendText(text) + "\n"
				got := func() string {
					data, _ := os.ReadFile(filepath.Join(dir, "codex-got"))
					return string(data)
				}
				r.waits("took the message", func() bool { return len(got()) >= len(want) })
				time.Sleep(300 * time.Millisecond)
				if got() != want {
					t.Errorf("it took %d bytes %.200q, want %d bytes %.200q", len(got()), got(), len(want), want)
				}
			})
		}
	})
}

func TestAnOrdinaryStartArborCannotReadIsServedWhenTmuxNamesCodex(t *testing.T) {
	eachOwnCodex(t, func(t *testing.T, begin func(*testing.T, string) (*frontRig, string), bin string) {
		r, dir := begin(t, bin)
		r.d.ReadArgv = func(int) ([]string, error) { return []string{"other"}, nil }
		if err := r.d.SendFirstMessage(context.Background(), "keen", "at the start", 20*time.Second); err != nil {
			t.Fatal(err)
		}
		r.waits("took the message", func() bool { return strings.Contains(took(t, dir), "at the start") })
	})
}

func TestNoFirstMessageGoesToAProcessNothingNamesAsCodex(t *testing.T) {
	eachOwnCodex(t, func(t *testing.T, begin func(*testing.T, string) (*frontRig, string), bin string) {
		other := filepath.Join(t.TempDir(), "helper")
		if out, err := exec.Command("cp", bin, other).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		script := filepath.Join(t.TempDir(), "codex")
		if err := os.WriteFile(script, []byte("#!/bin/sh\nexec '"+other+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		r, dir := begin(t, script)
		err := r.d.SendFirstMessage(context.Background(), "keen", "at the start", 20*time.Second)
		if !errors.Is(err, ErrProcessUnread) || errors.Is(err, ErrPasteTried) {
			t.Errorf("err = %v", err)
		}
		time.Sleep(500 * time.Millisecond)
		if got := took(t, dir); strings.Contains(got, "at the start") {
			t.Errorf("it took %q", got)
		}
		if screen := r.run("capture-pane", "-p", "-t", r.pane); strings.Contains(screen, "at the start") {
			t.Errorf("the text went in:\n%s", screen)
		}
	})
}

func TestAnOrdinaryStartsFirstMessageThatFailedOnTheWayMayHaveArrived(t *testing.T) {
	eachOwnCodex(t, func(t *testing.T, begin func(*testing.T, string) (*frontRig, string), bin string) {
		for nth, when := range map[int]string{1: "with the text", 2: "with Enter"} {
			t.Run(when, func(t *testing.T) {
				r, _ := begin(t, bin)
				r.beforeTyping(nth, "exit 1")
				if err := r.d.SendFirstMessage(context.Background(), "keen", "at the start", 20*time.Second); !errors.Is(err, ErrPasteTried) {
					t.Errorf("err = %v", err)
				}
			})
		}
	})
}
