package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The owner's own flags for claude (the picker's Command line): typed once at
// the start, they reach claude as separate words and come back at every start
// again: :restart, w, :close, and R after a reboot (a new Arbor window).

const scenarioFlags = "--verbose --add-dir /tmp"

// startAgentWithFlags is startAgent, with scenarioFlags typed on the Command line.
func startAgentWithFlags(d *Desk, pane string) string {
	return startAgentTyping(d, pane, scenarioFlags)
}

// startAgentTyping is startAgentWithFlags with the text typed given.
func startAgentTyping(d *Desk, pane, flags string) string {
	d.T.Helper()
	before := len(d.Agents())
	name := beginAgentTyping(d, pane, flags)
	d.Wait("agent "+name+" to run", Timeout, func() bool { return len(d.Agents()) > before && d.HasSession(name) })
	waitRow(d, pane, name, "idle")
	return name
}

// beginAgentTyping types flags on the Command line and starts the agent; it
// returns the name once the start was asked for, not waiting for it to run.
func beginAgentTyping(d *Desk, pane, flags string) string {
	d.T.Helper()
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	d.Press(pane, "j", "the More line", func(s string) bool { return strings.Contains(s, "More") })
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Command", "claude")
	d.Keys(pane, "j", "j", "j", "j", "j")
	d.Press(pane, "Enter", "the extra flags box", func(s string) bool { return strings.Contains(s, "Extra flags for claude") })
	d.Type(pane, flags)
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "the flags on the Command line", func(s string) bool {
		return strings.Contains(s, flags) && !strings.Contains(s, "Extra flags for claude")
	})
	s := d.Press(pane, "Enter", "the name question", func(s string) bool { return nameLine.MatchString(s) })
	name := nameLine.FindStringSubmatch(s)[1]
	d.Keys(pane, "Enter")
	return name
}

// flagCalls is how many times the stand-in claude was started with the flags,
// as the words they were typed in.
func flagCalls(d *Desk) int {
	n := 0
	for _, l := range strings.Split(d.Calls(), "\n") {
		if strings.Contains(l, " :: ") && strings.Contains(l, scenarioFlags) {
			n++
		}
	}
	return n
}

func waitFlagCalls(d *Desk, what string, want int) {
	d.T.Helper()
	d.Wait(what+": claude started with the flags "+strings.Repeat("x", 0), Timeout, func() bool { return flagCalls(d) >= want })
	if got := flagCalls(d); got != want {
		d.T.Errorf("%s: claude was started with the flags %d times, want %d\n%s", what, got, want, d.Calls())
	}
}

// The details name the flags, and :restart gives them again. (A pause right
// after a :restart is in oldbugs_test.go; the pause and the rest with flags
// are in the next test.)
func TestExtraFlagsSurviveRestart(t *testing.T) {
	d, pane := open(t)
	name := startAgentWithFlags(d, pane)
	waitFlagCalls(d, "the start", 1)
	reply(d, pane, name, "first message for "+name)
	old, _, _ := agentIn(d, name)

	selectRow(d, pane, name)
	d.WaitText(pane, "Extra flags: "+scenarioFlags)

	commandUntil(d, pane, "restart", "y/n")
	confirm(d, pane, "y/n")
	waitSameConversation(d, name, old)
	waitFlagCalls(d, "after :restart", 2)
	waitRow(d, pane, name, "idle")
	selectRow(d, pane, name)
	d.WaitText(pane, "Extra flags: "+scenarioFlags)
	noCopies(d, name)
}

// :close starts a new conversation, with the flags again.
func TestExtraFlagsSurviveClose(t *testing.T) {
	d, pane := open(t)
	name := startAgentWithFlags(d, pane)
	reply(d, pane, name, "first message for "+name)
	old, _, _ := agentIn(d, name)
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	waitNewConversation(d, name, old)
	waitFlagCalls(d, "after :close", 2)
	waitRow(d, pane, name, "idle")
	noCopies(d, name)
}

// w pauses and resumes, and after a reboot a new Arbor window restores the
// agent with R: every start gives the flags again.
func TestExtraFlagsSurvivePauseAndReboot(t *testing.T) {
	d, pane := open(t)
	name := startAgentWithFlags(d, pane)
	waitFlagCalls(d, "the start", 1)
	reply(d, pane, name, "first message for "+name)
	old, _, _ := agentIn(d, name)

	selectRow(d, pane, name)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+name+"?")
	d.Wait(name+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, name); return !ok && len(d.Agents()) == 0 })
	waitRow(d, pane, name, "paused")
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	old = waitSameConversation(d, name, old)
	waitFlagCalls(d, "after pause and resume", 2)
	waitRow(d, pane, name, "idle")

	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "restart")
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	waitSameConversation(d, name, old)
	waitFlagCalls(d, "after R", 3)
	waitRow(d, pane, name, "idle")
	selectRow(d, pane, name)
	d.WaitText(pane, "Extra flags: "+scenarioFlags) // the record kept them through the reboot
	noCopies(d, name)
}

// A word that ends in ";" must reach claude as one word. tmux reads a trailing
// ";" as the end of its own command, so "hooks;" used to let the next word
// ("kill-server") run as a tmux command, at the start and at every restart.
func TestAnExtraFlagEndingInASemicolonRunsNoTmuxCommand(t *testing.T) {
	d, pane := open(t)
	const typed = "--debug 'hooks;' --add-dir kill-server"
	name := startAgentTyping(d, pane, typed)
	old, _, _ := agentIn(d, name) // kill-server is the value of --add-dir
	if !strings.Contains(d.Calls(), " --debug hooks; --add-dir kill-server") {
		t.Fatalf("claude did not get the words as typed:\n%s", d.Calls())
	}
	selectRow(d, pane, name)
	commandUntil(d, pane, "restart", "y/n")
	confirm(d, pane, "y/n")
	waitSameConversation(d, name, old)
	waitRow(d, pane, name, "idle")
	if got := strings.Count(d.Calls(), " --debug hooks; --add-dir kill-server"); got != 2 {
		t.Errorf("claude was started with the words %d times, want 2\n%s", got, d.Calls())
	}
	noCopies(d, name) // the tmux server and the agent are all still there
}

// An agent started with --add-dir stops at Claude's "Adding a new directory"
// question and is never listed: it keeps its record like one on the folder trust
// question, A then 1 answers it from the list, and it survives a reboot as a row.
func TestAnAgentOnTheAddDirQuestionKeepsItsRecordAndIsAnsweredFromTheList(t *testing.T) {
	d, pane := open(t)
	d.AskAddDir()
	name := beginAgentTyping(d, pane, "--add-dir /tmp")
	d.Wait("the add-dir question in "+name, Timeout, func() bool {
		for _, p := range d.Panes() {
			if p.Session == name && strings.Contains(d.Screen(p.ID), "Adding a new directory") {
				return true
			}
		}
		return false
	})
	selectRow(d, pane, name)
	d.WaitText(pane, "Adding a new directory")
	answer(d, pane, "1-2", "1")
	d.Wait("the agent to start after the answer", Timeout, func() bool { _, _, ok := agentIn(d, name); return ok })
	waitRow(d, pane, name, "idle")
	added, _ := os.ReadFile(filepath.Join(d.Home, ".fakeclaude", "addtrusted"))
	if strings.TrimSpace(string(added)) != "/tmp" {
		t.Errorf("the folder was not added (answered yes): %q", added)
	}
	selectRow(d, pane, name)
	d.WaitText(pane, "Extra flags: --add-dir /tmp")
}
