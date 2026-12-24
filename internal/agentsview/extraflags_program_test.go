package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheFlagsBoxStaysShutForAProgramThatTakesNone(t *testing.T) {
	r := grokPickerRig(t, true)
	s, p := r.s, r.s.agents.Picker
	toProgram(t, s, "Grok Build")
	why := programs.ByID(programs.IDGrok).Lacks(programs.ExtraFlags)
	p.Cursor = lineIndex(t, s, "Command")
	press(s, "enter")
	if p.Menu != nil || s.pickerView().Note != why || why == "" || r.h.notice != why {
		t.Errorf("menu %v note %q notice %q, want %q", p.Menu != nil, s.pickerView().Note, r.h.notice, why)
	}
	if enter := s.pickerView().Choices[lineIndex(t, s, "Command")].Enter; strings.Contains(enter, "edit") {
		t.Errorf("the line still offers to edit flags: %q", enter)
	}
}

func TestFlagsTypedForClaudeCodeCanBeClearedOnAnotherProgram(t *testing.T) {
	plain := grokPickerRig(t, true)
	toProgram(t, plain.s, "Grok Build")
	identity, _ := grokIdentityRig(t, false)
	for name, r := range map[string]*startRig{"plain": plain, "identity": identity} {
		s, p := r.s, r.s.agents.Picker
		p.Flags = "--verbose"
		s.syncPicker(p)
		if s.programProblem(p) == "" {
			t.Fatalf("%s: flags are not refused", name)
		}
		p.Cursor = lineIndex(t, s, "Command")
		press(s, "enter")
		if p.Menu != nil || p.Flags != "" || s.programProblem(p) != "" || !strings.HasPrefix(p.Note, "Cleared the extra flags. ") {
			t.Errorf("%s: menu %v flags %q problem %q note %q", name, p.Menu != nil, p.Flags, s.programProblem(p), p.Note)
		}
	}
}
