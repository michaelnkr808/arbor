package agentsview

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func ocIdentityRig(t *testing.T, model string) (*startRig, string) {
	t.Helper()
	r := ocPickerRig(t, true)
	prompt := filepath.Join(t.TempDir(), "ox.md")
	if err := os.WriteFile(prompt, []byte("You are Ox.\n\nRead the brief first.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: "opencode", PromptFile: prompt, Model: model}
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Ox", Kind: workspace.RoleAgent, Backend: workspace.BackendOpenCode, Model: model}))
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	return r, prompt
}

func TestAnOpenCodeIdentityStartsOpenCodeWithItsPromptFileAndModel(t *testing.T) {
	r, _ := ocIdentityRig(t, "opencode/big-pickle")
	s := r.s
	if got := s.agents.Picker.Choices[lineIndex(t, s, "Program: ")].Label(); got != "Program: OpenCode" {
		t.Errorf("program line %q", got)
	}
	if got := s.agents.Picker.Choices[lineIndex(t, s, "Model: ")].Label(); !strings.Contains(got, "opencode/big-pickle") {
		t.Errorf("model line %q", got)
	}
	if d := s.pickerView().Choices[lineIndex(t, s, "Command")].Detail; d != "opencode …" {
		t.Errorf("command %q", d)
	}
	o := r.startNamed(t, "ox")
	if o.Program != "opencode" || o.Model != "opencode/big-pickle" || o.Effort != "" || o.SkipPermissions || len(o.Args) != 0 || len(o.ExtraFlags) != 0 || o.Permission != "" {
		t.Errorf("options %+v", o)
	}
	data, err := os.ReadFile(o.PromptFile)
	if err != nil || !strings.Contains(string(data), "You are Ox.") {
		t.Errorf("prompt file %q: %q %v", o.PromptFile, data, err)
	}
	if _, ok := o.ExtraEnv["ARBOR_LEAD_PROMPT"]; ok {
		t.Errorf("env %v", o.ExtraEnv)
	}
}

func TestAnOpenCodeIdentityWithNoModelStartsOnOpenCodesOwn(t *testing.T) {
	r, _ := ocIdentityRig(t, "")
	if got := r.s.agents.Picker.Choices[lineIndex(t, r.s, "Model: ")].Label(); strings.Contains(got, "opus") || strings.Contains(got, "sonnet") {
		t.Errorf("model line %q", got)
	}
	if o := r.startNamed(t, "ox"); o.Model != "" || o.Effort != "" || o.PromptFile == "" {
		t.Errorf("options %+v", o)
	}
}

func TestAnOpenCodeIdentityShowsOpenCodesWarningAndRefusesSkipFlagsModelAndEffort(t *testing.T) {
	r, _ := ocIdentityRig(t, "")
	s, p := r.s, r.s.agents.Picker
	if d := s.pickerView().Choices[lineIndex(t, s, "Permissions")].Detail; d != "fixed" {
		t.Errorf("permissions %q", d)
	}
	if p.warning() != programs.ByID(programs.IDOpenCode).Warning {
		t.Errorf("warning %q", p.warning())
	}
	s.openFlagsBox(p)
	if p.Menu != nil || !strings.Contains(r.h.notice, "is an OpenCode identity: extra flags are for Claude Code agents only") {
		t.Errorf("flags box %v notice %q", p.Menu != nil, r.h.notice)
	}
	s.openMenu(p, choiceModel)
	if p.Menu == nil || len(p.Menu.items) < 2 || p.Menu.items[0].dim {
		t.Errorf("model menu %+v", p.Menu)
	}
	p.Menu = nil
	for _, kind := range []ChoiceKind{choiceEffort} {
		s.openMenu(p, kind)
		if p.Menu == nil || len(p.Menu.items) != 1 || !p.Menu.items[0].dim || p.Menu.items[0].refusal == "" {
			t.Errorf("menu %d %+v", kind, p.Menu)
		}
		p.Menu = nil
	}
	p.Cursor = lineIndex(t, s, "Permissions")
	press(s, "tab")
	if o := r.startNamed(t, "ox"); o.SkipPermissions {
		t.Errorf("options %+v", o)
	}
}

func TestAnOpenCodeIdentityAsksTheNameQuestionWithOpenCodesWarning(t *testing.T) {
	r, _ := ocIdentityRig(t, "")
	r.s.agents.Picker.Cursor = 0
	press(r.s, "enter")
	if w := r.s.NameQuestionWarning(); w != programs.ByID(programs.IDOpenCode).Warning {
		t.Errorf("name question warning %q", w)
	}
}

func TestAnotherProgramsIdentityStartsInOpenCode(t *testing.T) {
	r := ocPickerRig(t, true)
	s, p := r.s, r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Gx", Kind: workspace.RoleAgent, Backend: workspace.BackendClaudeCode}))
	p.chooseIdentity(len(p.Identities) - 1)
	s.syncPicker(p)
	toProgram(t, s, "OpenCode")
	if why := s.programProblem(p); why != "" {
		t.Errorf("problem %q", why)
	}
}

func ocInstructions(t *testing.T, path string, args []string) []string {
	t.Helper()
	i := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "OPENCODE_CONFIG=") })
	if i < 0 {
		t.Fatalf("%s: no OpenCode settings in the start: %q", path, args)
	}
	data, err := os.ReadFile(strings.TrimPrefix(args[i], "OPENCODE_CONFIG="))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Model        string
		Instructions []string
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("%s: %q %v", path, data, err)
	}
	if got.Model != ocPicked {
		t.Errorf("%s: model %q", path, got.Model)
	}
	return got.Instructions
}

func ocIdentityAgainRig(t *testing.T, resolved tmuxdesk.StartOptions, bad string) (*branchRig, func() []string) {
	t.Helper()
	r, made := ocModelRig(t)
	for _, n := range r.h.tree.Children(tree.RootID) {
		if n.ClaudeID == "oc" {
			n.AgentRole = "Ox"
		}
	}
	r.s.syncRoles()
	r.h.resolved, r.h.resolveBad = resolved, bad
	return r, made
}

func TestEveryStartAgainOfAnOpenCodeIdentityGivesItsPromptFileBack(t *testing.T) {
	prompt := filepath.Join(t.TempDir(), "ox.md")
	if err := os.WriteFile(prompt, []byte("You are Ox.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ox := tmuxdesk.StartOptions{Program: "opencode", PromptFile: prompt}
	check := func(path string, args []string) {
		t.Helper()
		got := ocInstructions(t, path, args)
		if len(got) != 1 {
			t.Fatalf("%s: instructions %q", path, got)
		}
		data, err := os.ReadFile(got[0])
		if err != nil || !strings.Contains(string(data), "You are Ox.") {
			t.Errorf("%s: %q %v", path, data, err)
		}
	}

	r, made := ocIdentityAgainRig(t, ox, "")
	if _, err := r.s.ResumeAgent(context.Background(), "opencode", ocNamed, r.alpha.Path, "oc", false); err != nil {
		t.Fatal(err)
	}
	check("w and :restart", made())

	r, made = ocIdentityAgainRig(t, ox, "")
	if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: "opencode", ID: ocNamed, Dir: r.alpha.Path, Name: "oc", Model: ocPicked, Role: "Ox"}); err != nil {
		t.Fatal(err)
	}
	check("R", made())

	r, made = ocIdentityAgainRig(t, ox, "")
	id, err := tmuxdesk.NewOpenCodeSessionID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.StartOpenCodeFresh(context.Background(), r.alpha.Path, "oc", id); err != nil {
		t.Fatal(err)
	}
	check(":close", made())
}

func TestAStartAgainOfAnOpenCodeAgentWhoseIdentityChangedSaysItStartedWithoutIt(t *testing.T) {
	for why, c := range map[string]struct {
		resolved tmuxdesk.StartOptions
		bad      string
		want     string
	}{
		"gone": {bad: "Ox was not found", want: "Ox was not found"},
	} {
		r, made := ocIdentityAgainRig(t, c.resolved, c.bad)
		if _, err := r.s.ResumeAgent(context.Background(), "opencode", ocNamed, r.alpha.Path, "oc", false); err != nil {
			t.Fatal(err)
		}
		if got := ocInstructions(t, why, made()); len(got) != 0 {
			t.Errorf("%s: instructions %q", why, got)
		}
		r.s.roles.mu.Lock()
		note := r.s.roles.note
		r.s.roles.mu.Unlock()
		if !strings.Contains(note, "oc started without its Ox identity: "+c.want) {
			t.Errorf("%s: note %q", why, note)
		}
	}
}

func TestALeadsRequestForAnOpenCodeIdentityIsRefused(t *testing.T) {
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
	if err := os.WriteFile(ws.RolePath("ox.md"), []byte("---\nname: Ox\nkind: agent\nbackend: opencode\n---\nYou are Ox.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	prompt := filepath.Join(t.TempDir(), "ox.md")
	if err := os.WriteFile(prompt, []byte("You are Ox.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: "opencode", PromptFile: prompt}
	cmd, why := r.s.StartSpecialist(SpecialistStart{ProjectID: r.alpha.ID, Craft: "Ox", Name: "ox"})
	if cmd != nil || !strings.Contains(why, "Ox is an OpenCode identity") || !strings.Contains(why, "only you start one, from the picker") || len(r.opts) != 0 {
		t.Errorf("cmd %v why %q starts %+v", cmd != nil, why, r.opts)
	}
}

func TestAnOpenCodeIdentitysPromptFileCarriesTheProjectLines(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	prompt := filepath.Join(t.TempDir(), "ox.md")
	if err := os.WriteFile(prompt, []byte("You are Ox.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := tmuxdesk.StartOptions{Program: "opencode", Name: "ox", Dir: r.alpha.Path, PromptFile: prompt}
	r.run(t, r.s.startAgentAs(opts, r.alpha.ID, "", false, "Ox", true))
	got := r.opts[len(r.opts)-1]
	if got.Program != "opencode" || len(got.Args) != 0 || got.PromptFile == "" {
		t.Fatalf("options %+v", got)
	}
	text := readText(t, got.PromptFile)
	if !strings.HasPrefix(text, "You are Ox.") || !strings.Contains(text, "You are a specialist in") || !strings.Contains(text, ws.TeamPath(r.alpha.ID)) {
		t.Errorf("prompt %q", text)
	}
	plain := tmuxdesk.StartOptions{Program: "opencode", Name: "oy", Dir: r.alpha.Path}
	r.run(t, r.s.startAgentAs(plain, r.alpha.ID, "", false, "", false))
	if got := r.opts[len(r.opts)-1]; got.PromptFile == "" || !strings.Contains(readText(t, got.PromptFile), ws.BriefPath(r.alpha.ID)) {
		t.Errorf("an OpenCode start with no identity got the prompt file %q", got.PromptFile)
	}
}

func TestAnOpenCodeIdentityStartRefusesAKeyFromAPaste(t *testing.T) {
	openCodeOnPath(t, true)
	ox := workspace.Role{Name: "Ox", Kind: workspace.RoleAgent, Backend: workspace.BackendOpenCode}
	pasted := AgentChoice{Kind: choiceRole, Role: ox, from: &agentPicker{armPasted: true}}
	orphan := AgentChoice{Kind: choiceRole, Role: ox}
	for name, c := range map[string]AgentChoice{"pasted": pasted, "no picker": orphan} {
		r := newBranchRig(t, tree.RuntimeClaude)
		r.h.resolved = tmuxdesk.StartOptions{Program: "opencode", PromptFile: filepath.Join(t.TempDir(), "ox.md")}
		folder := r.s.startAgent(c, "ox")
		worktree := r.s.startAgentInWorktree(&wherePlan{Choice: c, Name: "ox", Base: "main"})
		if folder != nil || worktree != nil || len(r.opts) != 0 || !strings.Contains(r.h.notice, "came in a paste") || !strings.Contains(r.h.notice, programs.ByID(programs.IDOpenCode).Warning) {
			t.Errorf("%s: folder %v worktree %v starts %d notice %q", name, folder != nil, worktree != nil, len(r.opts), r.h.notice)
		}
	}
}
