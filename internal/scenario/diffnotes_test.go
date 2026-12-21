package scenario

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Notes on lines of a diff (internal/agentsview/diff_notes.go), on the real
// screen: D shows the agent's diff, Tab gives it the keys, Enter writes a
// note on the line or the range, and Ctrl+S, through real tmux, sends all of
// them to the agent as one message the way a reply goes.

// The first D shows the diff against the fork point when Arbor knows it, and
// against the base branch when not.
var forkWords = regexp.MustCompile(`against the (?:fork point|base branch) \([^)]+\)`)

// notesDiff writes a new file in the agent's worktree, shows the agent's
// diff, and gives the diff the keys. It returns the
// header the notes' message starts with.
func notesDiff(d *Desk, pane, name string) string {
	d.T.Helper()
	a, _, ok := agentIn(d, name)
	if !ok {
		d.T.Fatalf("no agent in %s\n%s", name, d.Dump())
	}
	if err := os.WriteFile(filepath.Join(a.Cwd, "a-notes.txt"), []byte("alpha\nbeta\ngamma\n"), 0o644); err != nil {
		d.T.Fatal(err)
	}
	s := act(d, pane, name, "D", "the diff", func(s string) bool {
		return forkWords.MatchString(s) && strings.Contains(s, "+gamma")
	})
	words := forkWords.FindString(s)
	d.Keys(pane, "Tab")
	d.WaitText(pane, "Ctrl+S send")
	return "from the diff " + words + ":"
}

// writeNote opens the box with Enter on what the cursor is on, waits for it
// to name where, types the lines (Ctrl+J between them) and keeps it.
func writeNote(d *Desk, pane, where string, lines ...string) {
	d.T.Helper()
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Note on a-notes.txt "+where+" (Enter keeps it")
	for i, l := range lines {
		if i > 0 {
			d.Keys(pane, "C-j")
		}
		d.Type(pane, l)
	}
	d.WaitText(pane, lines[len(lines)-1])
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Note kept on a-notes.txt "+where)
}

// waitWhole waits until the agent's transcript holds text, typed or as one
// long paste.
func waitWhole(d *Desk, text string) {
	d.T.Helper()
	d.Wait("the agent's transcript to hold the notes exactly", Timeout, func() bool {
		for _, m := range userMessages(d) {
			if got, ok := pastedContent(m); m == text || ok && got == text {
				return true
			}
		}
		return false
	})
}

// A note on a line and one on a range, the first one changed, Ctrl+S: the
// stand-in agent gets exactly the one message.
func TestDiffNotesOnALineAndARangeArriveAsOneMessage(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	head := notesDiff(d, pane, name)
	writeNote(d, pane, "line 1", "Say what alpha is for.")
	d.Keys(pane, "j", "v", "j")
	writeNote(d, pane, "lines 2-3", "These two go together:", "keep them in this order.")
	d.WaitText(pane, "2 notes ·")
	// Change the first one: N goes to it, Enter opens it with its text.
	d.Keys(pane, "N", "Enter")
	d.WaitText(pane, "Note on a-notes.txt line 1 (Enter keeps it, Esc leaves it):")
	d.Keys(pane, "End")
	d.Type(pane, " Or drop it.")
	d.WaitText(pane, "Or drop it.")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Note changed on a-notes.txt line 1")
	d.Keys(pane, "C-s")
	d.WaitText(pane, "Sent 2 notes to "+name)
	want := "2 notes on your changes, " + head + "\n" +
		"\n" +
		"1. a-notes.txt, line 1\n" +
		"   + alpha\n" +
		"   Note: Say what alpha is for. Or drop it.\n" +
		"\n" +
		"2. a-notes.txt, lines 2-3\n" +
		"   + beta\n" +
		"   + gamma\n" +
		"   Note: These two go together:\n" +
		"   keep them in this order."
	waitWhole(d, want)
	if n := len(userMessages(d)); n != 1 {
		t.Fatalf("%d messages arrived, want 1: %q", n, userMessages(d))
	}
}

func TestDiffNotesForAWorkingAgentAreHeldThenSent(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	job, release := keepBusy(d, pane, name)
	head := notesDiff(d, pane, name)
	writeNote(d, pane, "line 1", "Check this once you are done.")
	d.Keys(pane, "C-s")
	d.WaitText(pane, "Held 1 note for "+name+": it is sent when "+name+" is at rest")
	release()
	want := "1 note on your changes, " + head + "\n" +
		"\n" +
		"1. a-notes.txt, line 1\n" +
		"   + alpha\n" +
		"   Note: Check this once you are done."
	waitWhole(d, want)
	msgs := userMessages(d)
	if len(msgs) != 2 || msgs[0] != job {
		t.Fatalf("messages %q: the notes did not wait for the job", msgs)
	}
}

// openHeldDiff is open with git's diff reads held: a git first on the desk's
// PATH waits, before running a diff, while the file it returns exists (at
// most half a minute), so a test can press keys while a diff is surely
// still being read.
func openHeldDiff(t *testing.T) (*Desk, string, string) {
	t.Helper()
	t.Parallel()
	d := New(t, bins)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir, hold := filepath.Join(d.Root, "heldgit"), filepath.Join(d.Root, "hold-diff")
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do\n" +
		"  if [ \"$a\" = diff ]; then\n" +
		"    i=0\n" +
		"    while [ -e '" + hold + "' ] && [ $i -lt 300 ]; do sleep 0.1; i=$((i+1)); done\n" +
		"    break\n" +
		"  fi\n" +
		"done\n" +
		"exec '" + git + "' \"$@\"\n"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, kv := range d.env {
		if path, ok := strings.CutPrefix(kv, "PATH="); ok {
			d.env = append(d.env, "PATH="+dir+":"+path) // the last PATH is the one programs get
			break
		}
	}
	pane := d.StartArbor("main")
	toList(d, pane)
	return d, pane, hold
}

// The tester's steps on the real screen: D, and Tab at once while the diff
// is still being read, then j, Enter, a note and Enter. Tab gives the diff
// the keys at once: those keys are ignored (the cursor stays, no box opens,
// nothing is sent), and once the diff shows its keys are the notes'.
func TestDiffNotesTabWhileTheDiffIsReadKeepsEveryKeyOffTheList(t *testing.T) {
	d, pane, hold := openHeldDiff(t)
	name := startAgent(d, pane)
	a, _, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("no agent in %s\n%s", name, d.Dump())
	}
	if err := os.WriteFile(filepath.Join(a.Cwd, "a-notes.txt"), []byte("alpha\nbeta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hold, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	act(d, pane, name, "D", "the diff being read", func(s string) bool { return strings.Contains(s, "Reading the diff") })
	d.Keys(pane, "Tab")
	d.WaitText(pane, "Esc or Tab gives the keys back to the list")
	d.Keys(pane, "j", "Enter")
	d.Type(pane, "blind note")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "13 keys ignored; Esc or Tab gives the keys back")
	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	s := d.WaitText(pane, "Ctrl+S send")
	if strings.Contains(s, "Note on") || strings.Contains(s, "1 note ·") || !strings.Contains(s, "+beta") {
		t.Fatalf("keys typed while the diff was read ran:\n%s", s)
	}
	if msgs := userMessages(d); len(msgs) != 0 {
		t.Fatalf("keys typed while the diff was read reached the agent: %q", msgs)
	}
	d.WaitText(pane, "The diff shows; notes are on")
	time.Sleep(400 * time.Millisecond) // the notes came up by themselves: a key counts a moment after they show
	writeNote(d, pane, "line 1", "Now it takes notes.")
	d.WaitText(pane, "1 note ·")
}
