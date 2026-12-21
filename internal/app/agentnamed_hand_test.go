package app

import (
	"strings"
	"testing"
	"time"
)

func TestRestartNamedForTwoHandStartedAgentsOfOneNameIsNotADeadEnd(t *testing.T) {
	r := newCloseEnv(t)
	r.listing(
		fakeSession{ID: "ag000051", Name: "twin", Cwd: r.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-twin1"},
		fakeSession{ID: "ag000052", Name: "twin", Cwd: r.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-twin2"},
	)
	r.poll(t)
	colon(r.m, "restart twin")
	if r.m.tv.ConfirmOpen() {
		t.Fatalf(":restart twin asked about one of two: %q", r.m.notice)
	}
	for _, want := range []string{"2 agents are named twin in one project", "/rename", ":restart NAME takes it"} {
		if !strings.Contains(r.m.notice, want) {
			t.Errorf("notice lacks %q: %q", want, r.m.notice)
		}
	}
	if strings.Contains(r.m.notice, "no name") || strings.Contains(r.m.notice, "cursor") {
		t.Errorf("the notice sends the person to a form that does not take them: %q", r.m.notice)
	}
}
