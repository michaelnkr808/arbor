package app

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestCloseOfAnAgentWithDigitsIsNotHeldByTheAgentWithoutThem(t *testing.T) {
	r := newCloseEnv(t)
	delete(fixtureHosts[r.deskEnv], closeIDs["spec"])
	delete(fixtureHosts[r.deskEnv], closeIDs["solo"])
	r.listing(
		fakeSession{ID: closeIDs["boss"], Name: "boss", Cwd: r.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-boss"},
		fakeSession{ID: closeIDs["spec"], Name: "arb", Cwd: r.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-spec"},
		fakeSession{ID: closeIDs["solo"], Name: "arb-97", Cwd: r.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-solo"},
	)
	r.poll(t)
	n := r.m.tv.ClaudeNodeFor(closeIDs["solo"])
	n.Process.TmuxSession, n.AskedName = "arb-97", "arb-97"
	spec := r.m.tv.ClaudeNodeFor(closeIDs["spec"])
	spec.Process.TmuxSession, spec.AskedName = "arb", "arb"
	other := workspace.CloseClaim{Token: "other-window", Session: "arb", Until: time.Now().Add(time.Hour)}
	if err := r.m.ws.ClaimClose(workspace.CloseKey(r.a.ID, "arb"), other, time.Now()); err != nil {
		t.Fatal(err)
	}
	selectAgent(t, r.m, "arb-97")
	colon(r.m, "close")
	if r.m.closing.phase != closeConfirm {
		t.Fatalf("arb-97 is held by the close of arb: phase %v notice %q", r.m.closing.phase, r.m.notice)
	}
	if r.m.closing.claimKey == workspace.CloseKey(r.a.ID, "arb") {
		t.Errorf("claim key %q is arb's", r.m.closing.claimKey)
	}
}

func TestAnAgentsRecordsAreKeptUnderTheNameItWasAskedFor(t *testing.T) {
	row := func(tmux string) agentsview.RestartRow {
		return agentsview.RestartRow{Name: tmux, TmuxName: tmux, ProjectID: "p1"}
	}
	key := func(tmux, asked string) string {
		return inboxview.NudgeKey(inboxview.LeadSeen{ProjectID: "p1", Name: tmux, Plain: agentSeriesName(row(tmux), asked)})
	}
	if key("arb-97", "arb-97") == key("arb", "arb") {
		t.Error("arb-97 shares arb's record")
	}
	if key("arb-2", "arb") != key("arb", "arb") {
		t.Error("arb-2 asked as arb lost its record")
	}
	if key("arb-97-2", "arb-97") != key("arb-97", "arb-97") {
		t.Error("arb-97-2 asked as arb-97 lost its record")
	}
	if key("boss-2", "") != key("boss", "") {
		t.Error("a record with no asked name lost the shape rule")
	}
}
