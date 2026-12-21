package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A request Arbor accepted can always be approved when nothing changed since:
// the name picked when asking and the check at y are one rule
// (workspace.NameTaken), so y never refuses the name the request was given.
func TestAnAcceptedRequestsNameIsNeverRefusedAtApprove(t *testing.T) {
	e := newReqEnv(t)
	other, err := e.ws.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// "web-literature-2" is a kept record of another project (its process was killed, w can bring it back): it can be
	// brought back under that name, so the pick must skip it; the first and
	// third run.
	session := `{"root_id":"root","active_node_id":"root","nodes":{"root":{"id":"root","type":"root","title":"root","status":"idle"},` +
		`"na":{"id":"na","parent_id":"root","type":"agent_link","title":"web-literature-2","status":"idle","tmux_session":"web-literature-2"}}}`
	if err := os.MkdirAll(filepath.Dir(e.ws.SessionPath(other.ID)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.ws.SessionPath(other.ID), []byte(session), 0o600); err != nil {
		t.Fatal(err)
	}
	e.sessions["web-literature"] = true
	e.sessions["web-literature-3"] = true
	if code, _, errs := e.run("%1", "specialist", "request", "--identity", "Literature", "--why", "x"); code != 0 {
		t.Fatalf("request: %d %s", code, errs)
	}
	reqs, _, err := e.ws.ListRequests()
	if err != nil || len(reqs) != 1 {
		t.Fatalf("requests %v %v", reqs, err)
	}
	r := reqs[0]
	if r.Name != "web-literature-4" {
		t.Fatalf("picked %q, want web-literature-4 (the first that does not run and can't be brought back)", r.Name)
	}
	snap, err := e.ws.SnapshotRequest(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	// y: the same tmux facts, nothing changed.
	live := func(n string) (bool, error) { return e.sessions[n], nil }
	if _, err := e.ws.BeginApprove(r.ID, snap.Hash, e.now, live, func(string, string) (bool, error) { return false, nil }); err != nil {
		t.Errorf("y refused the name the request was given: %v", err)
	}
}
