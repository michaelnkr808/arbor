package scenario

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The everyday flows: open Arbor, start an agent, show it, talk to it,
// answer its questions. Each test asserts the end state on Arbor's screen
// and in tmux.

// Arbor opens on Home, and Enter reaches the list with the project on it.
func TestHomeThenList(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	pane := d.StartArbor("main")
	d.WaitScreen(pane, "Home", onHome)
	s := d.Press(pane, "Enter", "the list", onList)
	if !strings.Contains(s, "proj") {
		t.Errorf("the list does not show the project:\n%s", s)
	}
}

// c starts an agent: its own tmux session runs claude in a new worktree of
// the project, and its row is on the list.
func TestStartAgent(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	a, p, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("no claude runs in session %s\n%s", name, d.Dump())
	}
	if p.Command != "claude" {
		t.Errorf("session %s runs %q, want claude", name, p.Command)
	}
	if !strings.Contains(d.Git(d.Project, "worktree", "list"), a.Cwd) {
		t.Errorf("the agent's folder %s is not a worktree of the project:\n%s", a.Cwd, d.Git(d.Project, "worktree", "list"))
	}
	waitRow(d, pane, name, "idle")
}

// Enter shows the agent beside Arbor; Esc puts it back into its own session.
func TestShowBesideAndPutBack(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	before, _, _ := agentIn(d, name)
	if shown := show(d, pane, name); shown.PID != before.PID {
		t.Fatalf("beside Arbor runs process %d, want the agent's %d", shown.PID, before.PID)
	}
	d.Keys(pane, "Escape")
	d.Wait("the agent back in its own session", Timeout, func() bool {
		a, p, ok := agentIn(d, name)
		return ok && a.PID == before.PID && p.Command == "claude" && len(d.WindowPanes(pane)) == 1
	})
	// Nothing is left behind: the session holds only the agent's pane.
	var inSession []Pane
	for _, p := range d.Panes() {
		if p.Session == name {
			inSession = append(inSession, p)
		}
	}
	if len(inSession) != 1 {
		t.Errorf("session %s has %d panes after the put-back, want 1\n%s", name, len(inSession), d.Dump())
	}
}

// r replies to the agent without opening it.
func TestReply(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	reply(d, pane, name, "hello from the list")
	d.WaitText(pane, "Replied to "+name)
	a, _, _ := agentIn(d, name)
	data, _ := os.ReadFile(transcriptOf(d, a))
	if !strings.Contains(string(data), "hello from the list") {
		t.Errorf("the reply is not in the agent's conversation:\n%s", data)
	}
}

// A permission question is answered from the list with A and a digit.
func TestPermissionAnsweredFromList(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	tellAgent(d, name, "please ask permission to write hello.txt")
	waitRow(d, pane, name, "asks")
	selectRow(d, pane, name)
	answer(d, pane, "1-3", "1")
	d.WaitText(pane, "Answered "+name)
	waitRow(d, pane, name, "idle")
	// The agent publishes "idle" before it redraws its pane, so on a loaded
	// machine the row can say idle a moment before "Allowed" is on the
	// agent's screen: wait for each end state rather than read it once.
	_, p, _ := agentIn(d, name)
	d.WaitText(p.ID, "Allowed")
	d.WaitScreen(pane, "no agent needing you after the answer", func(s string) bool { return !strings.Contains(s, "needs you ·") })
}

// The folder-trust question of a new agent is answered from the list with A
// then 1.
func TestTrustAnsweredFromList(t *testing.T) {
	trustAnsweredFromList(t, (*Desk).AskTrust)
}

// The same with Claude Code 2.1.335's drawing of the question (no numbers,
// "No, exit" first and under the cursor): A then 1 still trusts the folder,
// it does not press Enter on "No, exit".
func TestTrustAnsweredFromListClaude2335(t *testing.T) {
	trustAnsweredFromList(t, (*Desk).AskTrust2335)
}

func trustAnsweredFromList(t *testing.T, ask func(*Desk)) {
	d, pane := open(t)
	ask(d)
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	s := d.Press(pane, "Enter", "the name question", func(s string) bool { return nameLine.MatchString(s) })
	name := nameLine.FindStringSubmatch(s)[1]
	d.Keys(pane, "Enter")
	d.Wait("the trust question in "+name, Timeout, func() bool {
		for _, p := range d.Panes() {
			if p.Session == name && strings.Contains(d.Screen(p.ID), "Yes, I trust this folder") {
				return true
			}
		}
		return false
	})
	selectRow(d, pane, name)
	d.WaitText(pane, "trust")
	answer(d, pane, "1-2", "1")
	d.Wait("the agent to start after the trust answer", Timeout, func() bool {
		_, _, ok := agentIn(d, name)
		return ok
	})
	waitRow(d, pane, name, "idle")
	trusted, _ := os.ReadFile(filepath.Join(d.Home, ".fakeclaude", "trusted"))
	a, _, _ := agentIn(d, name)
	if !slices.Contains(strings.Split(strings.TrimSpace(string(trusted)), "\n"), a.Cwd) {
		t.Errorf("the folder %s was not trusted (trusted: %q)", a.Cwd, trusted)
	}
}

// transcriptOf is where the stand-in keeps the agent's conversation.
func transcriptOf(d *Desk, a Agent) string {
	var b strings.Builder
	for _, c := range a.Cwd {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			b.WriteRune(c)
		default:
			b.WriteByte('-')
		}
	}
	return filepath.Join(d.Home, ".claude", "projects", b.String(), a.SessionID+".jsonl")
}

// answer is A then a digit, the way the owner types it: A, a look at the
// choices, then the digit.
func answer(d *Desk, pane, choices, digit string) {
	d.T.Helper()
	d.Press(pane, "A", "the answer choices", func(s string) bool { return strings.Contains(s, "Press "+choices+" to answer") })
	d.Keys(pane, digit)
}

// The digit typed right after A (as a fast typist does) answers too.
func TestAnswerDigitRightAfterA(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	tellAgent(d, name, "please ask permission to write hello.txt")
	waitRow(d, pane, name, "asks")
	selectRow(d, pane, name)
	d.Press(pane, "A", "the answer choices", func(s string) bool { return strings.Contains(s, "Press 1-3 to answer") })
	d.Keys(pane, "1")
	d.WaitText(pane, "Answered "+name)
}

// An agent that quits by itself (/exit typed in its own pane) leaves no row
// behind and no session.
func TestAgentQuitLeavesNoRow(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	tellAgent(d, name, "/exit")
	d.Wait(name+"'s session to end", Timeout, func() bool { return !d.HasSession(name) })
	d.WaitScreen(pane, "the row of "+name+" to go", func(s string) bool { return rowOf(s, name) == "" })
}

// The cursor stays on an agent just started while its row turns from
// "starting" into the listed agent.
func TestCursorStaysOnNewAgent(t *testing.T) {
	d, pane := open(t)
	startAgent(d, pane)
	second := startAgent(d, pane)
	waitRow(d, pane, second, "idle")
	time.Sleep(3 * time.Second) // a few polls
	if row := rowOf(d.Screen(pane), second); !strings.Contains(row, "▎") {
		t.Errorf("the cursor left %s, the agent just started:\n%s", second, d.Screen(pane))
	}
}

// With an agent shown beside Arbor, ~ puts it back and opens Home; the notice
// saying so is drawn whole, lined up with Home's menu (it once started at the
// window's edge with its first letters cut off).
func TestHomeNoticeWithAnAgentShown(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	show(d, pane, name)
	d.Keys(pane, "~")
	s := d.WaitText(pane, "Put "+name+" back", "take the whole window")
	menu, note := -1, -1
	for _, l := range strings.Split(s, "\n") {
		if i := strings.Index(l, "> agents"); i >= 0 {
			menu = i - 1
		}
		if i := strings.Index(l, "Put "+name+" back"); i >= 0 {
			note = i
		}
	}
	if menu < 0 || note != menu {
		t.Errorf("the notice starts at column %d, Home's menu at %d:\n%s", note, menu, s)
	}
}

// The cursor mark stays on the agent's row after a pause and after a
// :close, in the window that did it and in a second window (a sweep found
// no row marked afterwards; it holds on main, and this keeps it).
func TestCursorStaysAfterPauseAndClose(t *testing.T) {
	d, one := open(t)
	a, _ := ready(d, one)
	b, _ := ready(d, one)
	two := d.StartArbor("second")
	toList(d, two)
	waitRow(d, two, b, "idle")
	marked := func(pane, name, word string) {
		t.Helper()
		if row := waitRow(d, pane, name, word); !strings.Contains(row, "▎") {
			t.Errorf("no cursor mark on %s (%s):\n%s", name, word, d.Screen(pane))
		}
	}
	selectRow(d, one, b)
	selectRow(d, two, b)
	act(d, two, b, "w", "the pause question", func(s string) bool { return strings.Contains(s, "Pause "+b+"?") })
	confirm(d, two, "Pause "+b+"?")
	marked(two, b, "paused")
	marked(one, b, "paused")

	selectRow(d, one, a)
	selectRow(d, two, a)
	closeAgent(d, two, a)
	d.WaitText(two, "Closed "+a)
	marked(two, a, "idle")
	marked(one, a, "idle")
}

// u asks before it writes anything ("Fold NAME into main? y/n"); n leaves
// the agent and its branch as they were. On a branch the owner merged by
// hand, u says so and offers only the cleanup; y stops the agent and
// removes its worktree and branch, and merges nothing.
func TestFoldAsksFirstAndSeesAHandMerge(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	_, p, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("no agent in %s\n%s", name, d.Dump())
	}
	wt := d.Tmux("display-message", "-p", "-t", p.ID, "#{pane_current_path}")
	branch := d.Git(wt, "rev-parse", "--abbrev-ref", "HEAD")
	if err := os.WriteFile(filepath.Join(wt, "work.txt"), []byte("the agent's work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tip := d.Git(wt, "rev-parse", "HEAD")

	act(d, pane, name, "u", "the fold question", func(s string) bool { return strings.Contains(s, "Fold "+name+" into main? y/n") })
	if d.Git(wt, "rev-parse", "HEAD") != tip {
		t.Fatal("u committed before y")
	}
	time.Sleep(700 * time.Millisecond)
	d.Keys(pane, "n")
	d.WaitText(pane, "Not folded")
	if d.Git(wt, "rev-parse", "HEAD") != tip || d.Git(wt, "status", "--porcelain") == "" {
		t.Fatal("n changed the agent's branch")
	}

	// The owner commits and merges the branch by hand.
	d.Git(wt, "add", "-A")
	d.Git(wt, "-c", "user.name=o", "-c", "user.email=o@o", "commit", "-q", "-m", "work")
	d.Git(d.Project, "-c", "user.name=o", "-c", "user.email=o@o", "merge", "-q", "--no-ff", "-m", "by hand", branch)
	mainTip := d.Git(d.Project, "rev-parse", "main")
	act(d, pane, name, "u", "the cleanup question", func(s string) bool { return strings.Contains(s, "merged by hand") })
	confirm(d, pane, "Clean up? y/n")
	d.Wait(name+"'s session to end", Timeout, func() bool { return !d.HasSession(name) })
	d.Wait("the worktree to go", Timeout, func() bool { _, err := os.Stat(wt); return os.IsNotExist(err) })
	if d.Git(d.Project, "rev-parse", "main") != mainTip {
		t.Error("the cleanup merged something")
	}
	d.Wait("the branch "+branch+" to go", Timeout, func() bool { return d.Git(d.Project, "branch", "--list", branch) == "" })
}
