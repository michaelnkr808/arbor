package agentsview

import (
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const hydrogenLines = "gemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\ngemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\nplain\tPlain Model\n"

func listsOf(t *testing.T) {
	t.Helper()
	old := listModels
	listModels = func(_ context.Context, k programs.Kind) (modellist.Result, error) {
		models := []modellist.Model{{Name: "first-model"}, {Name: "second-model"}}
		if k.IsAntigravity() {
			models = modellist.ParseTabLines(hydrogenLines, "")
		}
		res := modellist.Result{Models: models}
		for _, m := range models {
			res.Names = append(res.Names, m.Name)
		}
		return res, nil
	}
	t.Cleanup(func() { listModels = old })
}

type fixedIdentity struct {
	program       string
	onPath        func(t *testing.T)
	model, effort string
}

func fixedIdentities() []fixedIdentity {
	return []fixedIdentity{
		{workspace.BackendGrok, func(t *testing.T) { grokOnPath(t, true) }, "first-model", "low"},
		{workspace.BackendAntigravity, agyOnPath, "gemini-4-hydrogen-high", "low"},
		{workspace.BackendMuse, museOnPath, "first-model", "low"},
	}
}

func identityPicker(t *testing.T, c fixedIdentity) *startRig {
	t.Helper()
	c.onPath(t)
	listsOf(t)
	k := programs.ByID(c.program)
	r := pinPickerRig(t)
	withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{
		c.program: {Program: k.Program, Model: c.model, Effort: c.effort, PromptFile: promptFileWith(t, "You are Fx.\n")},
	})
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Fx", Kind: workspace.RoleAgent, Backend: c.program, Model: c.model, Effort: c.effort}))
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	return r
}

func landLists(t *testing.T, r *startRig) {
	t.Helper()
	cmd := r.s.fetchModels(r.s.agents.Picker)
	if cmd == nil {
		t.Fatal("no list read")
	}
	msg, ok := cmd().(listedModelsMsg)
	if !ok {
		t.Fatal("no list message")
	}
	r.s.handleListedModels(msg)
}

func identityLine(t *testing.T, s *State, prefix string) string {
	t.Helper()
	return s.agents.Picker.Choices[lineIndex(t, s, prefix)].Label()
}

func TestThePickerStartsAnIdentityOnItsModelAndEffort(t *testing.T) {
	for _, c := range fixedIdentities() {
		for _, landed := range []bool{false, true} {
			t.Run(programs.ByID(c.program).Name, func(t *testing.T) {
				r := identityPicker(t, c)
				if landed {
					landLists(t, r)
				}
				if got := identityLine(t, r.s, "Effort: "); got != "Effort: low" {
					t.Errorf("landed %v: %q", landed, got)
				}
				want := [2]string{c.model, c.effort}
				if c.program == workspace.BackendAntigravity {
					want = [2]string{"gemini-4-hydrogen-low", ""}
				}
				if o := r.startNamed(t, "fx"); o.Model != want[0] || o.Effort != want[1] {
					t.Errorf("landed %v: options %+v", landed, o)
				}
				if st := r.s.agents.Started["fx"]; st.Model != want[0] || st.Effort != want[1] {
					t.Errorf("landed %v: record %+v", landed, st)
				}
			})
		}
	}
}

func TestDefaultInThePickerDropsTheIdentitysModelAndEffort(t *testing.T) {
	for _, c := range fixedIdentities() {
		t.Run(programs.ByID(c.program).Name, func(t *testing.T) {
			r := identityPicker(t, c)
			landLists(t, r)
			p := r.s.agents.Picker
			for _, line := range []string{"Model: ", "Effort: "} {
				p.Cursor = lineIndex(t, r.s, line)
				press(r.s, "enter")
				p.Menu.cursor = 0
				press(r.s, "enter")
			}
			if o := r.startNamed(t, "fx"); o.Model != "" || o.Effort != "" {
				t.Errorf("options %+v", o)
			}
		})
	}
}

func TestAnIdentityOnALevelsOwnNameShowsTheModelAndTheLevel(t *testing.T) {
	r := identityPicker(t, fixedIdentity{workspace.BackendAntigravity, agyOnPath, "gemini-4-hydrogen-low", ""})
	landLists(t, r)
	if m, e := identityLine(t, r.s, "Model: "), identityLine(t, r.s, "Effort: "); m != "Model: Gemini 4 Hydrogen" || e != "Effort: low" {
		t.Errorf("%q %q", m, e)
	}
	if o := r.startNamed(t, "fx"); o.Model != "gemini-4-hydrogen-low" || o.Effort != "" {
		t.Errorf("options %+v", o)
	}
}

func TestAWorkersEffortReachesItsStartOrIsRefusedBeforeIt(t *testing.T) {
	for _, c := range fixedIdentities() {
		t.Run(programs.ByID(c.program).Name, func(t *testing.T) {
			r, _ := workerRig(t)
			c.onPath(t)
			listsOf(t)
			cmd, why := r.s.StartWorker(WorkerStart{ProjectID: r.alpha.ID, Parent: "boss", Name: "w1", Program: c.program, Model: c.model, Effort: c.effort, Task: "x"})
			if cmd == nil {
				t.Fatalf("refused: %q", why)
			}
			msg, _ := cmd().(AgentStartedMsg)
			want := [2]string{c.model, c.effort}
			if c.program == workspace.BackendAntigravity {
				want = [2]string{"gemini-4-hydrogen-low", ""}
			}
			if msg.Err != nil || len(r.opts) != 1 || r.opts[0].Model != want[0] || r.opts[0].Effort != want[1] {
				t.Errorf("err %v starts %+v", msg.Err, r.opts)
			}
		})
	}
}

func TestAStartAgainKeepsTheRecordedModelAndEffort(t *testing.T) {
	for _, c := range []struct{ program, model, effort, want string }{
		{"grok", "grok-4", "high", "high"},
		{"muse", "muse-large", "ultra", "ultra"},
		{"agy", "gemini-4-hydrogen-low", "", ""},
	} {
		opts := tmuxdesk.StartOptions{Program: c.program}
		launchBack(&opts, c.model, c.effort)
		if opts.Model != c.model || opts.Effort != c.want {
			t.Errorf("%s: %+v", c.program, opts)
		}
	}
}

func TestTheEffortLineOfAnIdentityWithNoProgramNamesNoUnknownOne(t *testing.T) {
	r := pinPickerRig(t)
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Anyone", Kind: workspace.RoleAgent}))
	p.chooseIdentity(len(p.Identities) - 1)
	p.pickedProgram = ""
	r.s.syncPicker(p)
	for _, line := range []string{"Model: ", "Effort: "} {
		if d := r.s.pickerView().Choices[lineIndex(t, r.s, line)].Detail; strings.Contains(d, "unknown program") {
			t.Errorf("%s%q", line, d)
		}
	}
	p.Cursor = lineIndex(t, r.s, "Model: ")
	press(r.s, "enter")
	if note := r.s.pickerView().Note; !strings.Contains(note, "on the Program line first. ") {
		t.Errorf("note %q", note)
	}
}
