package agentsview

import (
	"context"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestTheFreeLimitBoxIsStillReadFromTheScreen(t *testing.T) {
	for name, want := range map[string]bool{"offer-new-session-120.txt": true, "offer-after-answer-120.txt": true, "failed-error-120.txt": false} {
		note := screenLook(programs.ByRuntime(reportingRuntime(t)).Program)(stuckScreen(t, name))
		if note.Unreported != want {
			t.Errorf("%s: unreported %v", name, note.Unreported)
		}
		ws := workspace.Open(t.TempDir())
		putEvents(t, ws, "a", eventLines(eventsReporter, "started ses_own", "finished ses_own"))
		panes := []CodexPane{{Name: "a", Runtime: reportingRuntime(t), proc: eventsPane}}
		panes[0].takeNote(programs.ByRuntime(reportingRuntime(t)).Program, note)
		before := panes[0].State
		takeOwnEvents(context.Background(), eventsDesk(false), ws, panes, func(string) string { return "ses_own" }, eventsClock)
		if panes[0].told == want || want && panes[0].State != before {
			t.Errorf("%s: told %v, state %q after %q", name, panes[0].told, panes[0].State, before)
		}
	}
}
