package settingsview

import (
	"strings"
	"testing"
)

func TestTheEditorShowsPerProgramLines(t *testing.T) {
	s, h := identities(t)
	writeTo(t, h.real.RolePath("fx.md"), "---\nname: Fx\nkind: agent\nbackend: any\nmodel.grok: grok-4\neffort.grok: high\neffort.muse: ultra\n---\nHi.\n")
	s.reloadRoles(h, "fx.md")
	text := detail(s, h)
	for _, w := range []string{"On Grok Build:", "grok-4 · high effort", "On Muse Code:", "ultra effort"} {
		if !strings.Contains(text, w) {
			t.Errorf("no %q in\n%s", w, text)
		}
	}
}
