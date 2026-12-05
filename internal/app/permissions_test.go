package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// The picker's Permissions setting.

const skipFlag = "--dangerously-skip-permissions"

// startDefaultRow opens the picker, presses the given keys, then Enter on the
// default row and starts the agent. It returns the tmux call and the row label
// the picker showed before Enter.
func startDefaultRow(t *testing.T, e *deskEnv, keysToPress ...string) (call, label string) {
	t.Helper()
	pressC(e.m)
	if !e.m.agentPickerOpen() {
		t.Fatalf("c did not open the picker; notice %q", e.m.notice)
	}
	for _, k := range keysToPress {
		press(e.m, k)
	}
	label = e.m.agents.Inner().Picker.Choices[0].Label()
	press(e.m, "enter")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "perm-one"))
	_, next := e.m.Update(started)
	feed(e.m, next)
	return strings.Join(e.tmuxCallsNamed(t, "new-session")[0], " "), label
}

func TestPickerStartsOnAskAndTabSwitchesTheDefaultRowToSkip(t *testing.T) {
	e := newDeskEnv(t)
	pressC(e.m)
	if got := e.m.agents.Inner().Picker.Choices[0].Label(); strings.Contains(got, "skip") {
		t.Fatalf("the picker starts on skip: %q", got)
	}
	press(e.m, "tab")
	row := e.m.agents.Inner().Picker.Choices[0].Label()
	if row != "Claude Code · sonnet · new worktree · skip perms" {
		t.Errorf("default row after Tab = %q", row)
	}
	if text := ansi.Strip(e.m.View()); !strings.Contains(text, "skip perms") || !strings.Contains(text, "Tab ask/skip permissions") {
		t.Errorf("the picker does not show the setting or its key:\n%s", text)
	}
	if c := e.m.agents.PickerView().Choices[0]; c.Warn != "skip perms" {
		t.Errorf("the skip words are not set to be drawn in the warning colour: %+v", c)
	}
	press(e.m, "tab")
	if got := e.m.agents.Inner().Picker.Choices[0].Label(); strings.Contains(got, "skip") {
		t.Errorf("a second Tab did not go back to ask: %q", got)
	}
}

func TestMoreShowsThePermissionsLineAndEnterOnItSwitchesIt(t *testing.T) {
	e := newDeskEnv(t)
	pressC(e.m)
	openMore(e.m)
	p := e.m.agents.Inner().Picker
	for i, c := range p.Choices {
		if c.Label() == "Permissions: ask" {
			p.Cursor = i
		}
	}
	press(e.m, "enter")
	if !e.m.agentPickerOpen() {
		t.Fatal("Enter on the Permissions line closed the picker")
	}
	found := false
	for _, c := range e.m.agents.Inner().Picker.Choices {
		found = found || c.Label() == "Permissions: skip"
	}
	if !found {
		t.Errorf("no Permissions: skip line after Enter on it: %v", pickerLabels(e.m))
	}
	if first := e.m.agents.Inner().Picker.Choices[0].Label(); !strings.HasSuffix(first, "skip perms") {
		t.Errorf("the default row does not follow: %q", first)
	}
}

func TestSkipAddsTheFlagOnlyWhenOnAndAskNeverDoes(t *testing.T) {
	call, label := startDefaultRow(t, newDeskEnv(t))
	if strings.Contains(call, skipFlag) || strings.Contains(label, "skip") {
		t.Errorf("ask: label %q, tmux %s", label, call)
	}
	call, label = startDefaultRow(t, newDeskEnv(t), "tab")
	if !strings.Contains(call, skipFlag) || !strings.HasSuffix(label, "skip perms") {
		t.Errorf("skip: label %q, tmux %s", label, call)
	}
}

func TestSkipResetsToAskWhenArborStartsAndFollowsTheSettingOnlyWhenSet(t *testing.T) {
	// One run of Arbor: Tab on, the choice stays for the next picker.
	e := newDeskEnv(t)
	pressC(e.m)
	press(e.m, "tab")
	press(e.m, "esc")
	pressC(e.m)
	if got := e.m.agents.Inner().Picker.Choices[0].Label(); !strings.HasSuffix(got, "skip perms") {
		t.Errorf("the choice did not last through the run: %q", got)
	}
	// A new Arbor (a new Model) starts on ask again.
	fresh := newDeskEnv(t)
	pressC(fresh.m)
	if got := fresh.m.agents.Inner().Picker.Choices[0].Label(); strings.Contains(got, "skip") {
		t.Errorf("a fresh Arbor starts on skip: %q", got)
	}
	// Only default_permissions=skip starts it on skip.
	set := keys.DefaultSettings()
	set.DefaultPermissions = keys.PermissionsSkip
	deliberate := newDeskEnv(t)
	deliberate.m.keys = newKeySetup(&settingsview.State{Settings: set})
	call, label := startDefaultRow(t, deliberate)
	if !strings.Contains(call, skipFlag) || !strings.HasSuffix(label, "skip perms") {
		t.Errorf("default_permissions=skip: label %q, tmux %s", label, call)
	}
	// And Tab can still turn it off for the run.
	call, _ = startDefaultRow(t, func() *deskEnv {
		d := newDeskEnv(t)
		d.m.keys = newKeySetup(&settingsview.State{Settings: set})
		return d
	}(), "tab")
	if strings.Contains(call, skipFlag) {
		t.Errorf("Tab did not turn the setting's skip off: %s", call)
	}
	// An untouched setting (or a typo) stays on ask.
	for _, word := range []string{"", "ask", "SKIP", "true"} {
		s := keys.DefaultSettings()
		s.DefaultPermissions = word
		d := newDeskEnv(t)
		d.m.keys = newKeySetup(&settingsview.State{Settings: s})
		if call, _ := startDefaultRow(t, d); strings.Contains(call, skipFlag) {
			t.Errorf("default_permissions=%q skipped permissions: %s", word, call)
		}
	}
}

func TestThePlainLeadRoleGetsTheToggleToo(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	roles, _, err := e.ws.LoadRoles()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range e.m.agents.BuildIdentities(roles) {
		if c.Label() != "Lead" {
			continue
		}
		opts, _ := e.m.agents.AgentOptions(c, "n1")
		if opts.SkipPermissions {
			t.Error("the Lead role skips permissions with the picker on ask")
		}
		c.PickSkip = true
		opts, _ = e.m.agents.AgentOptions(c, "n1")
		if !opts.SkipPermissions {
			t.Error("the picker's skip did not reach the Lead role")
		}
		return
	}
	t.Fatal("no Lead role in the picker")
}

func TestNothingElseTurnsSkipOnImplicitly(t *testing.T) {
	// A role with no skip line, started with the picker on ask.
	e := newDeskEnv(t)
	e.agentRoles(t)
	roles, _, err := e.ws.LoadRoles()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range e.m.agents.BuildIdentities(roles) {
		opts, _ := e.m.agents.AgentOptions(c, "n1")
		wantSkip := c.Label() == "Lead (skip permissions)" // its own file says skip_permissions: true, and its row is tagged [skip]
		if opts.SkipPermissions != wantSkip {
			t.Errorf("%s: skip = %v, want %v", c.Label(), opts.SkipPermissions, wantSkip)
		}
	}
}
