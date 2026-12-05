package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A user's environment settings: "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0
// --chrome" on the Command line starts that one agent with Code Mode off,
// although a user's ~/.claude/settings.json can turn it on for every session
// (Claude Code applies that env block over the process environment, so the
// variable alone would lose). The stand-in claude records the variables the
// way Claude Code applies them (env.log). Every start again (:restart, w,
// R after a reboot, :close) gives the setting again.

const envTyped = "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 --chrome"

// codeModeStarts counts the agent starts the stand-in saw with Code Mode at value.
func codeModeStarts(d *Desk, value string) int {
	data, _ := os.ReadFile(filepath.Join(d.Home, ".fakeclaude", "env.log"))
	n := 0
	for _, l := range strings.Split(string(data), "\n") {
		if strings.HasSuffix(l, " CLAUDE_CODE_EXPERIMENTAL_CODE_MODE="+value) {
			n++
		}
	}
	return n
}

func waitCodeModeOff(d *Desk, what string, want int) {
	d.T.Helper()
	d.Wait(what+": an agent start with Code Mode off", Timeout, func() bool { return codeModeStarts(d, "0") >= want })
	if got, on := codeModeStarts(d, "0"), codeModeStarts(d, "1"); got != want || on != 0 {
		data, _ := os.ReadFile(filepath.Join(d.Home, ".fakeclaude", "env.log"))
		d.T.Errorf("%s: %d starts with Code Mode off (want %d), %d with it on (want 0)\n%s", what, got, want, on, data)
	}
}

func TestAnEnvSettingBeatsTheOwnersSettingsAndSurvivesEveryStart(t *testing.T) {
	d, pane := open(t)
	settings := filepath.Join(d.Home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"1"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	d.Press(pane, "j", "the More line", func(s string) bool { return strings.Contains(s, "More") })
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Command", "claude")
	d.Keys(pane, "j", "j", "j", "j", "j")
	d.Press(pane, "Enter", "the extra flags box", func(s string) bool { return strings.Contains(s, "Extra flags for claude") })
	d.Type(pane, envTyped)
	d.Keys(pane, "Enter")
	s := d.WaitScreen(pane, "the setting before claude on the Command line", func(s string) bool {
		return strings.Contains(s, "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 claude") && !strings.Contains(s, "Extra flags for claude")
	})
	if !strings.Contains(s, "--chrome") {
		t.Errorf("the flag is not on the Command line:\n%s", s)
	}
	s = d.Press(pane, "Enter", "the name question", func(s string) bool { return nameLine.MatchString(s) })
	name := nameLine.FindStringSubmatch(s)[1]
	d.Keys(pane, "Enter")
	d.Wait("agent "+name+" to run", Timeout, func() bool { return d.HasSession(name) && len(d.Agents()) > 0 })
	waitRow(d, pane, name, "idle")
	waitCodeModeOff(d, "the start", 1)
	for _, l := range strings.Split(d.Calls(), "\n") {
		if strings.Contains(l, " :: ") && strings.Contains(l, "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0") {
			t.Errorf("the setting reached claude's arguments as a word: %s", l)
		}
	}
	if !strings.Contains(d.Calls(), " --chrome") {
		t.Errorf("claude did not get --chrome:\n%s", d.Calls())
	}
	reply(d, pane, name, "first message for "+name)
	old, _, _ := agentIn(d, name)
	selectRow(d, pane, name)
	d.WaitText(pane, "Extra flags: "+envTyped)

	commandUntil(d, pane, "restart", "y/n")
	confirm(d, pane, "y/n")
	old = waitSameConversation(d, name, old)
	waitCodeModeOff(d, "after :restart", 2)
	waitRow(d, pane, name, "idle")

	selectRow(d, pane, name)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+name+"?")
	d.Wait(name+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, name); return !ok && len(d.Agents()) == 0 })
	waitRow(d, pane, name, "paused")
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	old = waitSameConversation(d, name, old)
	waitCodeModeOff(d, "after pause and resume", 3)
	waitRow(d, pane, name, "idle")

	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "restart")
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	old = waitSameConversation(d, name, old)
	waitCodeModeOff(d, "after R", 4)
	waitRow(d, pane, name, "idle")
	selectRow(d, pane, name)
	d.WaitText(pane, "Extra flags: "+envTyped) // the record kept them through the reboot

	closeAgent(d, pane, name)
	waitNewConversation(d, name, old)
	waitCodeModeOff(d, "after :close", 5)
	waitRow(d, pane, name, "idle")
	noCopies(d, name)
}
