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
	dir := r.t.TempDir()
	if out, err := exec.Command("go", "build", "-o", filepath.Join(dir, "painter"), "./testdata/fakepainter").CombinedOutput(); err != nil {
		r.t.Fatalf("building the helper: %v %s", err, out)
	}
	script := filepath.Join(dir, "moving.sh")
	body := fmt.Sprintf(`#!/bin/sh
cd "$HOME" || exit
%[1]smkfifo '%[2]s/frames' || exit
'%[2]s/painter' < '%[2]s/frames' &
exec '%[3]s' "$@" > '%[2]s/frames'
`, first, dir, r.bin)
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

func (f *foundShell) copyModeBefore(nth int) {
	f.t.Helper()
	dir, tmux := f.t.TempDir(), f.d.TmuxBin
	script := fmt.Sprintf(`#!/bin/sh
case "$*" in
*"send-keys -t "*)
	echo key >> '%[1]s/keys'
	if [ "$(wc -l < '%[1]s/keys')" -eq %[2]d ]; then
		'%[3]s' "$1" "$2" "$3" copy-mode -t '%[4]s'
	fi ;;
esac
exec '%[3]s' "$@"
`, dir, nth, tmux, f.pane)
	f.d.TmuxBin = filepath.Join(dir, "tmux")
	if err := os.WriteFile(f.d.TmuxBin, []byte(script), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (r *keysRig) interrupt(nth int, why error) {
	r.t.Helper()
	if why == ErrPaneInMode {
		r.copyModeBefore(nth)
	} else {
		r.signalAt(nth, "STOP", false)
	}
}

func saysWhyItIsInTheBox(t *testing.T, err, why error, pressed bool) {
	t.Helper()
	other := ErrStoppedInBox
	if errors.Is(why, other) {
		other = ErrPaneInMode
	}
	said := map[error]string{ErrStoppedInBox: "was stopped before Enter was pressed and must be continued first (fg in its pane)", ErrPaneInMode: "in copy mode (press q there)"}[why]
	if !errors.Is(err, why) || errors.Is(err, other) || errors.Is(err, ErrEndedWhilePasting) || errors.Is(err, ErrEnterPressed) != pressed || errors.Is(err, ErrLeftInBox) == pressed || !errors.Is(err, ErrPasteTried) {
		t.Fatalf("%v, want %v, Enter pressed %v", err, why, pressed)
	}
	if text := err.Error(); !strings.Contains(text, said) || strings.Contains(text, "screen changed") || strings.Contains(text, "nothing was typed") {
		t.Errorf("it says %q, want %q", text, said)
	}
}

func TestAReplyLeftInTheBoxSaysTheAgentWasStoppedOrItsPaneIsInCopyMode(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		r.withAMovingHelper()
		r.d.Timeout, r.d.EnterDelay = 20*time.Second, 200*time.Millisecond
		agent, dir := r.begin(0)
		group, err := syscall.Getpgid(agent.PID)
		if err != nil || group == r.pid {
			t.Fatalf("group %d of %d: %v", group, agent.PID, err)
		}
		t.Cleanup(func() { _ = syscall.Kill(-group, syscall.SIGKILL) })
		target := Target{PaneID: r.pane, Session: "keen", RecordPID: agent.PID, RecordStart: agent.Start}
		tmux := r.d.TmuxBin
		for _, why := range []error{ErrPaneInMode, ErrStoppedInBox} {
			keys := &keysRig{foundShell: r.foundShell, target: Target{PaneID: r.pane, Session: "keen", PID: agent.PID}, group: group}
			keys.interrupt(1, why)
			_, err = r.d.Reply(context.Background(), target, r.k.Program, shortReply)
			r.d.TmuxBin = tmux
			saysWhyItIsInTheBox(t, err, why, false)
			if why == ErrPaneInMode {
				r.run("send-keys", "-t", r.pane, "-X", "cancel")
				r.run("send-keys", "-t", r.pane, "Enter")
				r.waits("took its Enter", func() bool { return strings.Contains(took(t, dir), shortReply) })
				if r.k.IsOpenCode() {
					r.run("send-keys", "-t", r.pane, "BSpace")
				}
				r.waits("idle again", func() bool {
					time.Sleep(100 * time.Millisecond)
					ready, _ := ReplyReadiness(r.run("capture-pane", "-p", "-t", r.pane), r.k.Program)
					return ready == Ready
				})
			}
		}
		r.shellStays()
	})
}

func TestTextLeftInClaudesBoxSaysTheAgentWasStoppedOrItsPaneIsInCopyMode(t *testing.T) {
	bin := buildFrames(t)
	command := []string{slashIdle, "/close", slashMenu, "\r", slashCompleted, "\r", slashRunning}
	reply := []string{slashIdle, shortReply, strings.Replace(slashPlain, "/close", shortReply, 1), "\r", slashRunning}
	eachBelow(t, func(t *testing.T, below string) {
		for _, why := range []error{ErrPaneInMode, ErrStoppedInBox} {
			for _, c := range []struct {
				when    string
				nth     int
				frames  []string
				took    string
				pressed bool
			}{
				{"a reply", 1, reply, shortReply, false},
				{"/close, before Enter", 2, command, "/close", false},
				{"/close, between the Enters", 3, command, "/close\r", true},
			} {
				t.Run(fmt.Sprintf("%s, copy mode %v", c.when, why == ErrPaneInMode), func(t *testing.T) {
					r := newKeysRig(t, bin, keysAgent{below: below, tick: "1h", frames: c.frames})
					r.interrupt(c.nth, why)
					var err error
					if c.nth == 1 {
						_, err = r.d.Reply(context.Background(), r.target, ProgramClaude, shortReply)
					} else {
						err = r.d.SlashCommand(context.Background(), r.target, "/close")
					}
					saysWhyItIsInTheBox(t, err, why, c.pressed)
					if got := r.took(); got != c.took {
						t.Errorf("the agent took %q, want %q", got, c.took)
					}
				})
			}
		}
	})
}
