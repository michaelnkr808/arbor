package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// A panel opened from : (Usage here) is not moved from under the owner by a
// jump request: it only hears that someone is waiting.
func TestJumpRequestWhileAPanelIsOpenOnlyNotesIt(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(blocked("aaaa0001", "a-approval", e.a.Path), blocked("bbbb0001", "b-approval", e.b.Path))
	e.poll(t)
	goView(e.m, common.ViewAgents)

	e.m.openOverlay(ovUsage)
	before := cursorName(t, e.m)
	_ = workspace.RequestNext(e.m.ws.Home(), time.Now())
	e.m.Update(waitTickMsg{})
	if e.m.one.overlay != ovUsage || cursorName(t, e.m) != before || !strings.Contains(e.m.notice, "waiting for you") {
		t.Errorf("usage panel: open %v, cursor %q, notice %q", e.m.one.overlay == ovUsage, cursorName(t, e.m), e.m.notice)
	}
}
