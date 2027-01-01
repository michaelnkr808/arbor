package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAHiddenGrokFigureKeepsTheLastOneSeen(t *testing.T) {
	k := programs.ByID(programs.IDGrok)
	memo := &sizeMemo{}
	look := func(screen string, proc int, session string) string {
		pane := CodexPane{Name: "gk", PaneID: "%1", proc: proc, Runtime: k.Runtime}
		pane.takeNote(k.Program, screenLook(k.Program)(screen))
		panes := []CodexPane{pane}
		memo.keep(panes, func(string) string { return session })
		return panes[0].size
	}
	const shown, hidden = "  main /p/t/gk      245k / 500k │ [Dashboard]\n", "  Allow this command?\n"
	for i, step := range []struct {
		screen  string
		proc    int
		session string
		want    string
	}{
		{hidden, 7, "a", ""},
		{shown, 7, "a", "245k"},
		{hidden, 7, "a", "245k"},
		{hidden, 7, "a", "245k"},
		{hidden, 8, "a", ""},
		{shown, 8, "a", "245k"},
		{hidden, 8, "b", ""},
		{"  main /p/t/gk        0 / 500k │ [Dashboard]\n", 8, "b", "0"},
		{hidden, 8, "b", "0"},
	} {
		if got := look(step.screen, step.proc, step.session); got != step.want {
			t.Errorf("step %d: %q, want %q", i, got, step.want)
		}
	}
}
