package programs

import (
	"strings"
	"testing"
)

func TestProgramsWithTheirOwnQuitMayBeDeleted(t *testing.T) {
	for id, shows := range map[string]string{IDOpenCode: "Exit the app", IDAntigravity: "Exit the CLI", IDGrok: "Quit the application"} {
		k := ByID(id)
		if q := k.Quit(); q.ID != id || q.Typed != "/exit" || q.Shows != shows {
			t.Errorf("%s: quit %+v", k.Name, q)
		}
		r := k.Rule(Delete)
		if !r.Allowed || r.Reason != "" || !strings.Contains(r.Note, "outside Arbor is refused") || !strings.Contains(r.Note, "/exit") || !strings.Contains(r.Note, "only forgotten") {
			t.Errorf("%s: delete %+v", k.Name, r)
		}
		for _, a := range []Action{Pause, Close, Restart, Delete} {
			if strings.Contains(k.Rule(a).Reason, "quit it in its pane") {
				t.Errorf("%s action %d still says to quit it in its pane: %q", k.Name, a, k.Rule(a).Reason)
			}
		}
	}
}

func TestOnlyAProgramArborKnowsWhenToTypeIntoHasItsQuitTyped(t *testing.T) {
	if q := ByID(IDAntigravity).Quit(); !q.Set() || q.Picked != "> " || q.NotYet != "" {
		t.Errorf("Antigravity: quit %+v", q)
	}
	if k := ByID(IDOpenCode); !k.Quit().Set() || !k.Quit().PickedByColour || k.Quit().NotYet != "" || !k.Allows(Reply) {
		t.Errorf("OpenCode: quit %+v, reply allowed %v", k.Quit(), k.Allows(Reply))
	}
	if k := ByID(IDGrok); !k.Quit().Set() || k.Quit().Typed != "/exit" || k.Quit().Picked != "❯ " || k.Quit().PickedByColour || k.Quit().NotYet != "" || !k.Allows(Reply) {
		t.Errorf("Grok Build: quit %+v, reply allowed %v", k.Quit(), k.Allows(Reply))
	}
}

func TestProgramsWithoutAQuitOfTheirOwnHaveNone(t *testing.T) {
	for _, id := range []string{IDClaudeCode, IDCodex, ""} {
		if q := ByID(id).Quit(); q != (Quit{}) {
			t.Errorf("%q: quit %+v", id, q)
		}
	}
}
