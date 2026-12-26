package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestACapturedGrokCardShowsOnHomeInTheInboxAndThePipeline(t *testing.T) {
	for file, want := range map[string][]string{
		"approval-command-captured-130x42": {"touch approval-test.txt", "1. Always allow: touch approval-test.txt", "3. Yes, proceed", "4. No, reject", "5. Never allow"},
		"approval-command-captured-80x24":  {"touch approval-test.txt", "3. Yes, proceed", "4. No, reject", "5. Never allow"},
		"approval-command-captured-45x24":  {"waiting for your answer in its pane"},
		"approval-edit-captured-130x42":    {"Allow Edit to /p/work/proj/notes.txt?", "2. Yes, allow edits in proj/", "3. Yes", "4. No, reject"},
		"approval-edit-captured-80x24":     {"waiting for your answer in its pane"},
	} {
		t.Run(file, func(t *testing.T) {
			e, name := askScene(t, programs.ByID(programs.IDGrok), gkScreen(t, file))
			e.pollAndSettle(t)
			rows := e.m.agents.InboxRows()
			at := slices.IndexFunc(rows, func(r agentsview.Row) bool { return r.TmuxName == name })
			if at < 0 || !rows[at].NeedsYou() || !strings.Contains(rows[at].Asks, "A permission rule asks before this action.") {
				t.Fatalf("inbox rows %+v", rows)
			}
			if v := e.m.homeView(); !v.NeedsYou || !strings.Contains(v.Needs, name) {
				t.Errorf("Home says %q", v.Needs)
			}
			panel := strings.Join(strings.Fields(pagePanel(e.m)), " ")
			for _, w := range append([]string{name + " · ", "asks you"}, want...) {
				if !strings.Contains(panel, w) {
					t.Errorf("no %q in the panel: %s", w, panel)
				}
			}
		})
	}
}

func TestACapturedGrokCardAlertsOnce(t *testing.T) {
	d := newNotifyDesk(t)
	d.showWaiting(t, waitingProgram{programs.IDGrok, gkScreen(t, "approval-command-captured-80x24"), gkScreen(t, "idle-empty")}, true, "1700000000")
	for range 5 {
		d.pollAndSend(t)
	}
	if got, want := d.alerts(t), []string{script("ag needs you")}; !reflect.DeepEqual(got, want) {
		t.Errorf("alerts %v, want %v", got, want)
	}
}

func TestALeadAtACapturedGrokCardGetsNoNudge(t *testing.T) {
	r := newNudgeRig(t, programs.IDGrok)
	line, typed := r.read(t, 0, gkScreen(t, "approval-command-captured-80x24"))
	if len(typed) != 0 || line != "not nudged yet: it waits for your answer, the nudge comes after it" {
		t.Errorf("typed %q, the flag says %q", typed, line)
	}
}
