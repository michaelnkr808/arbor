package app

import (
	"strings"
	"testing"
)

func TestACutCloseOfferWaitsBehindANoticeAndSurvivesAKey(t *testing.T) {
	r := newCloseEnv(t)
	r.m.notice = "Closed keen-willow: it starts again as a new conversation"
	r.m.AddNotice("The close of witty-birch was cut short when Arbor quit: its /close was still running. :close witty-birch picks it up")
	if got := r.m.statusMessage(); !strings.HasPrefix(got, "Closed keen-willow") {
		t.Fatalf("the bottom line shows %q", got)
	}
	press(r.m, "j")
	if got := r.m.statusMessage(); !strings.Contains(got, "witty-birch picks it up") {
		t.Fatalf("after one key the offer is gone, the bottom line shows %q", got)
	}
	press(r.m, "j")
	if got := r.m.statusMessage(); strings.Contains(got, "picks it up") {
		t.Errorf("the offer stays after it was seen and a key was pressed: %q", got)
	}
}
