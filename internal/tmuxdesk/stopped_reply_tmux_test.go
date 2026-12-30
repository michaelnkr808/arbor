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
)

const shortReply = "hello from arbor, a short reply"

func (r *frontRig) withAMovingHelper() {
	r.t.Helper()
	first := ""
	if r.k.IsGrok() {
		bin := filepath.Join(r.t.TempDir(), r.k.Process())
		if out, err := exec.Command("go", "build", "-o", bin, "../testkit/fakegrok").CombinedOutput(); err != nil {
			r.t.Fatalf("building the stand-in: %v %s", err, out)
		}
		idle, err := filepath.Abs(filepath.Join("testdata", "grok", "idle-empty.txt"))
		if err != nil {
			r.t.Fatal(err)
		}
		r.bin, r.args, first = bin, "", "mkdir \"$HOME\"/.grok && cp '"+idle+"' \"$HOME\"/.grok/screen\n"
	}
	script := filepath.Join(r.t.TempDir(), "moving.sh")
	body := fmt.Sprintf(`#!/bin/sh
cd "$HOME" || exit
%s(
	n=0
	while kill -0 $$ && printf '\0337\033[2;%%dH%%d \0338' $((90 + n %% 2 * 10)) $((n %% 10)); do
		n=$((n + 1))
		sleep 0.06
	done
) &
exec '%s' "$@"
`, first, r.bin)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		r.t.Fatal(err)
	}
	r.bin = script
}

func (r *frontRig) waits(what string, done func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("never %s; screen:\n%s", what, r.run("capture-pane", "-p", "-t", r.pane))
		}
	}
}

func TestAnAgentThatKeepsDrawingAndHasAHelperGetsEveryReply(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		ctx := context.Background()
		r.withAMovingHelper()
		r.d.Timeout, r.d.EnterDelay = 20*time.Second, 200*time.Millisecond
		agent, dir := r.begin(0)
		helpers := 0
		parents, err := r.d.ParentTable(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for pid, parent := range parents {
			if group, err := syscall.Getpgid(pid); parent == agent.PID && err == nil && group == agent.PID {
				helpers++
			}
		}
		if helpers == 0 {
			t.Fatal("the agent has no helper in its process group")
		}
		target := Target{PaneID: r.pane, Session: "keen", RecordPID: agent.PID, RecordStart: agent.Start}
		seen := map[string]bool{}
		for i := range 24 {
			seen[r.run("capture-pane", "-p", "-t", r.pane, "-S", "1", "-E", "1")] = true
			reply := r.d.Reply
			if i%2 == 1 {
				reply = r.d.ReplyMessage
			}
			if _, err := reply(ctx, target, r.k.Program, shortReply); err != nil {
				t.Fatalf("round %d: %v; screen:\n%s", i, err, r.run("capture-pane", "-p", "-t", r.pane))
			}
			r.waits(fmt.Sprintf("took reply %d", i), func() bool { return strings.Count(took(t, dir), shortReply) > i })
			if r.k.IsOpenCode() {
				r.waits("took its Enter", func() bool { return strings.Count(took(t, dir), "enter ") > i })
				r.run("send-keys", "-t", r.pane, "BSpace")
			}
			time.Sleep(150 * time.Millisecond)
			r.waits("idle again", func() bool {
				ready, _ := ReplyReadiness(r.run("capture-pane", "-p", "-t", r.pane), r.k.Program)
				return ready == Ready
			})
			if got := strings.Count(took(t, dir), shortReply); got != i+1 {
				t.Fatalf("round %d: it took %d replies", i, got)
			}
		}
		if len(seen) < 2 {
			t.Errorf("the screen did not move: %v", seen)
		}
	})
}

func TestAReplyToAProgramStoppedAsItIsTypedIsNeverSaidToHaveEnded(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		r.d.Timeout, r.d.EnterDelay = 20*time.Second, 200*time.Millisecond
		last := 0
		for _, c := range []struct {
			when    string
			atShell bool
			reply   func(context.Context, Target, string, string) (bool, error)
			want    []error
		}{
			{"the agent had it", false, r.d.Reply, []error{ErrStoppedWhileTyping, ErrLeftInBox, ErrStoppedAtShell}},
			{"the shell has a reply", true, r.d.Reply, []error{ErrStoppedAtShell, ErrStoppedWhileTyping}},
			{"the shell has a message", true, r.d.ReplyMessage, []error{ErrStoppedAtShell, ErrStoppedWhileTyping}},
		} {
			agent, _ := r.begin(last)
			last = agent.PID
			group, err := syscall.Getpgid(agent.PID)
			if err != nil || group == r.pid {
				t.Fatalf("group %d of %d: %v", group, agent.PID, err)
			}
			t.Cleanup(func() { _ = syscall.Kill(-group, syscall.SIGKILL) })
			ctx := WithAfterPaste(context.Background(), func() {
				time.Sleep(200 * time.Millisecond)
				if err := syscall.Kill(-group, syscall.SIGSTOP); err != nil {
					t.Error(err)
				}
				r.waits("back at the shell", func() bool {
					job, err := r.d.ReadJob(context.Background(), r.pid)
					return err == nil && job.PGID == job.TPGID
				})
				time.Sleep(200 * time.Millisecond)
				if c.atShell {
					r.run("send-keys", "-t", r.pane, "-l", shortReply)
				}
			})
			_, err = c.reply(ctx, Target{PaneID: r.pane, Session: "keen", RecordPID: agent.PID, RecordStart: agent.Start}, r.k.Program, shortReply)
			said := false
			for _, want := range c.want {
				said = said || errors.Is(err, want)
			}
			ended := errors.Is(err, ErrEndedInBox) || errors.Is(err, ErrTypedAtShell) && !errors.Is(err, ErrStoppedAtShell) || errors.Is(err, ErrEndedWhilePasting) && !errors.Is(err, ErrStoppedWhileTyping) && !errors.Is(err, ErrStoppedAtShell)
			if !said || ended || !errors.Is(err, ErrPasteTried) {
				t.Errorf("%s: %v", c.when, err)
			}
			r.shellStays()
			r.run("send-keys", "-t", r.pane, "C-u")
		}
	})
}
