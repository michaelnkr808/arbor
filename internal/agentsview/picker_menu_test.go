package agentsview

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The default row's text for several combinations of the picker's lines.
func TestDefaultRowLabels(t *testing.T) {
	lead := roleChoice(workspace.Role{Name: "Lead", Kind: workspace.RoleAgent, Backend: workspace.BackendClaudeCode})
	cases := []struct {
		name string
		row  AgentChoice
		want string
	}{
		{"plain", AgentChoice{Kind: ChoicePlain, Model: "sonnet", Where: "new worktree"}, "Claude Code · sonnet · new worktree"},
		{"default model", AgentChoice{Kind: ChoicePlain, Model: "", Where: "new worktree"}, "Claude Code · default · new worktree"},
		{"effort shown", AgentChoice{Kind: ChoicePlain, Model: "opus", Effort: "high", Where: "new worktree"}, "Claude Code · opus · high · new worktree"},
		{"project folder", AgentChoice{Kind: ChoicePlain, Model: "fable", Where: "project folder"}, "Claude Code · fable · project folder"},
		{"skip", AgentChoice{Kind: ChoicePlain, Model: "haiku", Where: "new worktree", PickSkip: true}, "Claude Code · haiku · new worktree · skip perms"},
		{"everything", AgentChoice{Kind: ChoicePlain, Model: "my-model", Effort: "max", Where: "project folder", PickSkip: true, Identity: &lead}, "Lead · my-model · max · project folder · skip perms"},
	}
	for _, c := range cases {
		if got := c.row.Label(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The lines under the default row, and what they say about where a value came from.
func TestPickerLinesNameTheirSource(t *testing.T) {
	role := roleChoice(workspace.Role{Name: "lab-b-planning", Kind: workspace.RoleAgent, Backend: workspace.BackendClaudeCode, Model: "fable", Effort: "high"})
	cases := []struct {
		name       string
		line       AgentChoice
		wantDetail string
	}{
		{"from the role", AgentChoice{Kind: choiceModel, Model: "fable", Identity: &role}, "from lab-b-planning"},
		{"overridden", AgentChoice{Kind: choiceModel, Model: "opus", ModelSet: true, Identity: &role}, "(lab-b-planning says fable)"},
		{"set to what the role says", AgentChoice{Kind: choiceModel, Model: "fable", ModelSet: true, Identity: &role}, "from lab-b-planning"},
		{"effort from the role", AgentChoice{Kind: choiceEffort, Effort: "high", Identity: &role}, "from lab-b-planning"},
		{"effort overridden", AgentChoice{Kind: choiceEffort, Effort: "", EffortSet: true, Identity: &role}, "(lab-b-planning says high)"},
		{"no identity", AgentChoice{Kind: choiceModel, Model: "opus"}, ""},
	}
	for _, c := range cases {
		if got := c.line.Detail(); got != c.wantDetail {
			t.Errorf("%s: %q, want %q", c.name, got, c.wantDetail)
		}
	}
	skipper := roleChoice(workspace.Role{Name: "Skipper", Kind: workspace.RoleAgent, Backend: workspace.BackendClaudeCode})
	skipper.Skip = true
	perms := AgentChoice{Kind: choicePerms, Identity: &skipper}
	if perms.Label() != "Permissions: skip" || perms.Detail() != "from Skipper" {
		t.Errorf("permissions from a role: %q / %q", perms.Label(), perms.Detail())
	}
	perms.PickSkip = true // the owner's own switch: no longer "from" the role
	if perms.Detail() == "from Skipper" {
		t.Errorf("the owner's switch still says it is the role's: %q", perms.Detail())
	}
}

// Choosing an identity fills Model and Effort from the role and forgets earlier
// changes; none and a role that names nothing go back to the Settings values.
func TestChoosingAnIdentityStartsTheLinesOver(t *testing.T) {
	p := &agentPicker{
		DefaultModel: "sonnet", DefaultEffort: "low",
		Identities: []AgentChoice{
			roleChoice(workspace.Role{Name: "Lead", Model: "opus", Effort: "high"}),
			roleChoice(workspace.Role{Name: "Plain"}),
		},
	}
	p.Model, p.Effort = p.DefaultModel, p.DefaultEffort
	p.chooseIdentity(0)
	if p.Model != "opus" || p.Effort != "high" || p.ModelSet || p.EffortSet || p.Identity == nil {
		t.Errorf("Lead: %+v", p)
	}
	p.Model, p.ModelSet = "haiku", true // an override
	p.chooseIdentity(1)
	if p.Model != "sonnet" || p.Effort != "low" || p.ModelSet {
		t.Errorf("Plain: model %q effort %q set %v", p.Model, p.Effort, p.ModelSet)
	}
	p.chooseIdentity(0)
	p.chooseIdentity(-1)
	if p.Identity != nil || p.Model != "sonnet" || p.Effort != "low" {
		t.Errorf("none: %+v", p)
	}
}

// What a picker line the owner changed does to the options of a role.
func TestAgentOptionsModelAndEffortOverride(t *testing.T) {
	s, h, _, _ := newState(t)
	role := roleChoice(workspace.Role{Name: "Lead"})
	cases := []struct {
		name     string
		resolved tmuxdesk.StartOptions
		choice   AgentChoice
		model    string
		args     []string
	}{
		{"role keeps its own", tmuxdesk.StartOptions{Model: "opus", Args: []string{"--effort", "high"}}, AgentChoice{Model: "sonnet", Effort: "max"}, "opus", []string{"--effort", "high"}},
		{"role names none: the picker's", tmuxdesk.StartOptions{}, AgentChoice{Model: "sonnet", Effort: "max"}, "sonnet", []string{"--effort", "max"}},
		{"model changed", tmuxdesk.StartOptions{Model: "opus", Args: []string{"--effort", "high"}}, AgentChoice{Model: "haiku", ModelSet: true}, "haiku", []string{"--effort", "high"}},
		{"effort changed", tmuxdesk.StartOptions{Model: "opus", Args: []string{"--effort", "high"}}, AgentChoice{Model: "sonnet", Effort: "low", EffortSet: true}, "opus", []string{"--effort", "low"}},
		{"effort set to default", tmuxdesk.StartOptions{Args: []string{"--effort", "high"}}, AgentChoice{EffortSet: true}, "", nil},
		{"model set to default", tmuxdesk.StartOptions{Model: "opus"}, AgentChoice{ModelSet: true}, "", nil},
		{"codex is left alone", tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, Model: "gpt-6", Effort: "low"}, AgentChoice{Model: "opus", ModelSet: true, Effort: "max", EffortSet: true}, "gpt-6", nil},
	}
	for _, c := range cases {
		h.resolved = c.resolved
		choice := c.choice
		choice.Kind, choice.Role = role.Kind, role.Role
		got, problem := s.AgentOptions(choice, "n1")
		if problem != "" {
			t.Fatalf("%s: %s", c.name, problem)
		}
		if got.Model != c.model || !slices.Equal(got.Args, c.args) {
			t.Errorf("%s: model %q args %v, want %q %v", c.name, got.Model, got.Args, c.model, c.args)
		}
		if c.resolved.Program == tmuxdesk.ProgramCodex && (got.Effort != "low" || strings.Contains(strings.Join(got.Args, " "), "effort")) {
			t.Errorf("%s: codex options %+v", c.name, got)
		}
	}
	// a plain agent: the model and the flag come straight from the picker
	plain, _ := s.AgentOptions(AgentChoice{Kind: ChoicePlain, Model: "fable", Effort: "xhigh"}, "n2")
	if plain.Model != "fable" || !slices.Equal(plain.Args, []string{"--effort", "xhigh"}) {
		t.Errorf("plain: %+v", plain)
	}
	none, _ := s.AgentOptions(AgentChoice{Kind: ChoicePlain, Model: "fable"}, "n3")
	if none.Args != nil {
		t.Errorf("no effort still gave args: %v", none.Args)
	}
}
