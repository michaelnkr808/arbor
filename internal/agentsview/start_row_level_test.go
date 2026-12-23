package agentsview

import (
	"errors"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestCodexSaysAnIdentitysEffortIsNotCheckedWhenItsListCantBeRead(t *testing.T) {
	r := identityPicker(t, fixedIdentity{workspace.BackendCodex, func(*testing.T) {}, "luna", "ultra"})
	r.s.desk.CodexBin = "/usr/bin/true"
	onlyList(t, modellist.Result{}, errors.New("no network"))
	landLists(t, r)
	c := r.s.pickerView().Choices[lineIndex(t, r.s, "Effort: ")]
	if c.Name != "Effort: ultra" || c.Detail != "not checked: Arbor couldn't read Codex's model list" {
		t.Errorf("%q %q", c.Name, c.Detail)
	}
	if o := r.startNamed(t, "fx"); o.Effort != "ultra" {
		t.Errorf("%+v", o)
	}
}

func TestAFixedIdentitysStartRowSaysItCantStartWhenItsLevelIsRefused(t *testing.T) {
	for _, c := range []struct {
		id  fixedIdentity
		res modellist.Result
	}{
		{fixedIdentity{workspace.BackendCodex, func(*testing.T) {}, "luna", "xhigh"}, codexLunaList()},
		{fixedIdentity{workspace.BackendAntigravity, agyOnPath, "gemini-4-hydrogen-high", "max"}, hydrogenList(hydrogenLines)},
	} {
		r := identityPicker(t, c.id)
		r.s.desk.CodexBin = "/usr/bin/true"
		onlyList(t, c.res, nil)
		landLists(t, r)
		p := r.s.agents.Picker
		if got := p.Choices[0].Label(); !strings.HasPrefix(got, "Fx · can't start · ") {
			t.Errorf("%s: %q", c.id.program, got)
		}
		p.Effort, p.EffortSet = "", true
		r.s.syncPicker(p)
		if got := p.Choices[0].Label(); strings.Contains(got, "can't start") {
			t.Errorf("%s after default: %q", c.id.program, got)
		}
	}
}

func TestTheStartRowShowsOneLevelForAnAntigravityModel(t *testing.T) {
	for _, landed := range []string{"loading", "listed", "failed"} {
		r := identityPicker(t, fixedIdentity{workspace.BackendAntigravity, agyOnPath, "gemini-4-hydrogen-low", "high"})
		switch landed {
		case "listed":
			landLists(t, r)
		case "failed":
			onlyList(t, modellist.Result{}, errors.New("no network"))
			landLists(t, r)
		}
		got := r.s.agents.Picker.Choices[0].Label()
		if !strings.Contains(got, " · high") || strings.Contains(got, "-low") {
			t.Errorf("%s: %q", landed, got)
		}
	}
}
