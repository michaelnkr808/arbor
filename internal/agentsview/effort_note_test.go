package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestTheGrokBuildEffortMenuSaysAModelTakesOnlySomeLevels(t *testing.T) {
	for _, c := range fixedIdentities() {
		r := identityPicker(t, c)
		landLists(t, r)
		r.s.agents.Picker.Cursor = lineIndex(t, r.s, "Effort: ")
		press(r.s, "enter")
		press(r.s, "down")
		note := r.s.pickerView().Menu.Note
		if got := strings.Contains(note, "takes only some of these levels, and Grok Build decides"); got != (c.program == workspace.BackendGrok) {
			t.Errorf("%s: note %q", c.program, note)
		}
	}
}
