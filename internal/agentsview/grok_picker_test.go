package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func grokOnPath(t *testing.T, installed bool) {
	t.Helper()
	dir := t.TempDir()
	if installed {
		if err := os.WriteFile(filepath.Join(dir, "grok"), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
}

func grokPickerRig(t *testing.T, installed bool) *startRig {
	t.Helper()
	grokOnPath(t, installed)
	return pinPickerRig(t)
}

func programCycle(t *testing.T, s *State, n int) string {
	t.Helper()
	at := lineIndex(t, s, "Program: ")
	var seen []string
	for i := 0; i < n; i++ {
		seen = append(seen, strings.TrimPrefix(s.agents.Picker.Choices[at].Label(), "Program: "))
		s.agents.Picker.Cursor = at
		press(s, "enter")
	}
	return strings.Join(seen, "|")
}

func TestTheProgramLineOffersGrokBuildOnlyWhenItIsInstalled(t *testing.T) {
	r := grokPickerRig(t, true)
	if got := programCycle(t, r.s, 5); got != "Claude Code|Codex|OpenCode|Grok Build|Claude Code" {
		t.Errorf("installed: %s", got)
	}
	r = grokPickerRig(t, false)
	if got := programCycle(t, r.s, 4); got != "Claude Code|Codex|OpenCode|Claude Code" {
		t.Errorf("missing: %s", got)
	}
}

func TestTheProgramLineSkipsGrokBuildWithAnIdentity(t *testing.T) {
	r := grokPickerRig(t, true)
	p := r.s.agents.Picker
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	if got := programCycle(t, r.s, 3); got != "Codex|OpenCode|Codex" {
		t.Errorf("with an identity: %s", got)
	}
}

func TestTheGrokBuildLinesSayWhatArborSets(t *testing.T) {
	r := grokPickerRig(t, true)
	s := r.s
	toProgram(t, s, "Grok Build")
	if got := s.agents.Picker.Choices[0].Label(); got != "Grok Build · default · project folder" {
		t.Errorf("summary %q", got)
	}
	if d := programDetail(t, s); d != "" {
		t.Errorf("program detail %q", d)
	}
	view := s.pickerView()
	model := view.Choices[lineIndex(t, s, "Model: ")]
	effort := view.Choices[lineIndex(t, s, "Effort: ")]
	command := view.Choices[lineIndex(t, s, "Command")]
	if model.Name != "Model: default" || model.Detail != "Grok Build's own" || model.Enter != "↵ change" {
		t.Errorf("model %+v", model)
	}
	if effort.Name != "Effort: no levels listed" || effort.Detail != "Grok Build" || effort.Enter != "fixed" {
		t.Errorf("effort %+v", effort)
	}
	if command.Detail != "grok" || view.Warning != "" || view.Choices[0].Warn != "" {
		t.Errorf("command %+v warning %q", command, view.Warning)
	}
	s.agents.Picker.Cursor = lineIndex(t, s, "Model: ")
	press(s, "enter")
	if s.agents.Picker.Menu == nil {
		t.Errorf("model enter: menu %v note %q", s.agents.Picker.Menu != nil, s.agents.Picker.Note)
	}
	press(s, "esc")
	s.agents.Picker.Cursor = lineIndex(t, s, "Effort: ")
	press(s, "enter")
	if s.agents.Picker.Menu != nil || s.agents.Picker.Note != "Grok Build has an effort flag, but its docs list no levels, so it starts on its own effort" {
		t.Errorf("effort enter: note %q", s.agents.Picker.Note)
	}
	press(s, "tab")
	view = s.pickerView()
	if got := s.agents.Picker.Choices[0].Label(); got != "Grok Build · default · project folder · skip perms" || view.Choices[0].Warn != skipPermsWord {
		t.Errorf("skip summary %q warn %q", got, view.Choices[0].Warn)
	}
	if d := view.Choices[lineIndex(t, s, "Command")].Detail; d != "grok --always-approve" {
		t.Errorf("skip command %q", d)
	}
	if d := view.Choices[lineIndex(t, s, "Permissions: ")]; d.Name != "Permissions: skip" || d.Detail != "skip = --always-approve" {
		t.Errorf("perms %+v", d)
	}
}

func TestThePickersGrokBuildStartIsPinned(t *testing.T) {
	for skip, want := range map[bool]string{
		false: "{Program:grok Name:gk Asked:gk Dir:<dir> Args:[] ExtraFlags:[] PromptFile: Effort: Sandbox: SkipPermissions:false Permission: Model: ExtraEnv:map[] ProjectID:<project> Fork:<nil> NameAsSession:false Resume: SessionID: Again: NoLeftover:false Taken:<nil> SeriesOf: unset:[] openCodeConfig: mcp:<nil>}",
		true:  "{Program:grok Name:gk Asked:gk Dir:<dir> Args:[] ExtraFlags:[] PromptFile: Effort: Sandbox: SkipPermissions:true Permission: Model: ExtraEnv:map[] ProjectID:<project> Fork:<nil> NameAsSession:false Resume: SessionID: Again: NoLeftover:false Taken:<nil> SeriesOf: unset:[] openCodeConfig: mcp:<nil>}",
	} {
		r := grokPickerRig(t, true)
		toProgram(t, r.s, "Grok Build")
		if skip {
			press(r.s, "tab")
		}
		o := r.startNamed(t, "gk")
		if !uuidShaped(o.SessionID) {
			t.Errorf("skip %v: session id %q", skip, o.SessionID)
		}
		o.SessionID = ""
		if got := pinWords(o, r.h.project.Path); got != want {
			t.Errorf("skip %v:\n got %s\nwant %s", skip, got, want)
		}
		if st := r.s.agents.Started["gk"]; st.Program != "grok" || st.Skip != skip {
			t.Errorf("started %+v", st)
		}
	}
}

func TestAGrokBuildStartRefusesFlagsAndAnIdentity(t *testing.T) {
	r := grokPickerRig(t, true)
	toProgram(t, r.s, "Grok Build")
	p := r.s.agents.Picker
	p.Flags = "--verbose"
	r.s.syncPicker(p)
	if why := r.s.programProblem(p); !strings.Contains(why, "Extra flags are for Claude Code agents only") {
		t.Errorf("flags: %q", why)
	}
	p.Flags = ""
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	if why := r.s.programProblem(p); !strings.Contains(why, "starts from an identity whose backend is grok") {
		t.Errorf("identity: %q", why)
	}
}

func TestAGrokBuildPaneIsARunningRowFollowedByItsKey(t *testing.T) {
	s, _, alpha, _ := newState(t)
	s.agents.BasicPanes = []CodexPane{{Name: "gk", Path: alpha.Path, PaneID: "%3", ProjectID: alpha.ID, ProjectName: "alpha", Found: true, Runtime: "grok"}, {Name: "cl", Path: alpha.Path, PaneID: "%4", ProjectID: alpha.ID, ProjectName: "alpha", Found: true, Runtime: "grok"}}
	s.agents.TmuxNames = map[string]string{"x": "cl"}
	var row *Row
	for _, r := range s.treeRows() {
		if r.TmuxName == "cl" && r.Runtime == "grok" {
			t.Errorf("a Claude session's name got a Grok Build row")
		}
		if r.Key == "grok:gk" {
			r := r
			row = &r
		}
	}
	if row == nil {
		t.Fatal("no row")
	}
	if row.Runtime != "grok" || row.State != OpenCodeRunning || row.Session != nil || row.ProjectID != alpha.ID || IsStartingRow(*row) {
		t.Errorf("row %+v", row)
	}
	if d := s.UnlistedDetail(*row); !strings.Contains(d.Hint, "A Grok Build agent. Arbor has partial support for Grok Build") || d.Project != "alpha" {
		t.Errorf("detail %+v", d)
	}
}

func TestAStartedGrokBuildGetsNoClaudeStartingRow(t *testing.T) {
	grokOnPath(t, true)
	r := newBranchRig(t, tree.RuntimeClaude)
	c := AgentChoice{Kind: ChoicePlain, startProgram: "grok", from: &agentPicker{}}
	r.run(t, r.s.startAgent(c, "gk"))
	if len(r.opts) != 1 || r.opts[0].Program != "grok" {
		t.Fatalf("starts %+v, notice %q", r.opts, r.h.notice)
	}
	for _, rows := range r.s.unlistedRows() {
		for _, row := range rows {
			if row.TmuxName == "gk" {
				t.Errorf("a Claude starting row for it: %+v", row)
			}
		}
	}
}
