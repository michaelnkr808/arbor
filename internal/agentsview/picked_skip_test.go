package agentsview

import (
	"context"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func modePicker(t *testing.T) (*startRig, *agentPicker) {
	t.Helper()
	r := ownModeRig(t)
	p := r.s.agents.Picker
	for _, role := range []workspace.Role{{Name: "Ax", Permission: "auto"}, {Name: "Bx", Permission: "plan"}, {Name: "Cx"}} {
		role.Kind, role.Backend = workspace.RoleAgent, programs.IDClaudeCode
		p.Identities = append(p.Identities, roleChoice(role))
	}
	return r, p
}

func TestTabOnAnIdentityWithAModeIsForThatIdentityAlone(t *testing.T) {
	r, p := modePicker(t)
	skips := func(name string) bool {
		t.Helper()
		for i, c := range p.Identities {
			if c.identityName() == name {
				p.chooseIdentity(i)
			}
		}
		r.s.syncPicker(p)
		return p.Choices[0].PickSkip
	}
	skips("Ax")
	press(r.s, "tab")
	if !skips("Ax") || skips("Bx") || skips("Cx") {
		t.Error("the skip picked for one identity reached another, or did not hold")
	}
	press(r.s, "tab")
	if !skips("Cx") || skips("Bx") {
		t.Error("the run's own switch reached an identity that names a mode")
	}
}

func TestASkipPickedWithTabComesBackHoweverTheAgentIsStartedAgain(t *testing.T) {
	picked := AgentStartedMsg{Skip: true}.withRole("Lead", tmuxdesk.StartOptions{SkipPermissions: true})
	check := func(name string, calls []tmuxdesk.StartOptions, err error) {
		t.Helper()
		if err != nil || len(calls) != 1 {
			t.Fatalf("%s: %d starts, %v", name, len(calls), err)
		}
		if o := calls[0]; !o.SkipPermissions || o.Permission != "" {
			t.Errorf("%s: skip %v mode %q, want skip alone", name, o.SkipPermissions, o.Permission)
		}
	}
	rig := func() (*branchRig, *[]tmuxdesk.StartOptions) {
		r, calls := resumeRig(t)
		n := askedRecord(t, r, "own", "own")
		n.SkipPermissions, n.AgentPermission, n.AgentRole = picked.Skip, picked.Permission, picked.Role
		r.s.syncRoles()
		return r, calls
	}
	r, calls := rig()
	_, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "own", true)
	check(":restart and w", *calls, err)
	r, calls = rig()
	_, err = r.s.StartFresh(context.Background(), r.alpha.Path, "own", true)
	check("a new conversation", *calls, err)
	s, dir, restored := restoreRig(t)
	spec := RestoreSpec{ID: "conv", Dir: dir, Name: "keen", Skip: picked.Skip, Permission: picked.Permission, Role: picked.Role}
	_, err = s.RestoreAgent(context.Background(), spec)
	check("R", *restored, err)
	s.NoteRestarted(spec, Restored{Name: "keen", Pane: "%5", PID: 55})
	if !s.agents.Started["keen"].Skip {
		t.Error("the record lost the skip that was picked")
	}
}

func TestAnOldRecordOfSkipAndAModeNoLongerSaysSkipOnceRestarted(t *testing.T) {
	s, dir, _ := restoreRig(t)
	spec := RestoreSpec{ID: "conv", Dir: dir, Name: "keen", Skip: true, Permission: "auto"}
	res, err := s.RestoreAgent(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	s.NoteRestarted(spec, res)
	if got := s.agents.Started["keen"]; got.Skip || got.Permission != "auto" {
		t.Errorf("record %+v, want auto and no skip", got)
	}
}
