package agentsview

import "testing"

func TestAnOpenCodeRowShowsTheModelItsSavedRecordKeepsWithoutAStartRecord(t *testing.T) {
	r, _ := ocModelRig(t)
	if len(r.s.agents.Started) != 0 {
		t.Fatalf("this window should hold no start record: %v", r.s.agents.Started)
	}
	if got := r.s.openCodeRow(CodexPane{Name: "oc"}).ShownModel; got != ocPicked {
		t.Errorf("a fresh view read the model %q, want %q", got, ocPicked)
	}
	if got := r.s.openCodeRow(CodexPane{Name: "other"}).ShownModel; got != "" {
		t.Errorf("an agent with no saved model got %q", got)
	}
}

func TestAnOpenCodeRowKeepsItsOwnWindowsStartRecordOverTheSavedOne(t *testing.T) {
	r, _ := ocModelRig(t)
	r.s.agents.Started = map[string]StartedAgent{"oc": {Model: "opencode/other"}}
	if got := r.s.openCodeRow(CodexPane{Name: "oc"}).ShownModel; got != "opencode/other" {
		t.Errorf("got %q", got)
	}
}
