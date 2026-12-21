package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Agents started by hand, outside Arbor, that :close and :restart refused.

// chromeStarts counts the stand-in's interactive starts that got --chrome.
func chromeStarts(d *Desk) int {
	n := 0
	for _, l := range strings.Split(d.Calls(), "\n") {
		if _, args, ok := strings.Cut(l, " :: "); ok && strings.Contains(" "+args+" ", " --chrome ") {
			n++
		}
	}
	return n
}

// "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 claude --chrome --name my-agent
// --settings '{"env":{...":"0"}}'" typed in a tmux session: :restart said "it
// was started with --chrome, which Arbor can't pass on", and dropped the
// --settings, so Code Mode would have come back on. Now --chrome and the
// setting are carried over as the agent's extra flags, through :restart and
// then :close of the agent Arbor started again.
func TestAHandStartedAgentKeepsChromeAndCodeModeOff(t *testing.T) {
	d, pane := open(t)
	settings := filepath.Join(d.Home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"1"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	d.Tmux("new-session", "-d", "-s", "my-agent", "-c", d.Project, "--",
		"env", "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0", "claude", "--chrome", "--name", "my-agent",
		"--settings", `{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"0"}}`)
	waitCodeModeOff(d, "the start by hand", 1)
	waitRow(d, pane, "my-agent", "idle")
	reply(d, pane, "my-agent", "first message for my-agent")
	old, _, _ := agentIn(d, "my-agent")

	selectRow(d, pane, "my-agent")
	commandUntil(d, pane, "restart my-agent", "y/n")
	confirm(d, pane, "y/n")
	old = waitSameConversation(d, "my-agent", old)
	waitCodeModeOff(d, "after :restart", 2)
	if got := chromeStarts(d); got != 2 {
		t.Errorf("after :restart: %d starts with --chrome, want 2\n%s", got, d.Calls())
	}
	waitRow(d, pane, "my-agent", "idle")
	selectRow(d, pane, "my-agent")
	d.WaitText(pane, "Extra flags: CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 --chrome")
	// Right after the restart, Arbor's list may still hold the old process's
	// outside record for a poll; :close then says it can't read its card. The
	// owner would try again, and so does the test.
	for start := time.Now(); ; {
		command(d, pane, "close")
		var s string
		d.Wait("the close question", Timeout, func() bool {
			s = d.Screen(pane)
			return strings.Contains(s, "Close my-agent?") || strings.Contains(s, "card any more") || strings.Contains(s, "just restarted") || strings.Contains(s, busyNote)
		})
		if strings.Contains(s, "Close my-agent?") {
			break
		}
		if time.Since(start) > Timeout {
			t.Fatalf(":close kept refusing\n%s", d.Dump())
		}
		time.Sleep(time.Second)
	}
	confirm(d, pane, "Close my-agent?")
	waitNewConversation(d, "my-agent", old)
	waitCodeModeOff(d, "after :close", 3)
	if got := chromeStarts(d); got != 3 {
		t.Errorf("after :close: %d starts with --chrome, want 3\n%s", got, d.Calls())
	}
	waitRow(d, pane, "my-agent", "idle")
	noCopies(d, "my-agent")
}

// lab-experiment: another agent started it again through a
// script (a shell, then "sh launch.sh", then claude) with Arbor's own command
// line and the prompt file Arbor composes for it, in a tmux session with no
// @arbor-project mark. :close said "Arbor did not start lab-experiment". The
// prompt file in Arbor's projects/<id>/prompts folder, composed for this very
// name, proves the project: :close takes it.
func TestAnUntaggedAgentWithArborsPromptFileCloses(t *testing.T) {
	d, pane := open(t)
	p, ok, err := workspace.Open(d.ArborHome).ProjectFor(d.Project)
	if err != nil || !ok {
		t.Fatalf("no project for %s: %v", d.Project, err)
	}
	prompt := workspace.Open(d.ArborHome).BriefPromptPath(p.ID, "lab-experiment")
	if err := os.MkdirAll(filepath.Dir(prompt), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prompt, []byte("You run the experiment.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	launch := filepath.Join(d.Root, "launch-lab-experiment.sh")
	script := "claude --permission-mode auto --model opus --append-system-prompt-file " + prompt +
		" --settings '{\"statusLine\":{\"type\":\"command\",\"command\":\"true\"}}' --name lab-experiment --effort high\necho launch done\n"
	if err := os.WriteFile(launch, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	shell := d.Tmux("new-session", "-d", "-s", "lab-experiment", "-c", d.Project, "-P", "-F", "#{pane_id}",
		"exec bash --norc --noprofile -i")
	d.WaitScreen(shell, "the shell's prompt", func(s string) bool { return strings.Contains(s, "$") })
	d.Type(shell, "sh "+launch)
	d.Keys(shell, "Enter")
	d.Wait("lab-experiment to run", Timeout, func() bool { _, _, ok := agentIn(d, "lab-experiment"); return ok })
	if mark, err := d.TmuxErr("show-options", "-v", "-t", "=lab-experiment:", "@arbor-project"); err == nil && strings.TrimSpace(mark) != "" {
		t.Fatalf("the session has a mark %q; the bug needs none", mark)
	}
	waitRow(d, pane, "lab-experiment", "idle")
	reply(d, pane, "lab-experiment", "first message for lab-experiment")
	old, _, _ := agentIn(d, "lab-experiment")

	selectRow(d, pane, "lab-experiment")
	closeAgent(d, pane, "lab-experiment")
	waitNewConversation(d, "lab-experiment", old)
	d.WaitText(pane, "Closed lab-experiment")
	noCopies(d, "lab-experiment")
}

// Own words for :close: :close on the hand-started
// agent itself, with no :restart first. It types /close, then starts the agent
// again as a new conversation with the same flags and settings (and its
// permission mode and effort), and from then on it is Arbor's: a second
// :close gives them again.
func TestCloseAHandStartedAgentKeepsItsLaunch(t *testing.T) {
	d, pane := open(t)
	settings := filepath.Join(d.Home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"1"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	d.Tmux("new-session", "-d", "-s", "my-agent", "-c", d.Project, "--",
		"env", "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0", "claude", "--chrome", "--name", "my-agent",
		"--permission-mode", "acceptEdits", "--effort", "high",
		"--settings", `{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"0"}}`)
	waitCodeModeOff(d, "the start by hand", 1)
	waitRow(d, pane, "my-agent", "idle")
	reply(d, pane, "my-agent", "first message for my-agent")
	old, _, _ := agentIn(d, "my-agent")

	for round, want := range []int{2, 3} {
		selectRow(d, pane, "my-agent")
		closeAgent(d, pane, "my-agent")
		old = waitNewConversation(d, "my-agent", old)
		d.WaitText(pane, "Closed my-agent")
		waitCodeModeOff(d, "after :close", want)
		if got := chromeStarts(d); got != want {
			t.Errorf(":close %d: %d starts with --chrome, want %d\n%s", round+1, got, want, d.Calls())
		}
		last := ""
		for _, l := range strings.Split(d.Calls(), "\n") {
			if strings.Contains(l, " --chrome") {
				last = l
			}
		}
		for _, w := range []string{"--permission-mode acceptEdits", "--effort high", "--name my-agent"} {
			if !strings.Contains(last, w) {
				t.Errorf(":close %d: the new start lacks %q: %s", round+1, w, last)
			}
		}
		if strings.Contains(last, "--resume") {
			t.Errorf(":close %d: the new start resumes: %s", round+1, last)
		}
		waitRow(d, pane, "my-agent", "idle")
		noCopies(d, "my-agent")
		if round == 0 {
			// Right after the start Arbor's list can still name the old pane
			// for a poll ("Could not read the screen"); the owner tries again.
			d.Wait("r to open the reply box", Timeout, func() bool {
				selectRow(d, pane, "my-agent")
				d.Keys(pane, "r")
				time.Sleep(500 * time.Millisecond)
				if strings.Contains(d.Screen(pane), "Reply to my-agent") {
					d.Keys(pane, "Escape")
					d.WaitScreen(pane, "the reply box to close", func(s string) bool { return !strings.Contains(s, "Reply to my-agent") })
					return true
				}
				time.Sleep(time.Second) // r was refused: the owner reads why, then leaves "r did nothing" with Esc
				leaveRDidNothing(d, pane)
				return false
			})
			reply(d, pane, "my-agent", "second message for my-agent")
			old, _, _ = agentIn(d, "my-agent")
		}
	}
}

// A hand-started agent whose launch can't be carried over is not closed, and
// the reason is the launch's.
func TestCloseRefusesAHandStartedAgentItCantCarryOver(t *testing.T) {
	d, pane := open(t)
	d.Tmux("new-session", "-d", "-s", "hooked", "-c", d.Project, "--",
		"claude", "--name", "hooked", "--settings", `{"hooks":{}}`)
	waitRow(d, pane, "hooked", "idle")
	reply(d, pane, "hooked", "first message for hooked")
	selectRow(d, pane, "hooked")
	commandUntil(d, pane, "close", "Not closed: hooked")
	d.WaitText(pane, "its own --settings, which Arbor can't carry over")
	if a, _, ok := agentIn(d, "hooked"); !ok || a.Status == "" {
		t.Errorf("the agent was touched: %+v %v", a, ok)
	}
}

// Review: a hand agent whose only settings are a permission mode and
// an effort (no model, no other flag) kept neither through :close, because
// the record a start reads back by name skipped a record with no identity,
// model or extra flags. Both :closes here give them again.
func TestCloseAHandAgentWithOnlyPermissionAndEffort(t *testing.T) {
	d, pane := open(t)
	d.Tmux("new-session", "-d", "-s", "planner", "-c", d.Project, "--",
		"claude", "--permission-mode", "acceptEdits", "--effort", "high", "--name", "planner")
	waitRow(d, pane, "planner", "idle")
	reply(d, pane, "planner", "first message for planner")
	old, _, _ := agentIn(d, "planner")
	starts := func() []string {
		var out []string
		for _, l := range strings.Split(d.Calls(), "\n") {
			if _, args, ok := strings.Cut(l, " :: "); ok && strings.Contains(args, "--name planner") {
				out = append(out, args)
			}
		}
		return out
	}
	for round := 1; round <= 2; round++ {
		selectRow(d, pane, "planner")
		closeAgent(d, pane, "planner")
		old = waitNewConversation(d, "planner", old)
		d.WaitText(pane, "Closed planner")
		all := starts()
		if len(all) != round+1 {
			t.Fatalf(":close %d: %d starts, want %d\n%s", round, len(all), round+1, d.Calls())
		}
		last := all[len(all)-1]
		for _, w := range []string{"--permission-mode acceptEdits", "--effort high"} {
			if !strings.Contains(last, w) {
				t.Errorf(":close %d: the new start lacks %q: %s", round, w, last)
			}
		}
		waitRow(d, pane, "planner", "idle")
		noCopies(d, "planner")
		if round == 1 {
			d.Wait("r to open the reply box", Timeout, func() bool {
				selectRow(d, pane, "planner")
				d.Keys(pane, "r")
				time.Sleep(500 * time.Millisecond)
				if strings.Contains(d.Screen(pane), "Reply to planner") {
					d.Keys(pane, "Escape")
					d.WaitScreen(pane, "the reply box to close", func(s string) bool { return !strings.Contains(s, "Reply to planner") })
					return true
				}
				time.Sleep(time.Second) // r was refused: the owner reads why, then leaves "r did nothing" with Esc
				leaveRDidNothing(d, pane)
				return false
			})
			reply(d, pane, "planner", "second message for planner")
			old, _, _ = agentIn(d, "planner")
		}
	}
}

// Regression: after a :close of an agent a script launched (a shell, then
// "sh launch.sh", then claude, untagged, with Arbor's prompt file), the script
// started it again in a new session of the same name (so a new pane), in the
// same Arbor run: it was never
// recognised, and w, :close and :restart said Arbor didn't start it in tmux.
// The start record :close left under its name was taken for this new process.
func TestAScriptRelaunchAfterCloseIsArborsOwnAgain(t *testing.T) {
	d, pane := open(t)
	p, ok, err := workspace.Open(d.ArborHome).ProjectFor(d.Project)
	if err != nil || !ok {
		t.Fatalf("no project for %s: %v", d.Project, err)
	}
	prompt := workspace.Open(d.ArborHome).BriefPromptPath(p.ID, "wrap")
	if err := os.MkdirAll(filepath.Dir(prompt), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prompt, []byte("You wrap things.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	launch := filepath.Join(d.Root, "wrap.sh")
	script := "claude --model haiku --append-system-prompt-file " + prompt +
		" --name wrap --settings '{\"statusLine\":{\"type\":\"command\",\"command\":\"true\"}}'\n"
	if err := os.WriteFile(launch, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	shell := d.Tmux("new-session", "-d", "-s", "wrap", "-c", d.Project, "-P", "-F", "#{pane_id}",
		"exec bash --norc --noprofile -i")
	run := func() {
		d.WaitScreen(shell, "the shell's prompt", func(s string) bool {
			lines := strings.Split(strings.TrimRight(s, "\n "), "\n")
			return strings.HasSuffix(strings.TrimSpace(lines[len(lines)-1]), "$")
		})
		d.Type(shell, "sh "+launch)
		d.Keys(shell, "Enter")
		d.Wait("wrap to run", Timeout, func() bool { _, _, ok := agentIn(d, "wrap"); return ok })
	}
	run()
	waitRow(d, pane, "wrap", "idle")
	reply(d, pane, "wrap", "first message for wrap")
	old, _, _ := agentIn(d, "wrap")
	selectRow(d, pane, "wrap")
	closeAgent(d, pane, "wrap")
	now := waitNewConversation(d, "wrap", old)
	d.WaitText(pane, "Closed wrap")

	// The owner quits it, and the script starts it again in a session of the
	// same name (with no mark: the script makes it).
	_, p2, _ := agentIn(d, "wrap")
	d.Type(p2.ID, "/exit")
	d.Keys(p2.ID, "Enter")
	d.Wait("the closed agent to quit", Timeout, func() bool { a, _, ok := agentIn(d, "wrap"); return !ok || a.PID != now.PID })
	// Its session may end by itself as the agent quits, before or while it is
	// killed here: what counts is that no session "wrap" is left.
	if _, err := d.TmuxErr("kill-session", "-t", "=wrap"); err != nil && d.HasSession("wrap") {
		t.Fatalf("could not end the session wrap: %v\n%s", err, d.Dump())
	}
	d.Wait("the session wrap to end", Timeout, func() bool { return !d.HasSession("wrap") })
	shell = d.Tmux("new-session", "-d", "-s", "wrap", "-c", d.Project, "-P", "-F", "#{pane_id}",
		"exec bash --norc --noprofile -i")
	run()
	waitRow(d, pane, "wrap", "idle")
	// Right after the relaunch the list may name the old pane for a poll.
	d.Wait("r to open the reply box", Timeout, func() bool {
		selectRow(d, pane, "wrap")
		d.Keys(pane, "r")
		time.Sleep(500 * time.Millisecond)
		if strings.Contains(d.Screen(pane), "Reply to wrap") {
			d.Keys(pane, "Escape")
			d.WaitScreen(pane, "the reply box to close", func(s string) bool { return !strings.Contains(s, "Reply to wrap") })
			return true
		}
		// r was refused: every key after it is ignored until Esc or Enter
		// (app replyHeldTakes), so the owner reads the refusal and presses
		// Esc, as the bottom line says.
		time.Sleep(time.Second)
		leaveRDidNothing(d, pane)
		return false
	})
	reply(d, pane, "wrap", "a message for the relaunch")
	again, _, _ := agentIn(d, "wrap")
	selectRow(d, pane, "wrap")
	commandUntil(d, pane, "close", "Close wrap?")
	confirm(d, pane, "Close wrap?")
	waitNewConversation(d, "wrap", again)
	d.WaitText(pane, "Closed wrap")
	noCopies(d, "wrap")
}
