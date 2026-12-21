package agentsview

import (
	"context"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestHeldCancelDuringATmuxCallIsNotRefused(t *testing.T) {
	r, _ := heldRig(t)
	r.hold(t, "never typed")
	r.setScreens(t, "_7", idleClaudeScreen)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.s.agents.Ctx = ctx
	onTake(t, func() {
		t.Setenv("FAKE_TMUX_SLEEP", "30")
		seen := len(r.calls())
		go func() {
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				if len(r.calls()) > seen {
					break
				}
			}
			cancel()
		}()
	})
	r.tick(t)
	if r.pastes() != 0 {
		t.Fatalf("typed: %q", r.calls())
	}
	r.reread(t)
	e := onlyHeld(t, r.heldFile(t))
	if e.State != workspace.HeldWaiting || e.Refused != "" || e.Why != "" {
		t.Errorf("held %+v, want waiting and not refused", e)
	}
}
