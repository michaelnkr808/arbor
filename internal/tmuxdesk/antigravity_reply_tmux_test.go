package tmuxdesk

import (
	"bytes"
	"context"
	"encoding/json"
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

	"github.com/michaelnkr808/arbor/internal/agycli"
)

// agyRig is a private tmux server with the stand-in Antigravity
// (testdata/fakeagy) on the PATH as agy: a binary named antigravity that
// draws its box between two rules with its status row under it, echoes a
// paste in its box, writes Antigravity's list of each folder's last
// conversation and holds that conversation's file open, as the real one
// does. No real agent program runs.
type agyRig struct {
	t                *testing.T
	d                *Desk
	tmuxPath, socket string
	state, agy, work string
}

func newAgyRig(t *testing.T) *agyRig {
	t.Helper()
	tmuxPath, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	r := &agyRig{t: t, tmuxPath: tmuxPath, socket: fmt.Sprintf("arbor-agyreply-%d", rand.Intn(1_000_000))}
	t.Cleanup(func() { _, _ = r.tmux("kill-server") })
	bin := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "antigravity"), "./testdata/fakeagy")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in antigravity: %v %s", err, out)
	}
	r.state, r.agy, r.work = t.TempDir(), filepath.Join(t.TempDir(), ".gemini", "antigravity-cli"), t.TempDir()
	wrapper := "#!/bin/sh\nSTANDIN_DIR='" + r.state + "' STANDIN_AGY='" + r.agy + "' exec '" + filepath.Join(bin, "antigravity") + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "agy"), []byte(wrapper), 0o755); err != nil {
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

func (r *agyRig) tmux(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, r.tmuxPath, append([]string{"-L", r.socket}, args...)...)
	c.Env = append(cleanEnv(), "TMUX=", "TMUX_PANE=")
	out, err := c.CombinedOutput()
	return string(out), err
}

// screen waits until the pane's screen passes ok, and returns it.
func (r *agyRig) screen(pane string, ok func(string) bool) string {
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

// idle waits until the agent is idle at an empty box: its idle status row
// under a whole box with nothing typed in it, the same on two looks in a row
// (a look can catch the stand-in half way through drawing its screen).
func (r *agyRig) idle(pane string) string {
	r.t.Helper()
	last := ""
	return r.screen(pane, func(s string) bool {
		got, _ := AntigravityReadiness(s)
		lines := cleanLines(s)
		typed, found := AntigravityInputText(r.styled(pane))
		ok := got == Ready && found && typed == "" && strings.HasPrefix(lines[len(lines)-1], antigravityIdleMark)
		same := ok && s == last
		last = s
		if !ok {
			last = ""
		}
		return same
	})
}

func (r *agyRig) lines(name string) []string {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.state, name))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		r.t.Fatal(err)
	}
	data = data[:bytes.LastIndexByte(data, '\n')+1]
	if len(data) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// reply replies to the agent in pane, and fails the test with its screen
// when the reply is refused.
func (r *agyRig) reply(pane, text string) {
	r.t.Helper()
	if _, err := r.d.Reply(context.Background(), Target{PaneID: pane, Session: "ag"}, "agy", text); err != nil {
		out, _ := r.tmux("capture-pane", "-p", "-t", pane)
		r.t.Fatalf("reply %q: %v; the screen:\n%s", text, err, out)
	}
}

// got waits until the stand-in took n messages, and returns them.
func (r *agyRig) got(n int) []string {
	r.t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if got := r.lines("got"); len(got) >= n {
			return got
		}
	}
	return r.lines("got")
}

func (r *agyRig) listed() string {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.agy, "cache", "last_conversations.json"))
	if err != nil {
		return ""
	}
	byFolder := map[string]string{}
	if err := json.Unmarshal(data, &byFolder); err != nil {
		r.t.Fatal(err)
	}
	return byFolder[r.work]
}

func (r *agyRig) began(name string) time.Time {
	r.t.Helper()
	_, _, basic, err := r.d.AllAgentPanes(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	for _, p := range basic {
		if p.Session == name && p.Program == "agy" {
			return p.Created
		}
	}
	r.t.Fatalf("no Antigravity pane %s: %+v", name, basic)
	return time.Time{}
}

func (r *agyRig) learned(pane string, since time.Time, ended []string) string {
	r.t.Helper()
	out, err := r.tmux("display-message", "-p", "-t", pane, "#{pane_pid}")
	if err != nil {
		r.t.Fatalf("the agent's pane: %v %s", err, out)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(out))
	procs, err := agycli.Processes(context.Background())
	if err != nil {
		r.t.Fatalf("listing Antigravity's processes: %v", err)
	}
	return agycli.Learned(r.agy, r.work, since, ended, procs, pid)
}

// A reply lands in Antigravity's box and Enter is pressed once, only after
// the text shows there; a reply longer than the pane is seen in the part of
// the box the pane shows; while it works, nothing is typed.
func TestAReplyToAnAntigravityAgentLandsInItsBoxAndIsSentOnce(t *testing.T) {
	r := newAgyRig(t)
	ctx := context.Background()
	if _, err := r.d.Start(ctx, StartOptions{Program: "agy", Name: "ag", Dir: r.work, Model: "gemini-4-hydrogen-low"}); err != nil {
		t.Fatal(err)
	}
	st := Started{Pane: r.pane("ag")}
	r.idle(st.Pane)
	target := Target{PaneID: st.Pane, Session: "ag"}

	const short = "Please count the files in this folder"
	r.reply(st.Pane, short)
	if got := r.got(1); len(got) != 1 || got[0] != short {
		t.Fatalf("the stand-in got %q", got)
	}
	r.idle(st.Pane)

	long := strings.TrimSpace(strings.Repeat("a long reply that wraps many times in the box ", 40))
	r.reply(st.Pane, long)
	if got := r.got(2); len(got) != 2 || got[1] != long {
		t.Fatalf("the stand-in got %d lines, the last %q", len(got), got[len(got)-1])
	}
	r.idle(st.Pane)

	if err := os.WriteFile(filepath.Join(r.state, "busy"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	screen := r.screen(st.Pane, func(s string) bool { return strings.Contains(s, "esc to cancel") })
	if got, why := ReplyReadiness(screen, "agy"); got != NotReadyWorking || !strings.HasPrefix(why, WorkingWhy) {
		t.Errorf("readiness while working: %v %q", got, why)
	}
	if _, err := r.d.Reply(ctx, target, "agy", "this must not be typed"); err == nil {
		t.Error("a reply went to a working agent")
	}
	if err := os.Remove(filepath.Join(r.state, "busy")); err != nil {
		t.Fatal(err)
	}
	r.idle(st.Pane)
	if got := r.lines("got"); len(got) != 2 || len(r.lines("enters-while-working")) != 0 {
		t.Errorf("after the refusal the stand-in got %q, and Enter while working %q", got, r.lines("enters-while-working"))
	}
	if typed, found := AntigravityInputText(r.styled(st.Pane)); typed != "" || !found {
		t.Errorf("the box after the refusal holds %q (found %v)", typed, found)
	}
}

func (r *agyRig) pane(name string) string {
	r.t.Helper()
	out, err := r.tmux("display-message", "-p", "-t", "="+name+":", "#{pane_id}")
	if err != nil {
		r.t.Fatalf("the pane of %s: %v %s", name, err, out)
	}
	return strings.TrimSpace(out)
}

func (r *agyRig) styled(pane string) string {
	r.t.Helper()
	out, err := r.tmux("capture-pane", "-p", "-e", "-t", pane)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

// The steps of :close on an Antigravity agent, on the desk: the wrap-up is
// typed and answered, the agent is stopped and started again with its model
// and skip flag and no --conversation, and its new conversation is learned
// once it has one, never the old one.
func TestAnAntigravityAgentClosedStartsANewConversationAndNeverLearnsTheOldOne(t *testing.T) {
	r := newAgyRig(t)
	ctx := context.Background()
	const model = "gemini-4-hydrogen-low"
	if _, err := r.d.Start(ctx, StartOptions{Program: "agy", Name: "ag", Dir: r.work, Model: model, SkipPermissions: true}); err != nil {
		t.Fatal(err)
	}
	st := Started{Pane: r.pane("ag")}
	r.idle(st.Pane)
	began := r.began("ag")
	r.reply(st.Pane, "Start on the task")
	r.idle(st.Pane)
	old := r.listed()
	if !agycli.IDShaped(old) || r.learned(st.Pane, began, nil) != old {
		t.Fatalf("the first conversation %q was not learned", old)
	}

	wrapUp := "Arbor's :close: wrap up this session so that a new conversation can pick it up. End with \"Memory:\", \"Git:\", \"Open loops:\": what you saved and where; the commit; what is left, or none."
	r.reply(st.Pane, wrapUp)
	screen := r.idle(st.Pane)
	if answer := AntigravityAnswer(screen); !strings.Contains(answer, "Open loops: none") || strings.Contains(answer, "Start on the task") {
		t.Errorf("the answer on screen: %q", answer)
	}

	if out, err := r.tmux("kill-session", "-t", "=ag"); err != nil {
		t.Fatalf("stopping it: %v %s", err, out)
	}
	again, _, err := r.d.RestoreRecorded(ctx, StartOptions{Program: "agy", Name: "ag", Dir: r.work, Model: model, SkipPermissions: true}, 0)
	if err != nil {
		t.Fatalf("the start again: %v", err)
	}
	r.idle(again.Pane)
	since := r.began("ag")
	if got := r.learned(again.Pane, since, []string{old}); got != "" {
		t.Errorf("before its first message the new agent learned %q", got)
	}
	if got := agycli.Fresh(r.agy, r.work, since.Add(-time.Hour), []string{old}); got != "" {
		t.Errorf("the ended conversation %q is fresh again", got)
	}
	r.reply(again.Pane, "Carry on")
	r.idle(again.Pane)
	now := r.listed()
	if now == old || !agycli.IDShaped(now) {
		t.Fatalf("the new start's conversation is %q (the old one %q)", now, old)
	}
	if got := r.learned(again.Pane, since, []string{old}); got != now {
		t.Errorf("learned %q, want the new conversation %s", got, now)
	}
	args := r.lines("args")
	want := "--dangerously-skip-permissions --model " + model
	if len(args) != 2 || args[0] != want || args[1] != want {
		t.Errorf("the stand-in was started with %q, want %q twice", args, want)
	}
}

// A draft of the person's in Antigravity's box is never sent with a reply:
// the reply is refused before anything is typed, also one long enough that
// the draft would scroll out of sight.
func TestAReplyToAnAntigravityAgentWithADraftInItsBoxTypesNothing(t *testing.T) {
	r := newAgyRig(t)
	ctx := context.Background()
	if _, err := r.d.Start(ctx, StartOptions{Program: "agy", Name: "ag", Dir: r.work}); err != nil {
		t.Fatal(err)
	}
	pane := r.pane("ag")
	r.idle(pane)
	const draft = "half typed draft of mine"
	if out, err := r.tmux("send-keys", "-t", pane, "-l", draft); err != nil {
		t.Fatalf("typing the draft: %v %s", err, out)
	}
	r.screen(pane, func(s string) bool { return strings.Contains(s, draft) })
	target := Target{PaneID: pane, Session: "ag"}
	long := strings.TrimSpace(strings.Repeat("a long reply that would push the draft out of sight ", 40))
	for _, text := range []string{"Please count the files", long} {
		if _, err := r.d.Reply(ctx, target, "agy", text); !errors.Is(err, ErrBoxNotEmpty) {
			t.Errorf("a reply over a draft: %v", err)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if typed, found := AntigravityInputText(r.styled(pane)); typed != noSpace(draft) || !found {
		t.Errorf("the box holds %q (found %v), want only the draft", typed, found)
	}
	if got := r.lines("got"); len(got) != 0 {
		t.Errorf("the stand-in got %q", got)
	}
}
