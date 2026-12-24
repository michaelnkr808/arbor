package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheFirstMessageNamesTheOldSessionInNoWordOfItsOwn(t *testing.T) {
	for id, session := range map[string]string{programs.IDOpenCode: ocOldID, programs.IDGrok: gkOldID} {
		k := programs.ByID(id)
		text := CloseFirstText("/p/brief.md", "/p/log", closeOldSession(k, session))
		if !strings.Contains(text, session) || !strings.Contains(text, k.Program+" ") {
			t.Errorf("%s: %q", k.Name, text)
		}
		for _, w := range strings.Fields(text) {
			if w == session || strings.HasPrefix(w, "-s") || strings.HasPrefix(w, "--session") {
				t.Errorf("%s: a look at the running commands would take %q for the old session: %q", k.Name, w, text)
			}
		}
	}
	if text := CloseFirstText("/p/brief.md", "/p/log", closeOldSession(programs.ByID(programs.IDOpenCode), "")); !strings.Contains(text, "is at (not known) if") {
		t.Errorf("no old session: %q", text)
	}
}
