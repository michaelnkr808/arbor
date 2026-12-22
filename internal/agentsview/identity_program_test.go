package agentsview

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type onHost struct {
	*fakeHost
	on    map[string]tmuxdesk.StartOptions
	asked []string
}

func (h *onHost) CheckAgentStartOn(_, program string) (tmuxdesk.StartOptions, string) {
	return h.on[program], ""
}

func (h *onHost) ResolveAgentStartOn(role, program string) (tmuxdesk.StartOptions, string) {
	h.asked = append(h.asked, role+" on "+program)
	return h.on[program], h.resolveBad
}

func withOnHost(s *State, h *fakeHost, on map[string]tmuxdesk.StartOptions) *onHost {
	oh := &onHost{fakeHost: h, on: on}
	s.host = oh
	return oh
}

var litRole = workspace.Role{Name: "Lit", Kind: workspace.RoleAgent, Backend: workspace.BackendClaudeCode, Model: "opus",
	Models: map[string]string{workspace.BackendCodex: "gpt-5.5"}, Efforts: map[string]string{workspace.BackendCodex: "xhigh"}}

func TestAnIdentityStartsOnTheProgramPickedForIt(t *testing.T) {
	r := pinPickerRig(t)
	r.s.desk.CodexBin = "/usr/bin/true"
	prompt := promptFileWith(t, "You read papers.\n")
	h := withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{
		workspace.BackendCodex: {Program: tmuxdesk.ProgramCodex, Model: "gpt-5.5", Effort: "xhigh", Sandbox: "workspace-write", PromptFile: prompt},
	})
	chooseIdentityFromMenu(r, litRole, "")
	s, p := r.s, r.s.agents.Picker
	if got := p.Choices[lineIndex(t, s, "Model: ")].Label(); got != "Model: opus" {
		t.Errorf("own program's model line %q", got)
	}
	toProgram(t, s, "Codex")
	if why := s.programProblem(p); why != "" {
		t.Fatalf("refused: %q", why)
	}
	if got := p.Choices[lineIndex(t, s, "Model: ")].Label(); got != "Model: gpt-5.5" {
		t.Errorf("model line %q", got)
	}
	if got := p.Choices[lineIndex(t, s, "Effort: ")].Label(); got != "Effort: xhigh" {
		t.Errorf("effort line %q", got)
	}
	if got := p.Choices[lineIndex(t, s, "Identity: ")].Label(); got != "Identity: Lit" {
		t.Errorf("identity line %q", got)
	}
	o := r.startNamed(t, "lit")
	if o.Program != tmuxdesk.ProgramCodex || o.Model != "gpt-5.5" || o.Effort != "xhigh" || o.Permission != "" || len(o.ExtraFlags) != 0 {
		t.Errorf("options %+v", o)
	}
	if len(h.asked) == 0 || h.asked[len(h.asked)-1] != "Lit on codex" {
		t.Errorf("asked %v", h.asked)
	}
	if st := s.agents.Started["lit"]; st.Role != "Lit" || st.Program != tmuxdesk.ProgramCodex {
		t.Errorf("record %+v", st)
	}
}

func TestAnIdentitysModelOnAnotherProgramCanBeChangedInThePicker(t *testing.T) {
	r := pinPickerRig(t)
	r.s.desk.CodexBin = "/usr/bin/true"
	h := withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{
		workspace.BackendCodex: {Program: tmuxdesk.ProgramCodex, Sandbox: "workspace-write", PromptFile: promptFileWith(t, "Hi.\n")},
	})
	chooseIdentityFromMenu(r, workspace.Role{Name: "Plain", Kind: workspace.RoleAgent, Backend: workspace.BackendClaudeCode}, "")
	toProgram(t, r.s, "Codex")
	p := r.s.agents.Picker
	if got := p.Choices[lineIndex(t, r.s, "Model: ")].Label(); got != "Model: default" {
		t.Errorf("model line %q", got)
	}
	p.Cursor = lineIndex(t, r.s, "Model: ")
	press(r.s, "enter")
	if p.Menu == nil || p.Menu.items[0].dim {
		t.Fatalf("model menu %+v", p.Menu)
	}
	p.Menu = nil
	p.Model, p.ModelSet = "gpt-5.4-mini", true
	r.s.syncPicker(p)
	if o := r.startNamed(t, "plain"); o.Program != tmuxdesk.ProgramCodex || o.Model != "gpt-5.4-mini" {
		t.Errorf("options %+v asked %v", o, h.asked)
	}
}

func TestAnIdentitysExtraFlagsAreLeftOutOnAnotherProgramAndTheCommandLineSaysSo(t *testing.T) {
	r := pinPickerRig(t)
	r.s.desk.CodexBin = "/usr/bin/true"
	withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{
		workspace.BackendCodex: {Program: tmuxdesk.ProgramCodex, Sandbox: "workspace-write", PromptFile: promptFileWith(t, "Hi.\n")},
	})
	flagged := litRole
	flagged.ExtraFlags = "--verbose"
	chooseIdentityFromMenu(r, flagged, "")
	toProgram(t, r.s, "Codex")
	if d := r.s.pickerView().Choices[lineIndex(t, r.s, "Command")].Detail; !strings.Contains(d, "extra_flags apply to Claude Code only, not Codex") {
		t.Errorf("command line %q", d)
	}
	if why := r.s.programProblem(r.s.agents.Picker); why != "" {
		t.Fatalf("refused: %q", why)
	}
	if o := r.startNamed(t, "lit"); o.Program != tmuxdesk.ProgramCodex || len(o.ExtraFlags) != 0 {
		t.Errorf("options %+v", o)
	}
}

func TestARestoreGivesTheIdentityOnTheProgramTheAgentRanOn(t *testing.T) {
	r, calls := resumeRig(t)
	var typed []string
	r.s.SetCodexPromptTyper(func(_ context.Context, _, text string) error {
		typed = append(typed, text)
		return nil
	})
	h := withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{
		workspace.BackendCodex: {Program: tmuxdesk.ProgramCodex, PromptFile: promptFileWith(t, "You read papers.\n")},
	})
	spec := RestoreSpec{Runtime: tree.RuntimeCodex, Dir: r.alpha.Path, Name: "lit", Role: "Lit", NoConversation: true}
	if _, err := r.s.RestoreAgent(t.Context(), spec); err != nil || len(*calls) != 1 || (*calls)[0].Program != tmuxdesk.ProgramCodex {
		t.Fatalf("err %v, starts %+v", err, *calls)
	}
	if len(h.asked) != 1 || h.asked[0] != "Lit on codex" {
		t.Errorf("asked %v", h.asked)
	}
	if len(typed) != 1 || !strings.HasPrefix(typed[0], "You read papers.") {
		t.Errorf("typed %q", typed)
	}
}

func TestAClaudeStartAgainKeepsACodexIdentitysPrompt(t *testing.T) {
	r, _ := resumeRig(t)
	prompt := promptFileWith(t, "You are Cx.\n")
	h := withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{
		workspace.BackendClaudeCode: {PromptFile: prompt, Model: "sonnet"},
	})
	opts := tmuxdesk.StartOptions{Name: "cx", Dir: r.alpha.Path}
	r.s.giveRoleBack(&opts, roleRecord{Role: "Cx"})
	r.s.roles.mu.Lock()
	note := r.s.roles.note
	r.s.roles.mu.Unlock()
	if opts.PromptFile != prompt || opts.Model != "sonnet" || note != "" {
		t.Errorf("options %+v note %q", opts, note)
	}
	if len(h.asked) != 1 || h.asked[0] != "Cx on claudecode" {
		t.Errorf("asked %v", h.asked)
	}
}

func specialistRig(t *testing.T) (*branchRig, *onHost, string) {
	t.Helper()
	r := newBranchRig(t, tree.RuntimeClaude)
	c := claudecode.New()
	c.Bin = "/usr/bin/true"
	r.s.claude = c
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(ws.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RolePath("lit.md"), []byte("---\nname: Lit\nkind: agent\nbackend: claudecode\nmodel.codex: gpt-5.4\n---\nYou read papers.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	prompt := promptFileWith(t, "You read papers.\n")
	h := withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{
		workspace.BackendCodex: {Program: tmuxdesk.ProgramCodex, Model: "gpt-5.4", Sandbox: "workspace-write", PromptFile: prompt},
	})
	return r, h, prompt
}

func TestASpecialistStartsOnTheProgramAndModelTheLeadAskedFor(t *testing.T) {
	r, h, _ := specialistRig(t)
	r.h.team = true
	r.s.syncTeamSetting()
	cmd, why := r.s.StartSpecialist(SpecialistStart{ProjectID: r.alpha.ID, Craft: "Lit", Name: "lit", Program: workspace.BackendCodex, Model: "gpt-5.5"})
	if cmd == nil || why != "" {
		t.Fatalf("why %q", why)
	}
	msg, _ := cmd().(AgentStartedMsg)
	if len(r.opts) != 1 || r.opts[0].Program != tmuxdesk.ProgramCodex || r.opts[0].Model != "gpt-5.5" {
		t.Fatalf("starts %+v", r.opts)
	}
	if len(h.asked) != 1 || h.asked[0] != "Lit on codex" {
		t.Errorf("asked %v", h.asked)
	}
	if !strings.HasPrefix(msg.FirstMessage, "You read papers.") || !strings.Contains(msg.FirstMessage, "arbor send NAME") {
		t.Errorf("first message %q", msg.FirstMessage)
	}
}

func TestASpecialistWithoutAModelTakesTheIdentitysLineForThatProgram(t *testing.T) {
	r, _, _ := specialistRig(t)
	cmd, why := r.s.StartSpecialist(SpecialistStart{ProjectID: r.alpha.ID, Craft: "Lit", Name: "lit", Program: workspace.BackendCodex})
	if cmd == nil || why != "" {
		t.Fatalf("why %q", why)
	}
	cmd()
	if len(r.opts) != 1 || r.opts[0].Model != "gpt-5.4" {
		t.Errorf("starts %+v", r.opts)
	}
}

func TestASpecialistsModelIsCheckedForItsProgram(t *testing.T) {
	r, _, _ := specialistRig(t)
	cmd, why := r.s.StartSpecialist(SpecialistStart{ProjectID: r.alpha.ID, Craft: "Lit", Name: "lit", Program: workspace.BackendCodex, Model: "not a model"})
	if cmd != nil || !strings.Contains(why, "can't go to Codex") || len(r.opts) != 0 {
		t.Errorf("cmd %v why %q", cmd != nil, why)
	}
	cmd, why = r.s.StartSpecialist(SpecialistStart{ProjectID: r.alpha.ID, Craft: "Lit", Name: "lit", Program: workspace.BackendOpenCode})
	if cmd != nil || !strings.HasPrefix(why, "OpenCode agents are started by you only, from the picker (c)") {
		t.Errorf("opencode: cmd %v why %q", cmd != nil, why)
	}
}

func TestTheIdentityLineSaysHowTheIdentityStartsOnThePickedProgram(t *testing.T) {
	r := pinPickerRig(t)
	r.s.desk.CodexBin = "/usr/bin/true"
	chooseIdentityFromMenu(r, litRole, "")
	s := r.s
	detail := func() string { return s.pickerView().Choices[lineIndex(t, s, "Identity: ")].Detail }
	if got := detail(); got != "claude, model opus" {
		t.Errorf("on Claude Code: %q", got)
	}
	toProgram(t, s, "Codex")
	if got := detail(); got != "codex, model gpt-5.5" {
		t.Errorf("on Codex: %q", got)
	}
	toProgram(t, s, "OpenCode")
	if got := detail(); got != "opencode" {
		t.Errorf("on OpenCode: %q", got)
	}
}

func TestTheModelLineRefusesAModelOfAnotherProgram(t *testing.T) {
	r := pinPickerRig(t)
	r.s.desk.CodexBin = "/usr/bin/true"
	s := r.s
	p := s.agents.Picker
	toProgram(t, s, "Codex")
	type1 := func(name string) {
		p.Cursor = lineIndex(t, s, "Model: ")
		press(s, "enter")
		if p.Menu == nil {
			t.Fatal("no model menu")
		}
		for i, it := range p.Menu.items {
			if it.other {
				p.Menu.cursor = i
			}
		}
		press(s, "enter")
		for _, c := range name {
			press(s, string(c))
		}
		press(s, "enter")
	}
	type1("opus")
	if p.Menu == nil || p.Menu.note != "opus is a Claude Code model, not one Codex starts on" || p.Model == "opus" {
		t.Fatalf("menu %+v model %q", p.Menu, p.Model)
	}
	press(s, "esc", "esc")
	p.Menu = nil
	type1("gpt-5.5")
	if p.Menu != nil || p.Model != "gpt-5.5" {
		t.Errorf("gpt-5.5: menu %+v model %q", p.Menu, p.Model)
	}
}
