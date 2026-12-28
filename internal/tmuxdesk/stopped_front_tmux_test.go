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

func TestNothingIsTypedIntoAStoppedProgramThatStillHoldsTheTerminal(t *testing.T) {
	const text = "hello from arbor, a short reply"
	launcher := filepath.Join(t.TempDir(), "holdfront")
	if out, err := exec.Command("go", "build", "-o", launcher, "./testdata/holdfront").CombinedOutput(); err != nil {
		t.Fatalf("building the launcher: %v %s", err, out)
	}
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
		if found, why, err := r.d.FindAgent(ctx, "keen", r.pane, r.k); err != nil || why != "no "+r.k.Name+" process runs in its pane now" {
			t.Errorf("found %+v, why %q, %v", found, why, err)
		}
		if err := syscall.Kill(agent.PID, syscall.SIGCONT); err != nil {
			t.Fatal(err)
		}
		time.Sleep(500 * time.Millisecond)
		if got := took(t, dir); strings.Contains(got, text) {
			t.Fatalf("once continued, it took %q", got)
		}
		_, err := r.d.Reply(ctx, target, r.k.Program, text)
		for deadline := time.Now().Add(5 * time.Second); !strings.Contains(took(t, dir), text); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("once continued, it took %q: %v", took(t, dir), err)
			}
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
		if found, why, err := r.d.FindAgent(context.Background(), "keen", r.pane, r.k); err != nil || why != "no "+r.k.Name+" process runs in its pane now" {
			t.Errorf("found %+v, why %q, %v", found, why, err)
		}
		r.shellStays()
	})
}
