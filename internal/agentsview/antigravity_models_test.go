package agentsview

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const agyModelsOutput = "gemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\ngemini-4-hydrogen-xhigh\tGemini 4 Hydrogen (XHigh)\ngemini-4-hydrogen-medium\tGemini 4 Hydrogen (Medium)\ngemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\n"

func agyModelsRig(t *testing.T, body string) (*startRig, func() []string) {
	t.Helper()
	return agyModelsRigSaved(t, body, "")
}

func agyModelsRigSaved(t *testing.T, body, saved string) (*startRig, func() []string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if saved != "" {
		dir := filepath.Join(home, ".gemini", "antigravity-cli")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"model": "`+saved+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	freshCodexLists(t)
	r, made := everyProgramRig(t)
	if body != "" {
		path, err := exec.LookPath("agy")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	openPicker(t, r)
	toProgram(t, r.s, "Antigravity")
	landModels(t, r.s)
	return r, made
}

const agyListBody = `[ "$*" = "models" ] || exit 9
echo "Fetching available models..." >&2
printf '%b' 'gemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\ngemini-4-hydrogen-xhigh\tGemini 4 Hydrogen (XHigh)\ngemini-4-hydrogen-medium\tGemini 4 Hydrogen (Medium)\ngemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\n'`

func TestAntigravityPickerShowsOneModelWithItsFourEfforts(t *testing.T) {
	r, _ := agyModelsRig(t, agyListBody)
	s := r.s
	if got := openModelMenu(t, s); !slices.Equal(got, []string{"default", "Gemini 4 Hydrogen", otherModelLabel}) {
		t.Fatalf("model menu %q", got)
	}
	s.agents.Picker.Menu = nil
	pickModel(t, s, "gemini-4-hydrogen-high")
	got := itemNames(openEffortMenu(t, s))
	if want := []string{"default", "low", "medium", "high", "xhigh"}; !slices.Equal(got, want) {
		t.Fatalf("effort menu %q", got)
	}
}

func TestAntigravityStartsOnTheChosenLevelsOwnName(t *testing.T) {
	r, made := agyModelsRig(t, agyListBody)
	pickModel(t, r.s, "gemini-4-hydrogen-high")
	pickEffort(t, r.s, "xhigh")
	startFromPicker(t, r, "ag")
	args := made()
	if !hasRun(args, "--model", "gemini-4-hydrogen-xhigh") || hasRun(args, "--effort") {
		t.Errorf("the start %q", args)
	}
}

func TestAntigravityStartsOnTheModelsDefaultLevelWhenNoneIsChosen(t *testing.T) {
	r, made := agyModelsRig(t, agyListBody)
	pickModel(t, r.s, "gemini-4-hydrogen-high")
	startFromPicker(t, r, "ag")
	args := made()
	if !hasRun(args, "--model", "gemini-4-hydrogen-high") || hasRun(args, "--effort") {
		t.Errorf("the start %q", args)
	}
}

func TestAntigravityWithNoListPassesNoModelAndOffersNoLevels(t *testing.T) {
	r, made := agyModelsRig(t, "")
	s := r.s
	if got := s.agents.Picker.Choices[lineIndex(t, s, "Effort: ")].Label(); got != "Effort: "+effortLevelsUnlisted {
		t.Errorf("effort line %q", got)
	}
	if got := itemNames(openEffortMenu(t, s)); !slices.Equal(got, []string{"default"}) {
		t.Errorf("effort menu %q", got)
	}
	startFromPicker(t, r, "ag")
	args := made()
	if hasRun(args, "--model") || hasRun(args, "--effort") {
		t.Errorf("the start %q", args)
	}
}

const agyMixedBody = `[ "$*" = "models" ] || exit 9
printf '%b' 'gemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\ngemini-4-hydrogen-xhigh\tGemini 4 Hydrogen (XHigh)\ngemini-4-hydrogen-medium\tGemini 4 Hydrogen (Medium)\ngemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\ngemini-flash-x\tGemini Flash X\n'`

func startRowLabel(r *startRig) string { return r.s.agents.Picker.Choices[0].Label() }

func TestAntigravityNeverOffersOrPassesAnEffortItDoesNotApply(t *testing.T) {
	r, made := agyModelsRig(t, agyMixedBody)
	s := r.s
	s.agents.Picker.Effort = "xhigh"
	s.syncPicker(s.agents.Picker)
	if label := startRowLabel(r); strings.Contains(label, "xhigh") {
		t.Errorf("the default model shows an effort: %q", label)
	}
	if got := itemNames(openEffortMenu(t, s)); !slices.Equal(got, []string{"default"}) {
		t.Errorf("default model's effort menu %q", got)
	}
	pickModel(t, s, "gemini-flash-x")
	if p := s.agents.Picker; p.Effort != "" {
		t.Errorf("effort %q kept for a model with no levels", p.Effort)
	}
	if got := s.agents.Picker.Choices[lineIndex(t, s, "Effort: ")].Label(); got != "Effort: "+effortLevelsUnlisted {
		t.Errorf("effort line %q", got)
	}
	startFromPicker(t, r, "ag")
	args := made()
	if !hasRun(args, "--model", "gemini-flash-x") || hasRun(args, "--effort") {
		t.Errorf("the start %q", args)
	}
}

func TestAntigravityEffortPickedBeforeAFailedListIsDropped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	freshCodexLists(t)
	r, made := everyProgramRig(t)
	openPicker(t, r)
	toProgram(t, r.s, "Antigravity")
	r.s.agents.Picker.Effort = "xhigh"
	r.s.syncPicker(r.s.agents.Picker)
	if label := startRowLabel(r); strings.Contains(label, "xhigh") {
		t.Errorf("a loading list shows the effort: %q", label)
	}
	landModels(t, r.s)
	if label := startRowLabel(r); strings.Contains(label, "xhigh") || r.s.agents.Picker.Effort != "" {
		t.Errorf("a failed list keeps the effort: %q", label)
	}
	startFromPicker(t, r, "ag")
	if args := made(); hasRun(args, "--model") || hasRun(args, "--effort") {
		t.Errorf("the start %q", args)
	}
}

func TestAntigravityModelLinesNameTheSlugTheChoiceWouldPass(t *testing.T) {
	r, _ := agyModelsRig(t, agyListBody)
	s := r.s
	detail := func() string {
		openModelMenu(t, s)
		defer func() { s.agents.Picker.Menu = nil }()
		var got []string
		for _, c := range s.pickerView().Menu.Choices {
			got = append(got, c.Detail)
		}
		return got[1]
	}
	if got := detail(); got != "--model gemini-4-hydrogen-high" {
		t.Errorf("hint %q", got)
	}
	pickModel(t, s, "gemini-4-hydrogen-high")
	if p := s.agents.Picker; p.Model != "gemini-4-hydrogen-high" {
		t.Errorf("the model line holds %q, not a listed name", p.Model)
	}
	pickEffort(t, s, "xhigh")
	if got := detail(); got != "--model gemini-4-hydrogen-xhigh" {
		t.Errorf("hint after xhigh %q", got)
	}
}

func TestAntigravityPreselectsTheModelItsSettingsName(t *testing.T) {
	r, made := agyModelsRigSaved(t, agyMixedBody, "Gemini 4 Hydrogen (Medium)")
	if p := r.s.agents.Picker; p.Model != "gemini-4-hydrogen-medium" || p.ModelSet {
		t.Fatalf("model %q set %v", p.Model, p.ModelSet)
	}
	if got := r.s.agents.Picker.Choices[lineIndex(t, r.s, "Model: ")].Label(); got != "Model: Gemini 4 Hydrogen" {
		t.Errorf("model line %q", got)
	}
	startFromPicker(t, r, "ag")
	if args := made(); !hasRun(args, "--model", "gemini-4-hydrogen-medium") {
		t.Errorf("the start %q", args)
	}

	r, made = agyModelsRigSaved(t, agyMixedBody, "Gemini Flash X")
	if p := r.s.agents.Picker; p.Model != "gemini-flash-x" {
		t.Errorf("an unfolded saved model: %q", p.Model)
	}

	r, _ = agyModelsRigSaved(t, agyMixedBody, "Not Listed")
	if p := r.s.agents.Picker; p.Model != "" {
		t.Errorf("an unlisted saved model preselected %q", p.Model)
	}
}

func TestAntigravityFailureNoteQuotesTheErrorNotTheProgressLine(t *testing.T) {
	r, _ := agyModelsRig(t, "echo 'Fetching available models...' >&2\necho 'not signed in' >&2\nexit 1")
	s := r.s
	note := listedModelNote(s.agents.Picker, "")
	if !strings.Contains(note, "not signed in") || strings.Contains(note, "Fetching") {
		t.Errorf("note %q", note)
	}
}
