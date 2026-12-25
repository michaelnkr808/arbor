package programs

import (
	"strings"
	"testing"
)

func TestEveryProgramSaysWhatItReallyDoesWhenSkipIsNotChosen(t *testing.T) {
	want := map[string][2]string{
		IDClaudeCode:  {"asks first", "ask"},
		IDCodex:       {"asks outside its sandbox", "asks outside its sandbox"},
		IDOpenCode:    {"does not ask", "does not ask"},
		IDGrok:        {"its own mode (auto-review)", "its own mode (auto-review)"},
		IDAntigravity: {"edits without asking", "edits without asking"},
		IDMuse:        {"its own mode (auto-review)", "its own mode (auto-review)"},
	}
	if len(want) != len(All()) {
		t.Errorf("%d programs are pinned, the table has %d", len(want), len(All()))
	}
	for _, k := range All() {
		if k.OwnMode == "" {
			t.Errorf("%s does not say what it does", k.Name)
		}
		if got := [2]string{k.OwnModeWords(), k.PermissionWord(false)}; got != want[k.ID] {
			t.Errorf("%s: %q, want %q", k.Name, got, want[k.ID])
		}
		if got := k.PermissionWord(true); got != "skip" {
			t.Errorf("%s on skip: %q", k.Name, got)
		}
		if !strings.Contains(OwnModes(), k.Name) {
			t.Errorf("OwnModes leaves out %s: %s", k.Name, OwnModes())
		}
	}
}

func TestAProgramWithNoWordsIsNeverSaidToAsk(t *testing.T) {
	k := Kind{Name: "Zed Code", AsksByDefault: true}
	if got := k.PermissionWord(false); got != "the program's own mode" {
		t.Errorf("%q", got)
	}
}
