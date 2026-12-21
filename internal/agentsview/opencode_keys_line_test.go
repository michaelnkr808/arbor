package agentsview

import "testing"

func TestTheProgramLineSaysOpenCodeGetsYourKeysAndNoOtherProgramDoes(t *testing.T) {
	r := ocPickerRig(t, true)
	s := r.s
	at := lineIndex(t, s, "Program: ")
	seen := map[string]string{}
	for i := 0; i < 3; i++ {
		seen[s.agents.Picker.Choices[at].Label()] = programDetail(t, s)
		s.agents.Picker.Cursor = at
		press(s, "enter")
	}
	const keys = "gets your API key variables"
	for _, label := range []string{"Program: Claude Code", "Program: Codex", "Program: OpenCode"} {
		got, ok := seen[label]
		if want := label == "Program: OpenCode"; !ok || (got == keys) != want {
			t.Errorf("%s: detail %q (shown %v)", label, got, ok)
		}
	}
}

func TestTheProgramLineOfAnOpenCodeIdentityOnTheDefaultProgramSaysItGetsYourKeys(t *testing.T) {
	r, _ := ocIdentityRig(t, "")
	s := r.s
	if got := s.agents.Picker.Choices[lineIndex(t, s, "Program: ")].Label(); got != "Program: OpenCode" {
		t.Fatalf("program line %q", got)
	}
	if d := programDetail(t, s); d != "gets your API key variables" {
		t.Errorf("an OpenCode identity's Program line detail %q", d)
	}
}
