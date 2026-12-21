package app

import (
	"testing"
)

func TestRestartByNameTypedOnAPageIsAnsweredByY(t *testing.T) {
	for _, ov := range []oneOverlayKind{ovHome, ovUsage, ovSettings} {
		r := newCloseEnv(t)
		r.m.openOverlay(ov)
		r.m.View()
		colon(r.m, "restart spec")
		r.m.View()
		if !r.m.tv.ConfirmOpen() {
			t.Fatalf("overlay %v: :restart spec asked nothing: notice %q", ov, r.m.notice)
		}
		if r.m.pageOpen() || !r.m.oneShowing() {
			t.Errorf("overlay %v: the question is under a page: overlay %v", ov, r.m.one.overlay)
		}
		hint := r.m.tv.ConfirmHint()
		send(r.m, keyMsg("y"))
		r.m.View()
		if r.m.tv.ConfirmOpen() && r.m.tv.ConfirmHint() == hint {
			t.Errorf("overlay %v: y did nothing: notice %q", ov, r.m.notice)
		}
	}
}
