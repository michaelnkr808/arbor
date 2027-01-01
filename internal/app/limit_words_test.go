package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAnAgentAtItsUsageLimitCardSaysTheWayOnInTheDetailsAndThePipeline(t *testing.T) {
	e, name := askScene(t, programs.ByID(programs.IDGrok), gkScreen(t, "usage-limit-card-80x24"))
	e.pollAndSettle(t)
	want := "Weekly usage limit reached. It resets in 6 days; if you changed your login or plan, :restart " + name + " first, or wait until the limit resets"
	if panel := strings.Join(strings.Fields(pagePanel(e.m)), " "); !strings.Contains(panel, want) || strings.Contains(panel, "in its pane") {
		t.Errorf("the panel says %q", panel)
	}
	selectAgent(t, e.m, name)
	if d := e.m.oneDetail(); d == nil || !strings.HasSuffix(d.Note, " "+want+".") || strings.Contains(d.Note, "It asks") {
		t.Errorf("the details are %+v", d)
	}
}

func TestAnOrdinaryQuestionStaysToBeAnsweredInItsPaneInTheDetails(t *testing.T) {
	for file, asks := range map[string]string{
		"approval-command-captured-80x24": "A permission rule asks before this action.",
		"trust-question":                  "Do you trust the contents of this directory?",
	} {
		e, name := askScene(t, programs.ByID(programs.IDGrok), gkScreen(t, file))
		e.pollAndSettle(t)
		selectAgent(t, e.m, name)
		d := e.m.oneDetail()
		if d == nil || !strings.Contains(d.Note, " It asks \"") || !strings.Contains(d.Note, asks) || !strings.HasSuffix(d.Note, "\"; answer it in its pane.") {
			t.Errorf("%s: %+v", file, d)
		}
	}
}
