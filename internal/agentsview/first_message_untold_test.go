package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAHeldFirstMessageWhoseAgentCannotBeToldSaysSoOnItsRow(t *testing.T) {
	r, project := slowCodex(t, tmuxdesk.ErrAgentNotTold)
	if err := r.typesFirst(project, "You are Px."); !FirstHeld(err) {
		t.Fatalf("err %v", err)
	}
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tmy codex\t100\tcodex")
	r.setScreens(t, "_7", codexIdleBox)
	res := r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); e.State != workspace.HeldWaiting || e.Stopped != "" || len(r.typed()) != 0 {
		t.Errorf("held %+v, typed %q", e, r.typed())
	}
	if want := "waiting: Arbor can't tell which process in ag's pane is the agent"; len(res) == 0 || !strings.Contains(res[len(res)-1].wait, want) {
		t.Errorf("results %+v, want %q", res, want)
	}
}
