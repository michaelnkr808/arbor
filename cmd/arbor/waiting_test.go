package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func waitingOut(t *testing.T, home string, args ...string) string {
	t.Helper()
	var out, errb bytes.Buffer
	if code := runWaiting(args, home, time.Now(), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	return out.String()
}

func TestWaitingPrintsTheCountAndNothingForZeroMissingOrStale(t *testing.T) {
	home := t.TempDir()
	if got := waitingOut(t, home); got != "" {
		t.Errorf("missing file printed %q", got)
	}
	if got := waitingOut(t, home, "--always"); got != "arbor off\n" {
		t.Errorf("missing file with --always printed %q", got)
	}
	write := func(need int, at time.Time) {
		if err := workspace.WriteWaiting(home, workspace.Waiting{WrittenAt: at, Need: need}); err != nil {
			t.Fatal(err)
		}
	}
	write(2, time.Now())
	if got := waitingOut(t, home); got != "2 need you\n" {
		t.Errorf("printed %q", got)
	}
	write(1, time.Now())
	if got := waitingOut(t, home); got != "1 needs you\n" {
		t.Errorf("printed %q", got)
	}
	_ = workspace.WriteWaiting(home, workspace.Waiting{WrittenAt: time.Now(), Need: 2, Asked: 1})
	if got := waitingOut(t, home); got != "2 need you · 1 asked\n" {
		t.Errorf("printed %q", got)
	}
	_ = workspace.WriteWaiting(home, workspace.Waiting{WrittenAt: time.Now(), Asked: 3})
	if got := waitingOut(t, home); got != "3 asked\n" {
		t.Errorf("printed %q", got)
	}
	if got := waitingOut(t, home, "--always"); got != "3 asked\n" {
		t.Errorf("with --always printed %q", got)
	}
	write(0, time.Now())
	if got := waitingOut(t, home); got != "" {
		t.Errorf("zero printed %q", got)
	}
	if got := waitingOut(t, home, "--always"); got != "0 need you\n" {
		t.Errorf("zero with --always printed %q", got)
	}
	write(4, time.Now().Add(-time.Minute))
	if got := waitingOut(t, home); got != "" {
		t.Errorf("a stale file printed %q", got)
	}
	if got := waitingOut(t, home, "--always"); got != "arbor off\n" {
		t.Errorf("a stale file with --always printed %q", got)
	}
}

func TestWaitingNeverPrintsHashOrEscape(t *testing.T) {
	home := t.TempDir()
	for _, need := range []int{0, 1, 2, 17} {
		_ = workspace.WriteWaiting(home, workspace.Waiting{WrittenAt: time.Now(), Need: need, Asked: need})
		for _, args := range [][]string{nil, {"--always"}} {
			if got := waitingOut(t, home, args...); strings.ContainsAny(got, "#\x1b") {
				t.Errorf("need %d %v printed %q", need, args, got)
			}
		}
	}
}

func TestWaitingRefusesUnknownOptions(t *testing.T) {
	var out, errb bytes.Buffer
	if code := runWaiting([]string{"--wat"}, t.TempDir(), time.Now(), &out, &errb); code != 2 || out.Len() != 0 {
		t.Errorf("code %d out %q", code, out.String())
	}
}

// fakeNext records every tmux command and answers like a tmux with an Arbor
// desk session.
type fakeNext struct {
	cmds     [][]string
	sessions map[string]string // session name to the mark option value
	pane     string            // the pane Arbor runs in and where it says it is
	requests int
	reqErr   error
}

func (f *fakeNext) ops(home string, inTmux bool, now time.Time) nextOps {
	return nextOps{
		Home: home, InTmux: inTmux, Now: func() time.Time { return now },
		Request: func(string, time.Time) error { f.requests++; return f.reqErr },
		Tmux: func(args ...string) (string, error) {
			f.cmds = append(f.cmds, args)
			switch args[0] {
			case "has-session":
				if _, ok := f.sessions[strings.TrimPrefix(args[2], "=")]; ok {
					return "", nil
				}
				return "", errors.New("no session")
			case "show-options":
				return f.sessions[strings.TrimSuffix(strings.TrimPrefix(args[2], "="), ":")] + "\n", nil
			case "-u": // display-message -p, asked with -u so tmux keeps the tab
				if len(args) > 2 && args[1] == "display-message" {
					return f.pane + "\tarbor\t@7\n", nil
				}
				return "", errors.New("unexpected -u command")
			case "display-message":
				return "", nil
			case "switch-client":
				return "", nil
			}
			return "", errors.New("unexpected tmux command " + args[0])
		},
	}
}

func TestNextWithNoRunningArborChangesNothingAndSaysSo(t *testing.T) {
	home := t.TempDir() // no status note
	f := &fakeNext{sessions: map[string]string{"arbor": "1"}}
	var errb bytes.Buffer
	if code := runNext(nil, &errb, f.ops(home, false, time.Now())); code == 0 {
		t.Error("exit 0 although Arbor is not running")
	}
	if !strings.Contains(errb.String(), "not running") || f.requests != 0 || len(f.cmds) != 0 {
		t.Errorf("stderr %q, requests %d, tmux %v", errb.String(), f.requests, f.cmds)
	}
	// From tmux the line goes to tmux's own line, and still nothing is switched.
	f = &fakeNext{sessions: map[string]string{"arbor": "1"}}
	runNext(nil, &errb, f.ops(home, true, time.Now()))
	if len(f.cmds) != 1 || f.cmds[0][0] != "display-message" || f.requests != 0 {
		t.Errorf("tmux commands %v, requests %d", f.cmds, f.requests)
	}
}

func TestNextWhenNobodyWaitsChangesNothing(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	_ = workspace.WriteWaiting(home, workspace.Waiting{WrittenAt: now, Need: 0})
	f := &fakeNext{sessions: map[string]string{"arbor": "1"}}
	var errb bytes.Buffer
	runNext(nil, &errb, f.ops(home, true, now))
	if f.requests != 0 {
		t.Error("asked Arbor although nobody waits")
	}
	for _, c := range f.cmds {
		if c[0] != "display-message" {
			t.Errorf("ran tmux %v", c)
		}
	}
}

func TestNextJumpsWhenOnlyAGuessWaits(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	_ = workspace.WriteWaiting(home, workspace.Waiting{WrittenAt: now, Asked: 1})
	f := &fakeNext{sessions: map[string]string{"arbor": "1"}}
	var errb bytes.Buffer
	if code := runNext(nil, &errb, f.ops(home, true, now)); code != 0 || f.requests != 1 {
		t.Errorf("code %d, requests %d: a guessed question should be visited like W does", code, f.requests)
	}
}

func TestNextAsksArborAndSwitchesTheCallersClientToItsWindow(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	_ = workspace.WriteWaiting(home, workspace.Waiting{WrittenAt: now, Need: 2, Pane: "%3"})
	f := &fakeNext{sessions: map[string]string{"arbor": "1"}, pane: "%3"}
	var errb bytes.Buffer
	if code := runNext(nil, &errb, f.ops(home, true, now)); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if f.requests != 1 {
		t.Errorf("requests = %d", f.requests)
	}
	last := f.cmds[len(f.cmds)-1]
	if strings.Join(last, " ") != "switch-client -t =arbor:@7" {
		t.Errorf("last tmux command %v", last)
	}
	// Only the allowed kinds of tmux command, and none with send-keys.
	for _, c := range f.cmds {
		switch c[0] {
		case "has-session", "show-options", "display-message", "switch-client", "-u":
		default:
			t.Errorf("ran tmux %v", c)
		}
	}
}

func TestNextIgnoresASessionNamedArborThatIsNotArbors(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	_ = workspace.WriteWaiting(home, workspace.Waiting{WrittenAt: now, Need: 1})
	f := &fakeNext{sessions: map[string]string{"arbor": ""}} // no mark
	var errb bytes.Buffer
	runNext(nil, &errb, f.ops(home, true, now))
	for _, c := range f.cmds {
		if c[0] == "switch-client" {
			t.Errorf("switched to a session that is not Arbor's: %v", c)
		}
	}
}

func TestNextRefusesAPaneIdThatIsNotATmuxId(t *testing.T) {
	for _, bad := range []string{"", "x", "%", "%1;kill", "@3", "%-1"} {
		if validPaneID(bad) {
			t.Errorf("%q accepted as a pane id", bad)
		}
	}
	if !validPaneID("%12") || !validWindowID("@3") {
		t.Error("a real id was refused")
	}
}
