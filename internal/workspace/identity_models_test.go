package workspace

import (
	"strings"
	"testing"
)

func TestModelAndEffortLinesAreTakenForEveryLimitedProgram(t *testing.T) {
	for program, effort := range map[string]string{BackendGrok: "minimal", BackendAntigravity: "low", BackendMuse: "ultra"} {
		head := "---\nname: X\nkind: agent\nbackend: any\n"
		r, err := parseRole("x.md", head+"model."+program+": some-model\neffort."+program+": "+effort+"\n---\n")
		if err != nil {
			t.Errorf("%s: %v", program, err)
			continue
		}
		if on := r.On(program); on.Model != "some-model" || on.Effort != effort {
			t.Errorf("%s: %+v", program, on)
		}
		if _, err := parseRole("x.md", head+"effort."+program+": enormous\n---\n"); err == nil || !strings.Contains(err.Error(), "is not one of") {
			t.Errorf("%s: a made-up level: %v", program, err)
		}
		if err := CheckSpecialistOn(r, program, "other-model"); err != nil {
			t.Errorf("%s: %v", program, err)
		}
	}
}

func TestAWorkersEffortIsCheckedAsItsStartChecksIt(t *testing.T) {
	for _, c := range []struct{ program, model, effort, want string }{
		{BackendGrok, "", "high", ""},
		{BackendGrok, "", "ultra", "has no effort"},
		{BackendMuse, "", "ultra", ""},
		{BackendAntigravity, "gemini-x", "low", ""},
		{BackendAntigravity, "gemini-x", "ultra", "has no effort"},
		{BackendAntigravity, "", "low", "needs --model too"},
		{BackendOpenCode, "", "low", "takes no effort level"},
	} {
		_, err := CheckWorkerOn(Role{}, false, c.program, c.model, c.effort)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	with := Role{Name: "X", Kind: RoleAgent, Models: map[string]string{BackendAntigravity: "gemini-x"}}
	if _, err := CheckWorkerOn(with, true, BackendAntigravity, "", "low"); err != nil {
		t.Errorf("the identity's model: %v", err)
	}
}
