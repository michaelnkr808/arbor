package agentsview

import (
	"fmt"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func pinPickerRig(t *testing.T) *startRig {
	t.Helper()
	r := newStartRig(t)
	c := claudecode.New()
	c.Bin = "/usr/bin/true"
	r.s.claude = c
	r.h.stages = nil
	r.s.openPickerFor(startTarget{})
	if r.s.agents.Picker == nil {
		t.Fatalf("picker did not open: %q", r.h.notice)
	}
	r.s.agents.Picker.Identities = append(r.s.agents.Picker.Identities, roleChoice(workspace.Role{Name: "Cx", Kind: workspace.RoleAgent, Backend: workspace.BackendCodex}))
	press(r.s, "j", "enter")
	return r
}

func (r *startRig) startNamed(t *testing.T, name string) tmuxdesk.StartOptions {
	t.Helper()
	r.s.agents.Picker.Cursor = 0
	press(r.s, "enter")
	if len(r.h.stages) == 0 || r.h.stages[len(r.h.stages)-1] != StageAgentName {
		t.Fatalf("no name question: %v %q", r.h.stages, r.h.notice)
	}
	cmd := r.s.AcceptAgentNameInFolder(name)
	if cmd == nil {
		t.Fatalf("no start: %q", r.h.notice)
	}
	_, _ = r.s.Update(cmd())
	if len(r.opts) != 1 {
		t.Fatalf("starts %+v, notice %q", r.opts, r.h.notice)
	}
	return r.opts[0]
}

func pinWords(o tmuxdesk.StartOptions, dir string) string {
	if o.Dir == dir {
		o.Dir = "<dir>"
	}
	if o.ProjectID != "" {
		o.ProjectID = "<project>"
	}
	o.Taken = nil
	o.SeriesOf = ""
	return fmt.Sprintf("%+v", o)
}

func TestThePickersClaudeStartIsPinned(t *testing.T) {
	r := pinPickerRig(t)
	o := r.startNamed(t, "n1")
	want := "{Program: Name:n1 Asked:n1 Dir:<dir> Args:[] ExtraFlags:[] PromptFile: Effort: Sandbox: SkipPermissions:false Permission: Model:sonnet ExtraEnv:map[] ProjectID:<project> Fork:<nil> NameAsSession:true Resume: SessionID: Again: NoLeftover:false Taken:<nil> SeriesOf: unset:[] openCodeConfig: mcp:<nil>}"
	if got := pinWords(o, r.h.project.Path); got != want {
		t.Errorf("the Claude start changed:\n got %s\nwant %s", got, want)
	}
}

func TestThePickersCodexIdentityStartIsPinned(t *testing.T) {
	r := pinPickerRig(t)
	r.h.resolved = tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, Model: "gpt-x", Effort: "low", Sandbox: "workspace-write"}
	p := r.s.agents.Picker
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	o := r.startNamed(t, "cx")
	want := "{Program:codex Name:cx Asked:cx Dir:<dir> Args:[] ExtraFlags:[] PromptFile: Effort:low Sandbox:workspace-write SkipPermissions:false Permission: Model:gpt-x ExtraEnv:map[] ProjectID:<project> Fork:<nil> NameAsSession:false Resume: SessionID: Again: NoLeftover:false Taken:<nil> SeriesOf: unset:[] openCodeConfig: mcp:<nil>}"
	if got := pinWords(o, r.h.project.Path); got != want {
		t.Errorf("the Codex identity start changed:\n got %s\nwant %s", got, want)
	}
}
