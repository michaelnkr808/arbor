package agentsview

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func codexLunaList() modellist.Result {
	return modellist.Result{Names: []string{"luna"}, Models: []modellist.Model{{Name: "luna", Display: "Luna", Efforts: []string{"low", "medium"}}}}
}

func hydrogenList(lines string) modellist.Result {
	res := modellist.Result{Models: modellist.ParseTabLines(lines, "")}
	for _, m := range res.Models {
		res.Names = append(res.Names, m.Name)
	}
	return res
}

func onlyList(t *testing.T, res modellist.Result, err error) {
	t.Helper()
	was := listModels
	listModels = func(context.Context, programs.Kind) (modellist.Result, error) { return res, err }
	t.Cleanup(func() { listModels = was })
}

func TestAnIdentitysEffortTheModelDoesNotTakeRefusesTheStartUntilAnotherIsPicked(t *testing.T) {
	agy := func(model, effort string) fixedIdentity {
		return fixedIdentity{workspace.BackendAntigravity, agyOnPath, model, effort}
	}
	for _, c := range []struct {
		name   string
		id     fixedIdentity
		res    modellist.Result
		err    error
		reason string
	}{
		{"Antigravity's list fails", agy("gemini-4-hydrogen-high", "low"), modellist.Result{}, errors.New("no network"), "could not be listed"},
		{"Antigravity's model lacks the level", agy("gemini-4-hydrogen-high", "max"), hydrogenList(hydrogenLines), nil, "doesn't take max"},
		{"Antigravity's model has no levels", agy("plain", "low"), hydrogenList(hydrogenLines), nil, "No levels are listed"},
		{"Antigravity doesn't list the model", agy("gemini-9", "low"), hydrogenList(hydrogenLines), nil, "No levels are listed"},
		{"Codex's model lacks the level", fixedIdentity{workspace.BackendCodex, func(*testing.T) {}, "luna", "xhigh"}, codexLunaList(), nil, "Luna doesn't take xhigh"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := identityPicker(t, c.id)
			r.s.desk.CodexBin = "/usr/bin/true"
			onlyList(t, c.res, c.err)
			landLists(t, r)
			press(r.s, "j", "k")
			if got := identityLine(t, r.s, "Effort: "); got != "Effort: "+c.id.effort {
				t.Errorf("effort line %q", got)
			}
			if d := r.s.pickerView().Choices[lineIndex(t, r.s, "Effort: ")].Detail; !strings.Contains(d, c.reason) {
				t.Errorf("effort detail %q lacks %q", d, c.reason)
			}
			p := r.s.agents.Picker
			p.Cursor = 0
			press(r.s, "enter")
			if r.s.agents.Picker == nil || len(r.h.stages) != 0 || len(r.opts) != 0 {
				t.Fatalf("not refused: stages %v starts %+v", r.h.stages, r.opts)
			}
			for _, w := range []string{"Fx asks for effort " + c.id.effort, c.reason, "Pick another level or default"} {
				if !strings.Contains(r.h.notice, w) {
					t.Errorf("notice %q lacks %q", r.h.notice, w)
				}
			}
			p.Cursor = lineIndex(t, r.s, "Effort: ")
			press(r.s, "enter")
			p.Menu.cursor = 0
			press(r.s, "enter")
			if o := r.startNamed(t, "fx"); o.Effort != "" {
				t.Errorf("after default: %+v", o)
			}
		})
	}
}

func TestAnIdentitysEffortReachesProgramsWhoseModelsListNoLevels(t *testing.T) {
	for _, c := range []fixedIdentity{
		{workspace.BackendGrok, func(t *testing.T) { grokOnPath(t, true) }, "typed-model", "xhigh"},
		{workspace.BackendMuse, museOnPath, "typed-model", "ultra"},
		{workspace.BackendCodex, func(*testing.T) {}, "typed-model", "xhigh"},
	} {
		for _, err := range []error{nil, errors.New("no network")} {
			r := identityPicker(t, c)
			r.s.desk.CodexBin = "/usr/bin/true"
			onlyList(t, modellist.Result{Names: []string{"other"}, Models: []modellist.Model{{Name: "other"}}}, err)
			landLists(t, r)
			if o := r.startNamed(t, "fx"); o.Effort != c.effort {
				t.Errorf("%s (list error %v): %+v", c.program, err, o)
			}
		}
	}
}

func TestAnIdentitysEffortOnDefaultModelIsNotDroppedBeforeTheListLands(t *testing.T) {
	r := identityPicker(t, fixedIdentity{workspace.BackendAntigravity, agyOnPath, "gemini-4-hydrogen-high", "low"})
	p := r.s.agents.Picker
	p.Model, p.ModelSet = "", true
	r.s.syncPicker(p)
	p.Cursor = 0
	press(r.s, "enter")
	cmd := r.s.AcceptAgentNameInFolder("fx")
	if cmd == nil {
		t.Fatalf("no start asked: stages %v notice %q", r.h.stages, r.h.notice)
	}
	if msg, ok := cmd().(AgentStartedMsg); !ok || msg.Err == nil || !strings.Contains(msg.Err.Error(), "effort low needs a model") {
		t.Errorf("started without the effort: %+v", r.opts)
	}
	if len(r.opts) != 0 {
		t.Errorf("starts %+v", r.opts)
	}
}

func TestAnEffortPickedByHandStillGoesBackToDefault(t *testing.T) {
	r := identityPicker(t, fixedIdentity{workspace.BackendCodex, func(*testing.T) {}, "luna", "low"})
	r.s.desk.CodexBin = "/usr/bin/true"
	p := r.s.agents.Picker
	p.Effort, p.EffortSet = "xhigh", true
	onlyList(t, codexLunaList(), nil)
	landLists(t, r)
	if p.Effort != "" || !strings.Contains(p.Note, "so Effort is back to default") {
		t.Errorf("effort %q note %q", p.Effort, p.Note)
	}
	if o := r.startNamed(t, "fx"); o.Effort != "" || slices.Contains(o.Args, "xhigh") {
		t.Errorf("%+v", o)
	}
}
