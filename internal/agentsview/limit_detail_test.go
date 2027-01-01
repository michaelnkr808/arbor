package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func askingDetail(t *testing.T, id, screen string) (asks, reason string) {
	t.Helper()
	k := programs.ByID(id)
	note := screenLook(k.Program)(screen)
	p := CodexPane{Name: "keen", Runtime: k.Runtime, State: CodexState(note.State), Asks: note.Asks, NotIdle: note.NotIdle}
	s := &State{}
	s.agents.BasicPanes = []CodexPane{p}
	row := s.basicRow(p)
	if !row.NeedsYou() || row.Asks == "" {
		t.Fatalf("the row says %q, %q", row.State, row.Asks)
	}
	return row.Asks, s.basicDetail(row).Reason
}

func TestTheDetailsOfAnAgentAtItsUsageLimitCardSayTheWayOn(t *testing.T) {
	_, got := askingDetail(t, programs.IDGrok, grokRealScreen(t, "usage-limit-card-80x24"))
	if want := "Weekly usage limit reached. It resets in 6 days; if you changed your login or plan, :restart keen first, or wait until the limit resets"; got != want {
		t.Errorf("reason %q, want %q", got, want)
	}
}

func TestTheDetailsOfAnOrdinaryQuestionSayToAnswerItInItsPane(t *testing.T) {
	for name, c := range map[string]struct{ id, screen string }{
		"Grok Build approval": {programs.IDGrok, grokRealScreen(t, "approval-command-captured-80x24")},
		"Grok Build trust":    {programs.IDGrok, grokRealScreen(t, "trust-question")},
		"Antigravity trust":   {programs.IDAntigravity, realAgyScreen(t, "01-start.txt")},
	} {
		asks, got := askingDetail(t, c.id, c.screen)
		if want := "It asks \"" + asks + "\"; answer it in its pane"; got != want {
			t.Errorf("%s: reason %q, want %q", name, got, want)
		}
	}
}
