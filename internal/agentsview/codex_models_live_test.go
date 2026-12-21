package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func twoListCodexBody(t *testing.T, live string) string {
	t.Helper()
	dir, _ := filepath.Abs("testdata")
	return "case \"$*\" in\n" +
		"\"debug models\") " + live + " ;;\n" +
		"\"debug models --bundled\") cat '" + filepath.Join(dir, "codex-bundled-0.166.0-trimmed.json") + "' ;;\n" +
		"*) exit 9 ;;\n" +
		"esac"
}

func liveCodexList(t *testing.T) string {
	t.Helper()
	dir, _ := filepath.Abs("testdata")
	return "cat '" + filepath.Join(dir, "codex-live-0.166.0-trimmed.json") + "'"
}

func freshCodexLists(t *testing.T) {
	t.Helper()
	old := listModels
	listModels = func(ctx context.Context, k programs.Kind) (modellist.Result, error) { return modellist.Fresh(ctx, k) }
	t.Cleanup(func() { listModels = old })
}

func liveCodexPicker(t *testing.T, live string) (*startRig, func() []string) {
	t.Helper()
	freshCodexLists(t)
	r, made := codexModelsRig(t, twoListCodexBody(t, live))
	openPicker(t, r)
	r.s.Update(toCodex(t, r.s)())
	return r, made
}

func openEffortMenu(t *testing.T, s *State) []menuItem {
	t.Helper()
	p := s.agents.Picker
	s.openMenu(p, choiceEffort)
	defer func() { p.Menu = nil }()
	return slices.Clone(p.Menu.items)
}

func itemNames(items []menuItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.name)
	}
	return out
}

var liveDisplayNames = []string{"GPT-6.2-Sol", "GPT-6.2-Astra", "GPT-6.1 Terra", "GPT-6.1-Sol", "GPT-6-Astra", "GPT-6-Sol", "GPT-6-Luna", "GPT-5.6-Luna"}

func TestCodexModelMenuShowsTheLiveListByCodexsOwnNames(t *testing.T) {
	r, made := liveCodexPicker(t, liveCodexList(t))
	s := r.s
	want := append(append([]string{"default"}, liveDisplayNames...), otherModelLabel)
	if got := openModelMenu(t, s); !slices.Equal(got, want) {
		t.Fatalf("menu %q", got)
	}
	var details []string
	for _, c := range s.pickerView().Menu.Choices {
		details = append(details, c.Detail)
	}
	if details[1] != "-m gpt-6.2-sol" || details[3] != "-m gpt-6.1-terra" {
		t.Errorf("details %q", details)
	}
	if d := modelLineDetail(t, s); d != "8 listed by Codex" && d != "Codex's own; 8 listed" {
		t.Errorf("detail %q", d)
	}
	pickMenu(t, s, "GPT-6.2-Astra")
	if p := s.agents.Picker; p.Model != "gpt-6.2-astra" {
		t.Fatalf("model %q", p.Model)
	}
	if got := s.agents.Picker.Choices[lineIndex(t, s, "Model: ")].Label(); got != "Model: GPT-6.2-Astra" {
		t.Errorf("model line %q", got)
	}
	if got := s.agents.Picker.Choices[0].Label(); !strings.Contains(got, "· GPT-6.2-Astra ·") || strings.Contains(got, "gpt-6.2-astra") {
		t.Errorf("start row %q", got)
	}
	if got := s.agents.Picker.Choices[lineIndex(t, s, "Command")].commandWord(); !strings.Contains(got, "-m gpt-6.2-astra") {
		t.Errorf("command line %q", got)
	}
	startFromPicker(t, r, "cx")
	if args := codexStartArgs(t, made); !hasRun(args, "-m", "gpt-6.2-astra") {
		t.Errorf("the start lacks the -m name: %q", args)
	}
}

func TestCodexModelMenuSaysWhenItIsTheBuiltInList(t *testing.T) {
	r, _ := liveCodexPicker(t, "echo 'could not reach the server' >&2; exit 1")
	s := r.s
	got := openModelMenu(t, s)
	if len(got) < 3 || got[0] != "default" || got[1] != "built-in list, may be out of date" || !slices.Contains(got, "GPT-5.5") || slices.Contains(got, "GPT-6.2-Sol") {
		t.Fatalf("menu %q", got)
	}
	p := s.agents.Picker
	p.Menu.cursor = 1
	press(s, "enter")
	if p.Menu == nil || !strings.Contains(p.Menu.note, "built into the installed Codex") {
		t.Errorf("the line's reason: %+v", p.Menu)
	}
	p.Menu = nil
	if d := modelLineDetail(t, s); d != "Codex's own; 9 on its built-in list" {
		t.Errorf("detail %q", d)
	}
}

func TestTheEffortMenuOffersOnlyTheLevelsTheModelTakes(t *testing.T) {
	r, _ := liveCodexPicker(t, liveCodexList(t))
	s := r.s
	pickModel(t, s, "gpt-6-luna")
	items := openEffortMenu(t, s)
	if got := itemNames(items); !slices.Equal(got, []string{"default", "low", "medium", "high", "xhigh", "max"}) {
		t.Errorf("luna's levels %q", got)
	}
	if items[0].detail != "GPT-6-Luna's default: medium" {
		t.Errorf("luna's default %q", items[0].detail)
	}
	pickModel(t, s, "gpt-6.2-sol")
	items = openEffortMenu(t, s)
	if got := itemNames(items); !slices.Equal(got, []string{"default", "low", "medium", "high", "xhigh", "max", "ultra"}) {
		t.Errorf("sol's levels %q", got)
	}
	if items[0].detail != "GPT-6.2-Sol's default: low" {
		t.Errorf("sol's default %q", items[0].detail)
	}
	for _, m := range []string{"gpt-6.2-sol", "gpt-6.1-terra", "gpt-6-luna", "gpt-5.6-luna"} {
		pickModel(t, s, m)
		for _, it := range openEffortMenu(t, s) {
			if it.value == "none" || it.value == "minimal" {
				t.Errorf("%s offers %q", m, it.value)
			}
		}
	}
}

func TestDefaultAndATypedModelOfferTheLevelsAnyListedModelTakes(t *testing.T) {
	r, _ := liveCodexPicker(t, liveCodexList(t))
	s := r.s
	want := []string{"default", "low", "medium", "high", "xhigh", "max", "ultra", "not every model takes every level"}
	items := openEffortMenu(t, s)
	if got := itemNames(items); !slices.Equal(got, want) {
		t.Errorf("default's levels %q", got)
	}
	if last := items[len(items)-1]; !last.dim || last.refusal == "" {
		t.Errorf("the plain line %+v", last)
	}
	pickModel(t, s, "gpt-typed-name")
	if got := itemNames(openEffortMenu(t, s)); !slices.Equal(got, want) {
		t.Errorf("a typed name's levels %q", got)
	}
}

func TestChangingTheModelPutsAnEffortItDoesNotTakeBackToDefault(t *testing.T) {
	r, made := liveCodexPicker(t, liveCodexList(t))
	s := r.s
	p := s.agents.Picker
	pickModel(t, s, "gpt-6-sol")
	pickEffort(t, s, "ultra")
	if p.Effort != "ultra" {
		t.Fatalf("effort %q", p.Effort)
	}
	pickModel(t, s, "gpt-6-luna")
	if p.Effort != "" || p.Note != "GPT-6-Luna doesn't take ultra, so Effort is back to default" {
		t.Fatalf("effort %q note %q", p.Effort, p.Note)
	}
	if got := p.Choices[lineIndex(t, s, "Effort: ")].Label(); got != "Effort: default" {
		t.Errorf("effort line %q", got)
	}
	pickEffort(t, s, "high")
	pickModel(t, s, "gpt-6-sol")
	if p.Effort != "high" {
		t.Errorf("a level the new model takes was dropped: %q", p.Effort)
	}
	pickModel(t, s, "gpt-6-luna")
	startFromPicker(t, r, "cx")
	args := codexStartArgs(t, made)
	if !hasRun(args, "-m", "gpt-6-luna") || !hasRun(args, "-c", "model_reasoning_effort=high") {
		t.Errorf("start %q", args)
	}
}

func TestTheEffortMenuKeepsTheRowsListWithoutACatalog(t *testing.T) {
	r, _ := codexModelsRig(t, "exit 3")
	freshCodexLists(t)
	s := r.s
	openPicker(t, r)
	cmd := toCodex(t, s)
	fixed := append([]string{"default"}, programs.ByID(programs.IDCodex).Launch().Efforts...)
	if got := itemNames(openEffortMenu(t, s)); !slices.Equal(got, []string{"default", "levels are loading…"}) {
		t.Errorf("while loading %q", got)
	}
	s.Update(cmd())
	if got := itemNames(openEffortMenu(t, s)); !slices.Equal(got, fixed) {
		t.Errorf("after a failed read %q", got)
	}
	pickEffort(t, s, "minimal")
	if s.agents.Picker.Effort != "minimal" {
		t.Errorf("effort %q", s.agents.Picker.Effort)
	}
}

func TestARememberedEffortTheRememberedModelDoesNotTakeFallsBack(t *testing.T) {
	for _, tc := range []struct {
		name, model, effort, want string
	}{
		{"listed model without the level", "gpt-6-luna", "ultra", ""},
		{"listed model with the level", "gpt-6-luna", "max", "max"},
		{"no longer listed keeps a level some model takes", "gpt-gone", "high", "high"},
		{"default with a level no model takes", "", "none", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			freshCodexLists(t)
			r, made := codexModelsRig(t, twoListCodexBody(t, liveCodexList(t)))
			s := r.s
			ws := workspace.Open(t.TempDir())
			mem := workspace.PickerMemory{Program: programs.IDCodex, Models: map[string]string{programs.IDCodex: tc.model}, Efforts: map[string]string{programs.IDCodex: tc.effort}}
			if err := ws.SavePickerMemory(mem); err != nil {
				t.Fatal(err)
			}
			r.h.ws = ws
			cmd := s.openPickerFor(startTarget{})
			p := s.agents.Picker
			if p == nil || cmd == nil {
				t.Fatalf("no picker or fetch: %q", r.h.notice)
			}
			press(s, "j", "enter")
			if p.Model != tc.model || p.Effort != tc.effort {
				t.Fatalf("remembered %q %q", p.Model, p.Effort)
			}
			s.Update(cmd())
			if p.Model != tc.model || p.Effort != tc.want {
				t.Fatalf("after the list: model %q effort %q", p.Model, p.Effort)
			}
			startFromPicker(t, r, "cx")
			args := codexStartArgs(t, made)
			if tc.model != "" && !hasRun(args, "-m", tc.model) {
				t.Errorf("the start lacks the remembered model: %q", args)
			}
			if has := slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "model_reasoning_effort=") }); has != (tc.want != "") {
				t.Errorf("effort in the start %q", args)
			}
		})
	}
}

func landModels(t *testing.T, s *State) {
	t.Helper()
	p := s.agents.Picker
	if p.models.state != fetchLoading && !p.models.retrying {
		return
	}
	res, err := listModels(context.Background(), programs.ByProgram(p.pickedProgram))
	s.Update(listedModelsMsg{picker: p, program: p.pickedProgram, gen: p.models.gen, res: res, err: err})
}

func TestTheEffortMenuWhileTheListLoadsOffersOnlyDefault(t *testing.T) {
	freshCodexLists(t)
	r, made := codexModelsRig(t, twoListCodexBody(t, liveCodexList(t)))
	s := r.s
	openPicker(t, r)
	cmd := toCodex(t, s)
	items := openEffortMenu(t, s)
	if got := itemNames(items); !slices.Equal(got, []string{"default", "levels are loading…"}) || !items[1].dim {
		t.Fatalf("while loading %+v", items)
	}
	p := s.agents.Picker
	s.openMenu(p, choiceEffort)
	p.Menu.cursor = 1
	press(s, "enter")
	if p.Menu == nil || !strings.Contains(p.Menu.note, "still loading") || p.Effort != "" {
		t.Errorf("the loading line was picked: %+v effort %q", p.Menu, p.Effort)
	}
	s.Update(cmd())
	if got := itemNames(p.Menu.items); !slices.Contains(got, "ultra") || slices.Contains(got, "none") {
		t.Errorf("the open pop-up after the list landed %q", got)
	}
	p.Menu = nil
	startFromPicker(t, r, "cx")
	if args := codexStartArgs(t, made); slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "model_reasoning_effort=") }) {
		t.Errorf("an effort reached the start: %q", args)
	}
}

func TestListsForIsWhatThePickerShows(t *testing.T) {
	freshCodexLists(t)
	r, _ := liveCodexPicker(t, liveCodexList(t))
	s := r.s
	p := s.agents.Picker
	k := programs.ByID(programs.IDCodex)
	res, err := listModels(context.Background(), k)
	lists := ListsFor(k, res, err)
	shown := func(kind ChoiceKind) []PickerLine {
		s.openMenu(p, kind)
		defer func() { p.Menu = nil }()
		var out []PickerLine
		for _, it := range p.Menu.items {
			out = append(out, pickerLine(it))
		}
		return out
	}
	if got := shown(choiceModel); !slices.Equal(got, lists.Models) {
		t.Fatalf("Model pop-up\ntool   %+v\npicker %+v", lists.Models, got)
	}
	efforts := 0
	for _, l := range lists.Models {
		if l.Dim || l.Other {
			continue
		}
		pickModel(t, s, l.Value)
		if got := shown(choiceEffort); !slices.Equal(got, lists.Efforts[l.Value]) {
			t.Errorf("%s Effort pop-up\ntool   %+v\npicker %+v", l.Name, lists.Efforts[l.Value], got)
		}
		efforts++
	}
	if efforts != 9 || len(lists.Efforts) != 9 {
		t.Errorf("compared %d Effort pop-ups, the tool has %d", efforts, len(lists.Efforts))
	}
	pickModel(t, s, "gpt-typed")
	if got := shown(choiceEffort); !slices.Equal(got, lists.Other) {
		t.Errorf("other… Effort pop-up\ntool   %+v\npicker %+v", lists.Other, got)
	}
}

func TestThePickersReadSeesTheSameCodexHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CODEX_API_KEY", "not-a-real-key")
	seen := filepath.Join(t.TempDir(), "seen")
	freshCodexLists(t)
	r, _ := codexModelsRig(t, "echo \"home=$CODEX_HOME key=${CODEX_API_KEY-unset}\" > '"+seen+"'\n"+liveCodexList(t))
	openPicker(t, r)
	r.s.Update(toCodex(t, r.s)())
	data, _ := os.ReadFile(seen)
	if got := strings.TrimSpace(string(data)); got != "home="+home+" key=unset" {
		t.Errorf("the picker's read saw %q", got)
	}
}
