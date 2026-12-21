package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type museRig struct {
	t                *testing.T
	d                *Desk
	tmuxPath, socket string
	state, work      string
}

func newMuseRig(t *testing.T) *museRig {
	t.Helper()
	tmuxPath, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	r := &museRig{t: t, tmuxPath: tmuxPath, socket: fmt.Sprintf("arbor-musereply-%d", rand.Intn(1_000_000))}
	t.Cleanup(func() { _, _ = r.tmux("kill-server") })
	bin := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "muse-standin"), "./testdata/fakemuse")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in muse: %v %s", err, out)
	}
	r.state, r.work = t.TempDir(), t.TempDir()
	wrapper := "#!/bin/sh\nSTANDIN_DIR='" + r.state + "' exec '" + filepath.Join(bin, "muse-standin") + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "muse"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	if out, err := r.tmux("-f", "/dev/null", "new-session", "-d", "-s", "base", "sleep", "300"); err != nil {
		t.Fatalf("starting the server: %v %s", err, out)
	}
	r.d = New()
	r.d.Socket, r.d.TmuxBin = r.socket, tmuxPath
	r.d.Getenv = func(string) string { return "" }
	r.d.Timeout, r.d.StartTimeout = 10*time.Second, 10*time.Second
	return r
}

func (r *museRig) tmux(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, r.tmuxPath, append([]string{"-L", r.socket}, args...)...)
	c.Env = append(cleanEnv(), "TMUX=", "TMUX_PANE=")
	out, err := c.CombinedOutput()
	return string(out), err
}

func (r *museRig) pane(name string) (string, int) {
	r.t.Helper()
	out, err := r.tmux("display-message", "-p", "-t", "="+name+":", "#{pane_id}\t#{pane_pid}")
	if err != nil {
		r.t.Fatalf("the pane of %s: %v %s", name, err, out)
	}
	id, pid, _ := strings.Cut(strings.TrimSpace(out), "\t")
	n, _ := strconv.Atoi(pid)
	return id, n
}

func (r *museRig) screen(pane string, ok func(string) bool) string {
	r.t.Helper()
	last := ""
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		out, err := r.tmux("capture-pane", "-p", "-t", pane)
		if err == nil {
			last = out
			if ok(out) {
				return out
			}
		}
	}
	r.t.Fatalf("the pane never showed what was waited for; last screen:\n%s", last)
	return ""
}

func (r *museRig) idle(pane string) {
	r.t.Helper()
	last := ""
	r.screen(pane, func(s string) bool {
		state, _ := MuseScreen(s)
		same := state == MuseIdle && s == last
		last = s
		if state != MuseIdle {
			last = ""
		}
		return same
	})
}

func (r *museRig) lines(name string) []string {
	data, err := os.ReadFile(filepath.Join(r.state, name))
	if err != nil || len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestAReplyToAMuseCodeAgentIsTypedOnceAndSentOnceOnlyAtAnEmptyBox(t *testing.T) {
	r := newMuseRig(t)
	ctx := context.Background()
	if _, err := r.d.Start(ctx, StartOptions{Program: "muse", Name: "mu", Dir: r.work}); err != nil {
		t.Fatal(err)
	}
	pane, _ := r.pane("mu")
	r.idle(pane)
	target := Target{PaneID: pane, Session: "mu"}
	if _, err := r.d.Reply(ctx, target, "muse", "look at the tests"); err != nil {
		t.Fatalf("reply: %v", err)
	}
	r.screen(pane, func(s string) bool { return len(r.lines("got")) == 1 })
	r.idle(pane)
	if got := r.lines("got"); len(got) != 1 || got[0] != "look at the tests" {
		t.Fatalf("got %q", got)
	}
	long := strings.Repeat("a long reply that wraps in the box ", 6)
	if _, err := r.d.Reply(ctx, target, "muse", long); err != nil {
		t.Fatalf("long reply: %v", err)
	}
	r.screen(pane, func(s string) bool { return len(r.lines("got")) == 2 })
	r.idle(pane)
	if got := r.lines("got"); len(got) != 2 || got[1] != strings.TrimSpace(long) {
		t.Fatalf("got %q", got)
	}
	if err := os.WriteFile(filepath.Join(r.state, "busy"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r.screen(pane, func(s string) bool { st, _ := MuseScreen(s); return st == MuseWorking })
	if _, err := r.d.Reply(ctx, target, "muse", "while it works"); err == nil {
		t.Fatal("a reply went in while it works")
	}
	if err := os.Remove(filepath.Join(r.state, "busy")); err != nil {
		t.Fatal(err)
	}
	r.idle(pane)
	if _, err := r.tmux("send-keys", "-t", pane, "-l", "my draft"); err != nil {
		t.Fatal(err)
	}
	r.screen(pane, func(s string) bool { typed, _ := MuseInputText(s); return typed == "mydraft" })
	if _, err := r.d.Reply(ctx, target, "muse", "over the draft"); !errors.Is(err, ErrBoxNotEmpty) {
		t.Fatalf("a reply over a draft: %v", err)
	}
	if got := r.lines("got"); len(got) != 2 {
		t.Fatalf("got %q", got)
	}
	if got := r.lines("enters-while-working"); len(got) != 0 {
		t.Fatalf("Enter while it worked: %q", got)
	}
}

func TestDeletingAMuseCodeAgentTypesExitOnlyAtAnEmptyBox(t *testing.T) {
	r := newMuseRig(t)
	ctx := context.Background()
	if _, err := r.d.Start(ctx, StartOptions{Program: "muse", Name: "mu", Dir: r.work}); err != nil {
		t.Fatal(err)
	}
	pane, pid := r.pane("mu")
	r.idle(pane)
	q := programs.ByID(programs.IDMuse).Quit()
	if !q.Set() || q.Typed != "/exit" {
		t.Fatalf("quit %+v", q)
	}
	if _, err := r.tmux("send-keys", "-t", pane, "-l", "my draft"); err != nil {
		t.Fatal(err)
	}
	r.screen(pane, func(s string) bool { typed, _ := MuseInputText(s); return typed == "mydraft" })
	if try := r.d.tryQuit(ctx, "mu", pane, pid, q); try.Entered || !strings.Contains(try.Why, "already typed") {
		t.Fatalf("over a draft: %+v", try)
	}
	if _, err := r.tmux("send-keys", "-t", pane, "BSpace", "BSpace", "BSpace", "BSpace", "BSpace", "BSpace", "BSpace", "BSpace"); err != nil {
		t.Fatal(err)
	}
	r.idle(pane)
	try := r.d.tryQuit(ctx, "mu", pane, pid, q)
	if !try.Entered || !try.Quit {
		t.Fatalf("quit %+v", try)
	}
	if got := r.lines("quit"); len(got) != 1 || got[0] != "/exit" {
		t.Fatalf("quit lines %q", got)
	}
	if got := r.lines("got"); len(got) != 0 {
		t.Fatalf("the quit went in as a message: %q", got)
	}
}

func TestDOnAMuseCodeAgentThatMissedItsExitTypesItOnceMore(t *testing.T) {
	r := newMuseRig(t)
	ctx := context.Background()
	if _, err := r.d.Start(ctx, StartOptions{Program: "muse", Name: "mu", Dir: r.work}); err != nil {
		t.Fatal(err)
	}
	pane, pid := r.pane("mu")
	r.idle(pane)
	until := time.Now().Add(3500 * time.Millisecond).UnixMilli()
	if err := os.WriteFile(filepath.Join(r.state, "deaf-until"), []byte(strconv.FormatInt(until, 10)), 0o644); err != nil {
		t.Fatal(err)
	}
	try := r.d.tryQuit(ctx, "mu", pane, pid, programs.ByID(programs.IDMuse).Quit())
	if !try.Entered || !try.Quit {
		t.Fatalf("quit %+v", try)
	}
	if got := r.lines("missed"); len(got) == 0 {
		t.Fatal("the first /exit was not missed, so nothing was tried again")
	}
	if got := r.lines("quit"); len(got) != 1 || got[0] != "/exit" {
		t.Fatalf("quit lines %q", got)
	}
}
