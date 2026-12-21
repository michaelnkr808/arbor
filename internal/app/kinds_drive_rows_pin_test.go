package app

import (
	"slices"
	"testing"
	"time"
)

func TestPinDriveTargetsAreTheProgramsArborDrives(t *testing.T) {
	for _, lead := range []string{"boss", "cx"} {
		e := newDeskEnv(t)
		e.setSessions("cx")
		e.setPanes(codexPaneLine("cx", e.a.Path))
		e.listing(fakeSession{ID: "ag000010", Name: "boss", Cwd: e.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-boss"})
		setCapture(t, idleScreen)
		if err := e.m.ws.SetProjectLead(e.a.ID, lead); err != nil {
			t.Fatal(err)
		}
		e.poll(t)
		codexRowNamed(t, e.m, "cx")
		var leads []string
		for _, r := range e.m.leadRows() {
			leads = append(leads, r.Name+"/"+r.Runtime)
		}
		want := []string{"boss/claude"}
		if lead == "cx" {
			want = []string{"cx/codex"}
		}
		if !slices.Equal(append([]string{}, leads...), want) {
			t.Errorf("lead %s: lead rows %v, want %v", lead, leads, want)
		}
		e.m.autopilot.last.Active = true
		var driven []string
		for pane, a := range e.m.autopilotAgents() {
			driven = append(driven, pane+"/"+a.SessionID)
		}
		slices.Sort(driven)
		if !slices.Equal(driven, []string{"%1/", "%60010/sess-boss"}) {
			t.Errorf("lead %s: the autopilot may drive %v", lead, driven)
		}
	}
}
