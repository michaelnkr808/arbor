package agentsview

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const longModel = "openrouter/some-provider/a-very-long-model-name-for-testing-1234"

func squashed(s string) string {
	s = ansi.Strip(s)
	for _, c := range []string{"│", "╭", "╮", "╰", "╯", "─"} {
		s = strings.ReplaceAll(s, c, "")
	}
	return strings.Join(strings.Fields(s), "")
}

func pickerStates(t *testing.T) map[string]*startRig {
	t.Helper()
	if len(longModel) != 64 {
		t.Fatalf("the long name is %d characters", len(longModel))
	}
	out := map[string]*startRig{}
	set := func(name string, r *startRig, change func(p *agentPicker)) {
		toProgram(t, r.s, "OpenCode")
		p := r.s.agents.Picker
		p.OCModel = longModel
		if change != nil {
			change(p)
		}
		r.s.syncPicker(p)
		out[name] = r
	}
	set("plain", ocPickerRig(t, true), nil)
	set("loading", ocPickerRig(t, true), func(p *agentPicker) { p.models = listedModels{state: fetchLoading} })
	set("listed", ocPickerRig(t, true), func(p *agentPicker) {
		p.models = listedModels{state: fetchDone, names: []string{longModel, "opencode/big-pickle"}}
	})
	set("failed", ocPickerRig(t, true), func(p *agentPicker) {
		p.models = listedModels{state: fetchFailed, err: "opencode models exited 3: " + strings.Repeat("a long reason ", 8)}
	})
	set("not installed", ocPickerRig(t, false), nil)
	id := ocPickerRig(t, true)
	id.s.agents.Picker.Cursor = lineIndex(t, id.s, "Identity: ")
	press(id.s, "enter", "j", "enter")
	set("identity", id, nil)
	back := ocPickerRig(t, true)
	back.failStarts("tmux new-session: " + strings.Repeat("a long refusal from tmux ", 6))
	toProgram(t, back.s, "OpenCode")
	back.s.agents.Picker.OCModel = longModel
	back.s.syncPicker(back.s.agents.Picker)
	cmd := back.nameAndStart(t, "oc")
	back.s.Update(cmd())
	if back.s.agents.Picker == nil {
		t.Fatal("the picker did not come back")
	}
	out["returning"] = back
	return out
}

func TestTheOpenCodeWarningIsWholeInEveryPickerStateAndSize(t *testing.T) {
	warning := squashed(programs.ByID(programs.IDOpenCode).Warning)
	for name, r := range pickerStates(t) {
		for _, size := range [][2]int{{80, 24}, {60, 14}, {40, 10}} {
			view := r.s.pickerView()
			drawn := ui.RenderAgentPicker(view, size[0], size[1])
			if n := len(strings.Split(drawn, "\n")); n > size[1] {
				t.Errorf("%s %dx%d: %d rows", name, size[0], size[1], n)
			}
			if !strings.Contains(drawn, "╰") {
				t.Errorf("%s %dx%d: the box is cut:\n%s", name, size[0], size[1], ansi.Strip(drawn))
			}
			if !strings.Contains(squashed(drawn), warning) {
				t.Errorf("%s %dx%d: the warning is not whole:\n%s", name, size[0], size[1], ansi.Strip(drawn))
			}
			if view.Note != "" && !strings.Contains(squashed(drawn), squashed(view.Note)[:12]) {
				t.Errorf("%s %dx%d: the reason is gone:\n%s", name, size[0], size[1], ansi.Strip(drawn))
			}
			top := view.Choices[0].Name
			if !strings.HasPrefix(top, "OpenCode · does not ask · ") && !strings.HasPrefix(top, "OpenCode · can't start · ") {
				t.Errorf("%s: summary %q", name, top)
			}
		}
	}
}

func TestTheReturningPickerShowsTheReasonAndTheWarningTogether(t *testing.T) {
	r := pickerStates(t)["returning"]
	view := r.s.pickerView()
	if !strings.Contains(view.Note, "a long refusal from tmux") || view.Warning != programs.ByID(programs.IDOpenCode).Warning {
		t.Errorf("note %q warning %q", view.Note, view.Warning)
	}
}

func TestTheNameQuestionCarriesTheWarningForOpenCodeOnly(t *testing.T) {
	r := ocPickerRig(t, true)
	r.s.agents.Picker.Cursor = 0
	press(r.s, "enter")
	if w := r.s.NameQuestionWarning(); w != "" || strings.Contains(r.s.AgentNameLabel(), "does not ask") {
		t.Errorf("a Claude start carries %q", r.s.AgentNameLabel())
	}
	r = ocPickerRig(t, true)
	toProgram(t, r.s, "OpenCode")
	r.s.agents.Picker.Cursor = 0
	press(r.s, "enter")
	warning := programs.ByID(programs.IDOpenCode).Warning
	if r.s.NameQuestionWarning() != warning || strings.Contains(r.s.AgentNameLabel(), warning) {
		t.Errorf("label %q", r.s.AgentNameLabel())
	}
}
