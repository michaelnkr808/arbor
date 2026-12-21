package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const ocAppCutMark = ocAppPrompt + "   ⬝⬝⬝⬝⬝⬝⬝esc...upt  ↓ 1 shell · 12.3K (6%)\n"

func TestAnOpenCodeRowArborCannotReadSaysUnknownEverywhere(t *testing.T) {
	for name, screen := range map[string]string{"cut spinner": ocAppCutMark, "empty": ""} {
		e := openCodeStateEnv(t, screen)
		row := openCodeRowOf(t, e.m)
		if row.State != "unknown" || row.NeedsYou() || row.Warn {
			t.Errorf("%s: row %q needs you %v", name, row.State, row.NeedsYou())
		}
		if word, class := oneStateOf(row); word != "live" || class != ui.OneIdle {
			t.Errorf("%s: one-screen %q %v", name, word, class)
		}
		if got := pipelineStateOf(t, e.m); got != pipeline.StateIdle {
			t.Errorf("%s: Pipeline state %d", name, got)
		}
	}
}

func TestAnOpenCodeSessionIdleAtAnEmptyBoxBeforeItsFirstAnswerIsIdleEverywhere(t *testing.T) {
	e := openCodeStateEnv(t, ocAppNew)
	row := openCodeRowOf(t, e.m)
	if word, _ := oneStateOf(row); row.State != "idle" || word != "idle" || pipelineStateOf(t, e.m) != pipeline.StateIdle {
		t.Errorf("row %q one-screen %q", row.State, word)
	}
}

func TestAnOpenCodeScreenThatTurnsUnreadableNeverRings(t *testing.T) {
	d := openCodeNotifyDesk(t)
	for _, screen := range []string{ocAppWorking, ocAppCutMark, "", ocAppCutMark, ocAppPermission, ocAppCutMark, ocAppCutMark} {
		setCapture(t, screen)
		d.pollAndSend(t)
	}
	if got := d.alerts(t); len(got) != 1 || got[0] != script("oc needs you") {
		t.Errorf("notifications = %v", got)
	}
}
