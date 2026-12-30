package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const thenReads = "touch \"$HOME/ended\"\nstty sane\nwhile read -r line; do echo \"got $line\" >> \"$HOME/wrapper-got\"; done\nsleep 60\n"

func endsAgentIn(dir string) string {
	return fmt.Sprintf(`
		pid="$(cat '%[1]s/codex.pid')"
		await() { n=0; while [ $n -lt 200 ] && [ ! -e "$1" ]; do n=$((n + 1)); sleep 0.05; done; }
		kill -s USR1 "$pid"
		await '%[1]s/codex.held'
		kill -s KILL "$pid"
		await '%[1]s/ended'
		sleep 0.3`, dir)
}

func TestAFirstMessageNeverReachesTheWrapperWhenTheAgentEndsAsArborTypes(t *testing.T) {
	launcher := buildLauncher(t, "node")
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		if r.k.FirstPrompt != programs.PromptTyped {
			t.Skip("its first message goes in as a reply does")
		}
		bin := r.bin
		for name, script := range map[string]string{
			"a wrapper":                  "#!/bin/sh\n'" + bin + "' \"$@\"\n" + thenReads,
			"a wrapper with job control": "#!/bin/bash\nset -m\n'" + bin + "' \"$@\"\n" + thenReads,
			"a wrapper and a launcher":   "#!/bin/sh\n'" + launcher + "' '" + bin + "' \"$@\"\n" + thenReads,
		} {
			for when, tried := range map[string]bool{"before the text": false, "before Enter": true} {
				t.Run(name+", "+when, func(t *testing.T) {
					r := &frontRig{foundShell: newFoundShell(t), k: r.k, bin: bin}
					r.d.Timeout = 30 * time.Second
					dir := r.startsAs(r.wrapped(script), "HOLDFRONT_SAME_GROUP=1")
					r.waits("an empty box", func() bool {
						typed, found := CodexInputText(r.run("capture-pane", "-p", "-e", "-t", r.pane))
						_, err := os.Stat(filepath.Join(dir, "codex.pid"))
						return found && typed == "" && err == nil
					})
					ctx := context.Background()
					if tried {
						r.beforeTyping(2, endsAgentIn(dir))
					} else {
						ctx = WithBeforePaste(ctx, func() error {
							out, err := exec.Command("sh", "-c", endsAgentIn(dir)).CombinedOutput()
							if err != nil {
								return fmt.Errorf("%w: %s", err, out)
							}
							return nil
						})
					}
					err := r.d.SendFirstMessage(ctx, "keen", "touch nothing", 20*time.Second)
					if err == nil || errors.Is(err, ErrPasteTried) != tried || !tried && !errors.Is(err, ErrNotAgent) {
						t.Errorf("err = %v", err)
					}
					if _, err := os.Stat(filepath.Join(dir, "ended")); err != nil {
						t.Fatal("the agent never ended")
					}
					time.Sleep(500 * time.Millisecond)
					if got, err := os.ReadFile(filepath.Join(dir, "wrapper-got")); err == nil {
						t.Errorf("the wrapper read %q", got)
					}
					if screen := r.run("capture-pane", "-p", "-t", r.pane); !tried && strings.Contains(screen, "touch nothing") {
						t.Errorf("the text went in:\n%s", screen)
					}
				})
			}
		}
	})
}

func (r *frontRig) beginsWrapped() (FoundAgent, string, Target) {
	r.t.Helper()
	r.d.Timeout = 20 * time.Second
	r.bin = r.wrapped(fmt.Sprintf(childScript, r.bin))
	agent, dir := r.begin(0)
	return agent, dir, Target{PaneID: r.pane, Session: "keen"}
}

func TestAnAgentBehindAWrapperArborCannotReadIsNotSaidToBeGone(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		agent, _, target := r.beginsWrapped()
		table, argv, job := r.d.ReadProcessTable, r.d.ReadArgv, r.d.ReadJob
		slow := errors.New("ps timed out")
		for name, fail := range map[string]func(){
			"the process table": func() { r.d.ReadProcessTable = func(context.Context) (map[int]int, error) { return nil, slow } },
			"an empty table":    func() { r.d.ReadProcessTable = func(context.Context) (map[int]int, error) { return nil, nil } },
			"its command line":  func() { r.d.ReadArgv = func(int) ([]string, error) { return nil, slow } },
			"its terminal":      func() { r.d.ReadJob = func(context.Context, int) (Job, error) { return Job{}, slow } },
			"only the agent's own terminal": func() {
				r.d.ReadJob = func(ctx context.Context, pid int) (Job, error) {
					if pid == agent.PID {
						return Job{}, slow
					}
					return job(ctx, pid)
				}
			},
		} {
			fail()
			if err := r.d.checkTarget(context.Background(), target, r.k); !errors.Is(err, ErrProcessUnread) {
				t.Errorf("%s: %v", name, err)
			}
			r.d.ReadProcessTable, r.d.ReadArgv, r.d.ReadJob = table, argv, job
		}
		if err := r.d.checkTarget(context.Background(), target, r.k); err != nil {
			t.Errorf("read again: %v", err)
		}
	})
}

func TestAStoppedAgentBehindAWrapperIsRefusedWhenOnlyTheFirstReadSaysSo(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		agent, _, target := r.beginsWrapped()
		if err := syscall.Kill(agent.PID, syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = syscall.Kill(agent.PID, syscall.SIGCONT) })
		job, reads := r.d.ReadJob, 0
		r.waits("stopped", func() bool {
			got, err := job(context.Background(), agent.PID)
			return err == nil && got.Stopped
		})
		r.d.ReadJob = func(ctx context.Context, pid int) (Job, error) {
			if pid == agent.PID {
				if reads++; reads > 1 {
					return Job{}, errors.New("ps timed out")
				}
			}
			return job(ctx, pid)
		}
		if err := r.d.checkTarget(context.Background(), target, r.k); !errors.Is(err, ErrStoppedInFront) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestAFirstMessageIsNotTypedWhenTheProcessesBelowAWrapperCannotBeRead(t *testing.T) {
	slow := errors.New("ps timed out")
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		if r.k.FirstPrompt != programs.PromptTyped {
			t.Skip("its first message goes in as a reply does")
		}
		bin := r.bin
		for name, fail := range map[string]func(d *Desk){
			"the process table": func(d *Desk) {
				d.ReadProcessTable = func(context.Context) (map[int]int, error) { return nil, slow }
			},
			"the command lines": func(d *Desk) { d.ReadArgv = func(int) ([]string, error) { return nil, slow } },
			"the terminal":      func(d *Desk) { d.ReadJob = func(context.Context, int) (Job, error) { return Job{}, slow } },
		} {
			t.Run(name, func(t *testing.T) {
				r := &frontRig{foundShell: newFoundShell(t), k: r.k, bin: bin}
				r.d.Timeout = 30 * time.Second
				dir := r.startsAs(r.wrapped("#!/bin/bash\nset -m\n'" + bin + "' \"$@\"\n" + thenReads))
				r.waits("an empty box", func() bool {
					typed, found := CodexInputText(r.run("capture-pane", "-p", "-e", "-t", r.pane))
					_, err := os.Stat(filepath.Join(dir, "codex.pid"))
					return found && typed == "" && err == nil
				})
				fail(r.d)
				ctx := WithBeforePaste(context.Background(), func() error {
					return exec.Command("sh", "-c", endsAgentIn(dir)).Run()
				})
				if err := r.d.SendFirstMessage(ctx, "keen", "touch nothing", 20*time.Second); !errors.Is(err, ErrProcessUnread) || errors.Is(err, ErrPasteTried) {
					t.Errorf("err = %v", err)
				}
				time.Sleep(500 * time.Millisecond)
				if got, err := os.ReadFile(filepath.Join(dir, "wrapper-got")); err == nil {
					t.Errorf("the wrapper read %q", got)
				}
			})
		}
	})
}
