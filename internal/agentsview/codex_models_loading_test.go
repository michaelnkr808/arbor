package agentsview

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestARememberedLevelShowsInTheLoadingPopUpAndIsCheckedWhenTheListLands(t *testing.T) {
	freshCodexLists(t)
	r, made := codexModelsRig(t, twoListCodexBody(t, liveCodexList(t)))
	s := r.s
	ws := workspace.Open(t.TempDir())
	mem := workspace.PickerMemory{Program: programs.IDCodex, Models: map[string]string{programs.IDCodex: "gpt-6-luna"}, Efforts: map[string]string{programs.IDCodex: "ultra"}}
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
	if got := p.Choices[lineIndex(t, s, "Effort: ")].Label(); got != "Effort: ultra" {
		t.Fatalf("effort line %q", got)
	}
	items := openEffortMenu(t, s)
	if got := itemNames(items); !slices.Equal(got, []string{"default", "ultra", "levels are loading…"}) || items[1].dim || !items[2].dim {
		t.Fatalf("loading pop-up %+v", items)
	}
	s.openMenu(p, choiceEffort)
	if p.Menu.cursor != 1 {
		t.Errorf("the cursor rests on %d", p.Menu.cursor)
	}
	p.Menu = nil
	s.Update(cmd())
	if p.Effort != "" || p.Note != "GPT-6-Luna doesn't take ultra, so Effort is back to default" {
		t.Fatalf("after the list: effort %q note %q", p.Effort, p.Note)
	}
	startFromPicker(t, r, "cx")
	if args := codexStartArgs(t, made); slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "model_reasoning_effort=") }) {
		t.Errorf("a level the model doesn't take reached the start: %q", args)
	}
}

func TestAStartBeforeTheLevelsArriveSendsThePickedLevel(t *testing.T) {
	freshCodexLists(t)
	r, made := codexModelsRig(t, twoListCodexBody(t, liveCodexList(t)))
	s := r.s
	ws := workspace.Open(t.TempDir())
	mem := workspace.PickerMemory{Program: programs.IDCodex, Models: map[string]string{programs.IDCodex: "gpt-6-luna"}, Efforts: map[string]string{programs.IDCodex: "ultra"}}
	if err := ws.SavePickerMemory(mem); err != nil {
		t.Fatal(err)
	}
	r.h.ws = ws
	if s.openPickerFor(startTarget{}) == nil {
		t.Fatal("no fetch")
	}
	press(s, "j", "enter")
	startFromPicker(t, r, "cx")
	if args := codexStartArgs(t, made); !hasRun(args, "-c", "model_reasoning_effort=ultra") || !hasRun(args, "-m", "gpt-6-luna") {
		t.Errorf("start %q", args)
	}
}

func TestAFailedListSaysItsWholeReasonUnderTheList(t *testing.T) {
	freshCodexLists(t)
	r, _ := codexModelsRig(t, "echo 'a long reason the program gave for failing to list its models at all' >&2; exit 3")
	s := r.s
	openPicker(t, r)
	s.Update(toCodex(t, s)())
	p := s.agents.Picker
	p.Cursor = 0
	if note := s.pickerView().Note; strings.Contains(note, "could not be listed") {
		t.Errorf("the reason shows away from the Model line: %q", note)
	}
	p.Cursor = lineIndex(t, s, "Model: ")
	if note := s.pickerView().Note; !strings.Contains(note, "Codex's models could not be listed: the program failed (exit 3): a long reason the program gave for failing to list its models at all") {
		t.Errorf("note %q", note)
	}
}
