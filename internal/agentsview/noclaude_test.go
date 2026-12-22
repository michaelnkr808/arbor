package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func noClaudeRig(t *testing.T, grok bool) *startRig {
	t.Helper()
	grokOnPath(t, grok)
	r := newStartRig(t)
	c := claudecode.New()
	c.Bin = filepath.Join(t.TempDir(), "no-claude")
	r.s.claude = c
	r.s.desk.ClaudeBin = c.Bin
	r.s.desk.CodexBin = filepath.Join(t.TempDir(), "no-codex")
	r.h.stages = nil
	return r
}

func TestWithoutClaudeCodeTheCKeyStartsAnotherInstalledProgram(t *testing.T) {
	r := noClaudeRig(t, true)
	r.s.openPickerFor(startTarget{})
	p := r.s.agents.Picker
	if p == nil {
		t.Fatalf("picker did not open: %q", r.h.notice)
	}
	if got := p.Choices[0].Label(); !strings.HasPrefix(got, "Grok Build") {
		t.Errorf("default row %q", got)
	}
	press(r.s, "j", "enter")
	if got := programCycle(t, r.s, 3); strings.Contains(got, "Claude Code") {
		t.Errorf("the Program line offers Claude Code without it: %s", got)
	}
	toProgram(t, r.s, "Grok Build")
	if o := r.startNamed(t, "gk"); o.Program != "grok" {
		t.Errorf("options %+v", o)
	}
}

func TestWithoutAnyAgentProgramTheRefusalNamesWhatIsMissing(t *testing.T) {
	r := noClaudeRig(t, false)
	why := r.s.pickerRefusalFor(startTarget{})
	for _, want := range []string{"Claude Code wasn't found", "Grok Build", "Antigravity", "OpenCode", "Codex"} {
		if !strings.Contains(why, want) {
			t.Errorf("refusal %q does not name %s", why, want)
		}
	}
}

func TestWithoutClaudeCodeAPlainClaudeStartIsRefusedInWords(t *testing.T) {
	r := noClaudeRig(t, true)
	r.s.openPickerFor(startTarget{})
	p := r.s.agents.Picker
	p.pickedProgram = ""
	if why := r.s.programProblem(p); why != notInstalledReason(programs.ByID(programs.IDClaudeCode)) {
		t.Errorf("problem %q", why)
	}
}

func TestWithoutClaudeCodeTheListStillPollsTheOtherPrograms(t *testing.T) {
	r := noClaudeRig(t, true)
	r.s.agents.Polling = false
	if cmd := r.s.pollNow(); cmd == nil {
		t.Fatal("no poll without claude while Grok Build is installed")
	}
	if r.s.agents.Found || !r.s.agents.OthersFound {
		t.Errorf("found %v others %v", r.s.agents.Found, r.s.agents.OthersFound)
	}
	if note := r.s.StatusNote(); !strings.Contains(note, "c starts the other programs you have") {
		t.Errorf("status note %q", note)
	}
	r = noClaudeRig(t, false)
	r.s.agents.Polling = false
	if cmd := r.s.pollNow(); cmd != nil {
		t.Error("a poll with no agent program at all")
	}
	if _, err := os.Stat(r.s.claude.Bin); err == nil {
		t.Fatal("the stand-in claude exists")
	}
}

func TestWithoutClaudeCodeChoosingAnIdentityStartsItsOwnProgram(t *testing.T) {
	r := noClaudeRig(t, true)
	r.s.openPickerFor(startTarget{})
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Gx", Kind: workspace.RoleAgent, Backend: workspace.BackendGrok}))
	if !p.onBasic() {
		t.Fatalf("picked %q", p.pickedProgram)
	}
	p.Menu = &pickerMenu{kind: choiceIdentity}
	r.s.menuPick(p, menuItem{identity: len(p.Identities) - 1})
	if p.picksProgram() || r.s.programProblem(p) != "" {
		t.Errorf("picked %q, problem %q", p.pickedProgram, r.s.programProblem(p))
	}
	if got := shownProgramFor(p.pickedProgram, p.Identity); got != "Grok Build" {
		t.Errorf("shown %q", got)
	}
}

func noClaudeRigWithAll(t *testing.T) *startRig {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"grok", "codex", "opencode"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	r := newStartRig(t)
	c := claudecode.New()
	c.Bin = filepath.Join(t.TempDir(), "no-claude")
	r.s.claude = c
	r.s.desk.ClaudeBin = c.Bin
	r.s.desk.CodexBin = filepath.Join(dir, "codex")
	r.h.stages = nil
	return r
}

func TestWithoutClaudeCodeAnIdentityLandsOnItsOwnProgramWithCodexAndOpenCodeInstalled(t *testing.T) {
	for _, backend := range []string{workspace.BackendGrok, workspace.BackendCodex} {
		r := noClaudeRigWithAll(t)
		r.s.openPickerFor(startTarget{})
		p := r.s.agents.Picker
		if p == nil {
			t.Fatalf("picker did not open: %q", r.h.notice)
		}
		if !p.picksProgram() {
			t.Fatalf("%s: the picker opened on Claude Code", backend)
		}
		p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Ix", Kind: workspace.RoleAgent, Backend: backend}))
		p.Menu = &pickerMenu{kind: choiceIdentity}
		r.s.menuPick(p, menuItem{identity: len(p.Identities) - 1})
		if p.picksProgram() || r.s.programProblem(p) != "" {
			t.Errorf("%s: picked %q, problem %q", backend, p.pickedProgram, r.s.programProblem(p))
		}
	}
}

func TestWithClaudeCodeTheProgramLineCyclesAsBefore(t *testing.T) {
	r := grokPickerRig(t, true)
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Gx", Kind: workspace.RoleAgent, Backend: workspace.BackendGrok}))
	toProgram(t, r.s, "Grok Build")
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	r.s.cycleProgram(p)
	if got := shownProgramFor(p.pickedProgram, p.Identity); got != "Claude Code" {
		t.Errorf("after Grok Build with a Grok identity the cycle shows %q", got)
	}
}

func pollMsgOf(cmd tea.Cmd) (ClaudePollMsg, bool) {
	if cmd == nil {
		return ClaudePollMsg{}, false
	}
	switch msg := cmd().(type) {
	case ClaudePollMsg:
		return msg, true
	case tea.BatchMsg:
		for _, c := range msg {
			if got, ok := pollMsgOf(c); ok {
				return got, true
			}
		}
	}
	return ClaudePollMsg{}, false
}

func TestWithoutClaudeCodeThePollJudgesNoClaudeAgent(t *testing.T) {
	r := noClaudeRig(t, true)
	before := len(r.s.agents.Sessions)
	if before == 0 {
		t.Fatal("the rig has no Claude session")
	}
	ranks := map[string]agentRank{}
	for _, row := range r.s.AgentRows() {
		ranks[row.Key] = row.Rank
	}
	for i := 0; i < MissesToRemove+2; i++ {
		r.s.agents.Polling = false
		msg, ok := pollMsgOf(r.s.pollNow())
		if !ok {
			t.Fatal("no poll")
		}
		r.s.handlePoll(msg)
	}
	if len(r.s.agents.Sessions) != before || r.s.agents.PollErr != "" {
		t.Errorf("sessions %d (was %d), error %q", len(r.s.agents.Sessions), before, r.s.agents.PollErr)
	}
	for _, l := range r.h.logs {
		if strings.Contains(l, "vanished") || strings.Contains(l, "ended") {
			t.Errorf("a history line: %q", l)
		}
	}
	if len(r.s.history.Pending) != 0 {
		t.Errorf("%d history records pending", len(r.s.history.Pending))
	}
	for _, row := range r.s.AgentRows() {
		if was, ok := ranks[row.Key]; ok && was != row.Rank {
			t.Errorf("row %q moved from %v to %v", row.Key, was, row.Rank)
		}
	}
}

func TestWithoutClaudeCodeThePickerSaysWhatAPlainStartIs(t *testing.T) {
	r := noClaudeRig(t, true)
	r.s.openPickerFor(startTarget{})
	p := r.s.agents.Picker
	if got := r.s.identityItems(p)[0].label; got != "none (plain Grok Build)" {
		t.Errorf("menu %q", got)
	}
	press(r.s, "j", "enter")
	for _, c := range r.s.pickerView().Choices {
		if strings.Contains(c.Detail, "Claude") {
			t.Errorf("%q says %q", c.Name, c.Detail)
		}
	}
}
