package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func (r *frontRig) stopInFront(pid int) {
	r.t.Helper()
	group, err := syscall.Getpgid(pid)
	if err != nil || group == r.pid {
		r.t.Fatalf("group %d of %d: %v", group, pid, err)
	}
	r.t.Cleanup(func() { _ = syscall.Kill(-group, syscall.SIGKILL) })
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		r.t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	job, err := r.d.ReadJob(context.Background(), pid)
	if err != nil || job.PGID != job.TPGID {
		r.t.Fatalf("the stopped one lost the terminal: %+v %v", job, err)
	}
}

func buildLauncher(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("go", "build", "-o", path, "./testdata/holdfront").CombinedOutput(); err != nil {
		t.Fatalf("building the launcher: %v %s", err, out)
	}
	return path
}

func (r *frontRig) takesOnceContinued(pid int, target Target, dir, text string) {
	r.t.Helper()
	if err := syscall.Kill(pid, syscall.SIGCONT); err != nil {
		r.t.Fatal(err)
	}
	var err error
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(took(r.t, dir), text); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("once continued, it took %q: %v", took(r.t, dir), err)
		}
		if err == nil || !errors.Is(err, ErrPasteTried) {
			_, err = r.d.Reply(context.Background(), target, r.k.Program, text)
		}
	}
}

func TestNothingIsTypedIntoAStoppedProgramThatStillHoldsTheTerminal(t *testing.T) {
	const text = "hello from arbor, a short reply"
	launcher := buildLauncher(t, "holdfront")
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		ctx := context.Background()
		r.bin, r.args = launcher, "'"+r.bin+"' "+r.args
		agent, dir := r.begin(0)
		target := Target{PaneID: r.pane, Session: "keen", RecordPID: agent.PID, RecordStart: agent.Start}
		r.stopInFront(agent.PID)
		if _, err := r.d.Reply(ctx, target, r.k.Program, text); !errors.Is(err, ErrNotAgent) || errors.Is(err, ErrPasteTried) {
			t.Errorf("a reply: %v", err)
		}
		if r.k.IsCodex() {
			if err := r.d.TypeFirstMessage(ctx, target, text); !errors.Is(err, ErrNotAgent) || errors.Is(err, ErrPasteTried) {
				t.Errorf("a first message: %v", err)
			}
		}
		if found, why, err := r.d.FindAgent(ctx, "keen", r.pane, r.k); err != nil || !found.Stopped || why != "its "+r.k.Name+" process is stopped and must be continued first" {
			t.Errorf("found %+v, why %q, %v", found, why, err)
		}
		r.takesOnceContinued(agent.PID, target, dir, "again "+text)
		if got := took(t, dir); strings.Contains(strings.ReplaceAll(got, "again "+text, ""), text) {
			t.Fatalf("once continued, it took %q", got)
		}
		r.shellStays()
	})
}

func TestAStoppedProgramBelowItsWrapperIsNotFound(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		wrapper := filepath.Join(t.TempDir(), r.k.Process())
		if err := os.WriteFile(wrapper, []byte("#!/bin/sh\n'"+r.bin+"' \"$@\"\ntrue\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		r.bin = wrapper
		agent, _ := r.begin(0)
		r.stopInFront(agent.PID)
		if found, why, err := r.d.FindAgent(context.Background(), "keen", r.pane, r.k); err != nil || !found.Stopped || why != "its "+r.k.Name+" process is stopped and must be continued first" {
			t.Errorf("found %+v, why %q, %v", found, why, err)
		}
		r.shellStays()
	})
}

func TestNothingIsTypedIntoAStoppedProgramBelowALauncherThatIsThePanesOwnProcess(t *testing.T) {
	const text = "hello from arbor, a short reply"
	launcher := buildLauncher(t, "node")
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		ctx := context.Background()
		dir := t.TempDir()
		args := []string{"respawn-pane", "-k", "-t", r.pane}
		for name, value := range map[string]string{"HOLDFRONT_SAME_GROUP": "1", "HOME": dir, "STANDIN_DIR": dir, "STANDIN_AGY": dir + "/agy", "STANDIN_LOG": dir + "/keys.log"} {
			args = append(args, "-e", name+"="+value)
		}
		script := filepath.Join(t.TempDir(), r.k.Program)
		if err := os.WriteFile(script, []byte("#!/bin/sh\nexec '"+launcher+"' '"+r.bin+"' "+r.args+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		r.run(append(args, script)...)
		own, err := r.d.PanePID(ctx, r.pane)
		if err != nil {
			t.Fatal(err)
		}
		agent := 0
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
			parents, _ := r.d.ParentTable(ctx)
			for pid, parent := range parents {
				if argv, err := r.d.ReadArgv(pid); parent == own && err == nil && argv[0] == r.bin {
					agent = pid
				}
			}
			screen := r.run("capture-pane", "-p", "-t", r.pane)
			if ready, _ := ReplyReadiness(screen, r.k.Program); ready == Ready && agent > 1 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the stand-in %d is not idle:\n%s", agent, screen)
			}
		}
		bare := Target{PaneID: r.pane, Session: "keen"}
		record := Target{PaneID: r.pane, Session: "keen", RecordPID: own}
		for name, target := range map[string]Target{"no record": bare, "the launcher on record": record} {
			if err := r.d.checkTarget(ctx, target, r.k); err != nil {
				t.Fatalf("running, %s: %v", name, err)
			}
		}
		t.Cleanup(func() { _ = syscall.Kill(agent, syscall.SIGKILL) })
		if err := syscall.Kill(own, syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		if err := r.d.checkTarget(ctx, bare, r.k); err != nil {
			t.Errorf("only its launcher was stopped: %v", err)
		}
		_ = syscall.Kill(own, syscall.SIGCONT)
		if err := syscall.Kill(agent, syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond)
		for name, target := range map[string]Target{"no record": bare, "the launcher on record": record} {
			if _, err := r.d.ReplyMessage(ctx, target, r.k.Program, text); !errors.Is(err, ErrNotAgent) || errors.Is(err, ErrPasteTried) {
				t.Errorf("stopped, %s: %v", name, err)
			}
		}
		if r.k.IsCodex() {
			if err := r.d.TypeFirstMessage(ctx, bare, text); !errors.Is(err, ErrNotAgent) || errors.Is(err, ErrPasteTried) {
				t.Errorf("a first message: %v", err)
			}
		}
		r.takesOnceContinued(agent, bare, dir, "again "+text)
		if got := took(t, dir); strings.Contains(strings.ReplaceAll(got, "again "+text, ""), text) {
			t.Fatalf("once continued, it took %q", got)
		}
	})
}

func TestAStoppedClaudeCodeBelowAScriptOrALauncherIsSaidToBeStopped(t *testing.T) {
	k := programs.ByProgram(ProgramClaude)
	claude := namedSleep(t, "claude")
	launcher := buildLauncher(t, "node")
	script := filepath.Join(t.TempDir(), "wrap.sh")
	if err := os.WriteFile(script, []byte("'"+claude+"' 900\ntrue\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, line := range map[string]string{
		"a script":   "sh '" + script + "'",
		"a launcher": "HOLDFRONT_SAME_GROUP=1 '" + launcher + "' '" + claude + "' 900",
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newFoundShell(t)
			f.typed(line)
			agent := 0
			for deadline := time.Now().Add(10 * time.Second); agent == 0; time.Sleep(50 * time.Millisecond) {
				parents, _ := f.d.ParentTable(ctx)
				for pid := range parents {
					if argv, err := f.d.ReadArgv(pid); err == nil && len(argv) > 0 && argv[0] == claude && HasAncestor(parents, pid, map[int]bool{f.pid: true}) {
						agent = pid
					}
				}
				if time.Now().After(deadline) {
					t.Fatal("the stand-in did not start")
				}
			}
			target := Target{PaneID: f.pane, Session: "keen", PID: agent}
			t.Cleanup(func() { _ = syscall.Kill(agent, syscall.SIGKILL) })
			for _, step := range []struct {
				signal  syscall.Signal
				stopped bool
			}{{syscall.SIGCONT, false}, {syscall.SIGSTOP, true}, {syscall.SIGCONT, false}} {
				if err := syscall.Kill(agent, step.signal); err != nil {
					t.Fatal(err)
				}
				var err error
				for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
					err = f.d.checkTarget(ctx, target, k)
					if step.stopped && errors.Is(err, ErrStoppedInFront) || !step.stopped && err == nil {
						break
					}
					if time.Now().After(deadline) {
						t.Fatalf("after %v: %v", step.signal, err)
					}
				}
				if err := f.d.checkShown(ctx, target, k); err != nil {
					t.Errorf("showing it after %v: %v", step.signal, err)
				}
			}
		})
	}
}
