package tmuxdesk

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	gkParent = "6f1e2d3c-1111-4abc-8def-0123456789ab"
	gkRef    = "0123456789abcdef0123456789abcdef01234567"
)

func grokParentShows(t *testing.T, screen string) {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", "grok", screen+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_CAPTURE", path)
}

func grokCopyOf(t *testing.T) (d *Desk, log, stand string, o StartOptions) {
	t.Helper()
	d, log, stand = grokDesk(t)
	grokParentShows(t, "turn-finished")
	return d, log, stand, StartOptions{Program: "grok", Name: "gb", Dir: t.TempDir(), Model: "grok-4.7", Effort: "high", Fork: &ForkOptions{From: gkParent, Pane: "%2", Worktree: "other-way", Ref: gkRef}}
}

func startedSession(t *testing.T, log string) bool {
	t.Helper()
	return slices.ContainsFunc(calls(t, log), func(c []string) bool { return len(c) > 0 && c[0] == "new-session" })
}

func TestAGrokBuildCopyStartsInAWorktreeOfItsOwnWithNoMessage(t *testing.T) {
	t.Setenv("GROK_HOME", "/other/grok")
	d, log, stand, o := grokCopyOf(t)
	st, err := d.StartRecorded(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	at := slices.Index(args, stand)
	want := []string{"--worktree=other-way", "--worktree-ref=" + gkRef, "--resume", gkParent, "--model", "grok-4.7", "--reasoning-effort", "high"}
	if at < 0 || !slices.Equal(args[at+1:], want) || !slices.Contains(args, "GROK_HOME=/other/grok") {
		t.Errorf("args %q, want %q", args, want)
	}
	if st.SessionID != "" {
		t.Errorf("the copy got the id %q, which Grok Build did not give", st.SessionID)
	}
	for _, c := range calls(t, log) {
		if len(c) > 0 && (c[0] == "send-keys" || c[0] == "paste-buffer" || strings.HasPrefix(c[0], "kill")) {
			t.Errorf("the old agent was touched: %q", c)
		}
	}
}

func TestAGrokBuildCopyThatMayNotStartStartsNothing(t *testing.T) {
	for name, change := range map[string]func(*StartOptions){
		"an id for the copy":  func(o *StartOptions) { o.SessionID = "7a1e2d3c-1111-4abc-8def-0123456789ab" },
		"a resume with it":    func(o *StartOptions) { o.Resume = gkParent },
		"not a Grok session":  func(o *StartOptions) { o.Fork.From = "latest" },
		"no pane to look at":  func(o *StartOptions) { o.Fork.Pane = "" },
		"an identity again":   func(o *StartOptions) { o.Args = []string{"you are the tester"} },
		"a message":           func(o *StartOptions) { o.Fork.Instruction = "go" },
		"no name":             func(o *StartOptions) { o.Fork.Worktree = "" },
		"a name with a path":  func(o *StartOptions) { o.Fork.Worktree = "../other-way" },
		"a name like a flag":  func(o *StartOptions) { o.Fork.Worktree = "-f" },
		"no commit":           func(o *StartOptions) { o.Fork.Ref = "" },
		"a branch for commit": func(o *StartOptions) { o.Fork.Ref = "main" },
		"it moved on":         func(o *StartOptions) { o.Fork.Still = func() string { return "it moved on" } },
	} {
		d, log, _, o := grokCopyOf(t)
		change(&o)
		if _, err := d.StartRecorded(context.Background(), o); err == nil || startedSession(t, log) {
			t.Errorf("%s: err %v", name, err)
		}
	}
	d, log, _, o := grokCopyOf(t)
	grokParentShows(t, "turn-thinking")
	_, err := d.StartRecorded(context.Background(), o)
	if want := "The Grok Build agent it branches from is working right now, so its session is not copied; branch it once it is idle"; err == nil || err.Error() != want || !StartedNothing(err) || startedSession(t, log) {
		t.Errorf("a working parent: %v", err)
	}
}

func TestAnInstructionThatIsTypedIsCheckedAsAReplyIs(t *testing.T) {
	for text, ok := range map[string]bool{"try the other way": true, "- a list": true, "": false, "/exit": false, "!ls": false, "a\x00b": false, strings.Repeat("a", maxInstruction+1): false} {
		if _, err := CheckTypedInstruction("grok", text); (err == nil) != ok {
			t.Errorf("%.20q: %v", text, err)
		}
	}
}

func TestAProgramWhoseScreenArborCannotReadIsNotTakenForIdle(t *testing.T) {
	d, _, _, _ := grokCopyOf(t)
	for _, k := range programs.All() {
		_, readable := NotIdle(k, "")
		if readable != (notIdleReaders[k.ID] != nil) {
			t.Errorf("%s: readable %v", k.Name, readable)
		}
		if why := d.parentBusy(context.Background(), k, "%2"); !readable && !strings.Contains(why, "can't tell from "+k.Name+"'s screen whether it is idle") {
			t.Errorf("%s: %q", k.Name, why)
		}
	}
}
