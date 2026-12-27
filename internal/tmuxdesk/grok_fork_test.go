package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	gkParent   = "6f1e2d3c-1111-4abc-8def-0123456789ab"
	gkForkHelp = "Options:\n  -s, --session-id <ID>  Names a new session, or with --resume and --fork-session the copy\n      --fork-session     Copy the resumed session\n"
	gkOldHelp  = "Options:\n  -s, --session-id <ID>  Names a new session (a later --fork-session is not here yet)\n  -r, --resume [<ID>]    Resume a session\n"
)

func grokForkDesk(t *testing.T, help string) (d *Desk, log, stand, runs string) {
	t.Helper()
	d, log, stand = grokDesk(t)
	runs = filepath.Join(t.TempDir(), "grok.log")
	script := "#!/bin/sh\necho \"$*\" >> \"$GK_LOG\"\n[ \"$1\" = --help ] || exit 9\ncat \"$GK_HELP\"\n"
	if help == "" {
		script = "#!/bin/sh\necho \"$*\" >> \"$GK_LOG\"\necho 'no such option' >&2\nexit 2\n"
	}
	if err := os.WriteFile(stand, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GK_LOG", runs)
	t.Setenv("GK_HELP", writeFile(t, help))
	grokParentShows(t, "turn-finished")
	return d, log, stand, runs
}

func grokParentShows(t *testing.T, screen string) {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", "grok", screen+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_CAPTURE", path)
}

func grokFork(dir, instruction string) StartOptions {
	return StartOptions{Program: "grok", Name: "gb", Dir: dir, Model: "grok-4.7", Effort: "high", Fork: &ForkOptions{From: gkParent, Instruction: instruction, Pane: "%2"}}
}

func startedSession(t *testing.T, log string) bool {
	t.Helper()
	return slices.ContainsFunc(calls(t, log), func(c []string) bool { return len(c) > 0 && c[0] == "new-session" })
}

func TestAGrokBuildBranchCopiesTheSessionInItsOwnStart(t *testing.T) {
	d, log, stand, runs := grokForkDesk(t, gkForkHelp)
	const say = "try \"the other\" way; it's $HOME, `id` & #{pane_id} @x"
	st, err := d.StartRecorded(context.Background(), grokFork(t.TempDir(), say))
	if err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	at := slices.Index(args, stand)
	want := []string{"--resume", gkParent, "--fork-session", "--model", "grok-4.7", "--reasoning-effort", "high", "--", say}
	if at < 0 || !slices.Equal(args[at+1:], want) {
		t.Errorf("args %q, want %q", args, want)
	}
	if st.SessionID != "" {
		t.Errorf("the copy got the id %q, which Grok Build did not give", st.SessionID)
	}
	ran, _ := os.ReadFile(runs)
	if string(ran) != "--help\n" {
		t.Errorf("grok ran as %q before the start", ran)
	}
	for _, c := range calls(t, log) {
		if len(c) > 0 && (c[0] == "send-keys" || c[0] == "paste-buffer" || strings.HasPrefix(c[0], "kill")) {
			t.Errorf("the old agent was touched: %q", c)
		}
	}
}

func TestAGrokBuildBranchThatCannotCopyStartsNothing(t *testing.T) {
	for name, c := range map[string]struct {
		help, screen, want string
	}{
		"an older Grok Build": {gkOldHelp, "turn-finished", "this Grok Build can't copy a session: its help does not list --fork-session, so nothing was started; update Grok Build, then branch again"},
		"no help":             {"", "turn-finished", "Arbor could not read Grok Build's help to see whether it can copy a session, so nothing was started: exit status 2: no such option"},
		"a working parent":    {gkForkHelp, "turn-thinking", "The Grok Build agent it branches from is working right now, so its session is not copied; branch it once it is idle"},
	} {
		t.Run(name, func(t *testing.T) {
			d, log, _, _ := grokForkDesk(t, c.help)
			grokParentShows(t, c.screen)
			_, err := d.StartRecorded(context.Background(), grokFork(t.TempDir(), "go"))
			if err == nil || err.Error() != c.want || !StartedNothing(err) {
				t.Errorf("err %v, want %q", err, c.want)
			}
			if startedSession(t, log) {
				t.Error("a session was started")
			}
		})
	}
}

func TestAGrokBuildBranchIsNeverGivenAnIDOfArbors(t *testing.T) {
	for name, change := range map[string]func(*StartOptions){
		"an id for the copy":  func(o *StartOptions) { o.SessionID = "7a1e2d3c-1111-4abc-8def-0123456789ab" },
		"a resume with it":    func(o *StartOptions) { o.Resume = gkParent },
		"not a Grok session":  func(o *StartOptions) { o.Fork.From = "latest" },
		"no pane to look at":  func(o *StartOptions) { o.Fork.Pane = "" },
		"an identity again":   func(o *StartOptions) { o.Args = []string{"you are the tester"} },
		"an instruction flag": func(o *StartOptions) { o.Fork.Instruction = "--always-approve" },
	} {
		d, log, _, _ := grokForkDesk(t, gkForkHelp)
		o := grokFork(t.TempDir(), "go")
		change(&o)
		if _, err := d.StartRecorded(context.Background(), o); err == nil || startedSession(t, log) {
			t.Errorf("%s: err %v", name, err)
		}
	}
}

func TestAForkGetsItsWholeStartTimeAfterTheHelpIsRead(t *testing.T) {
	d, log, stand, _ := grokForkDesk(t, gkForkHelp)
	d.StartTimeout = 3 * time.Second
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nsleep 4\ncat \"$GK_HELP\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := d.StartRecorded(context.Background(), grokFork(t.TempDir(), "go")); err != nil || !startedSession(t, log) {
		t.Errorf("err %v", err)
	}
}
