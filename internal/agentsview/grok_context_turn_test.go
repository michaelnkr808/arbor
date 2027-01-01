package agentsview

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestAHiddenGrokFigureIsDroppedByANewerTurn(t *testing.T) {
	const id = "5b6c7d8e-4444-4abc-9def-0123456789ab"
	home := t.TempDir()
	usage := tokens.GrokUsageFile(home, id)
	if err := os.MkdirAll(filepath.Dir(usage), 0o700); err != nil {
		t.Fatal(err)
	}
	k := programs.ByID(programs.IDGrok)
	memo := &sizeMemo{}
	conv := func(string) string { return id }
	look := func(screen, shown string, minute, used int) string {
		body := fmt.Sprintf(`{"updatedAt":"2026-12-31T12:%02d:00Z","turns":[{"totalTokens":%d,"modelCalls":1}]}`, minute, used)
		if err := os.WriteFile(usage, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		pane := CodexPane{Name: "gk", PaneID: "%1", proc: 7, Runtime: k.Runtime, shown: shown}
		pane.takeNote(k.Program, screenLook(k.Program)(screen))
		panes := []CodexPane{pane}
		figs := readPrograms(&tokens.Cache{}, programTargets(home, nil, panes, conv, nil))
		into := map[string]tokens.Figure{}
		mergePrograms(figs, into, map[string]string{})
		markTurns(panes, figs)
		memo.keep(panes, conv)
		mergeScreenSizes(panes, into)
		fig := into[k.RowKey("gk")]
		return fig.Text()
	}
	const hidden = "  Allow this command?\n"
	top := func(used string) string { return "  main /p/t/gk      " + used + " / 500k │ [Dashboard]\n" }
	for i, step := range []struct {
		screen, shown string
		minute, used  int
		want          string
	}{
		{top("100k"), "", 1, 99000, "100k"},
		{hidden, "", 1, 99000, "100k"},
		{hidden, "", 2, 200000, "200k"},
		{hidden, "", 3, 300000, "300k"},
		{top("401k"), id, 4, 400000, "401k"},
		{hidden, "", 4, 400000, "401k"},
		{hidden, id, 4, 400000, "401k"},
		{hidden, "another", 4, 400000, "400k"},
		{hidden, "", 4, 400000, "400k"},
	} {
		if got := look(step.screen, step.shown, step.minute, step.used); got != step.want {
			t.Errorf("step %d: %q, want %q", i, got, step.want)
		}
	}
}
