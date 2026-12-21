package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// A specialist's name is settled three times: when the request picks it, when
// the owner's y checks it, and when the agent starts. All three read records
// through one rule (workspace.RecordHoldsName), so the agent starts under the
// name the request was given, and the notice never says another agent took it
// unless something really changed in between.
//
// A record whose process was killed but is kept (it can come back with w)
// holds its name, in any project.
func TestAKeptRecordHoldsItsNameAtPickApproveAndStart(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(ws.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RolePath("literature.md"), []byte("---\nname: Literature\nkind: agent\nbackend: claudecode\n---\nYou read papers.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	other, err := ws.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// "lit" and "lit-2" are records of another project that are kept.
	session := `{"root_id":"root","active_node_id":"root","nodes":{"root":{"id":"root","type":"root","title":"root","status":"idle"},` +
		`"na":{"id":"na","parent_id":"root","type":"agent_link","title":"x","status":"idle","tmux_session":"lit"},` +
		`"nb":{"id":"nb","parent_id":"root","type":"agent_link","title":"x","status":"idle","tmux_session":"lit-2"}}}`
	if err := os.MkdirAll(filepath.Dir(ws.SessionPath(other.ID)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.SessionPath(other.ID), []byte(session), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	none := func(string) (bool, error) { return false, nil }

	// Pick: the first name of the series no record or session holds.
	var picked string
	for _, n := range []string{"lit", "lit-2", "lit-3", "lit-4"} {
		taken, err := ws.NameTaken(n, now, "", none)
		if err != nil {
			t.Fatal(err)
		}
		if !taken {
			picked = n
			break
		}
	}
	if picked != "lit-3" {
		t.Fatalf("picked %q, want lit-3 (lit and lit-2 are kept records)", picked)
	}
	req, err := ws.AskSpecialist(workspace.SpecialistAsk{ProjectID: r.alpha.ID, Lead: "boss", Craft: "Literature", Name: picked, Why: "x"}, now)
	if err != nil {
		t.Fatal(err)
	}
	// Approve: the same name passes y.
	snap, err := ws.SnapshotRequest(req.ID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := ws.BeginApprove(req.ID, snap.Hash, now, none, ownsAll)
	if err != nil {
		t.Fatalf("y refused the name the request was given: %v", err)
	}
	// Start: the agent really starts under that name, and the notice says so.
	started, ok := r.s.startAgentAs(tmuxdesk.StartOptions{Name: picked, Dir: r.alpha.Path}, r.alpha.ID, "", false, "", true)().(AgentStartedMsg)
	if !ok || started.Err != nil {
		t.Fatalf("the start failed: %+v", started)
	}
	if got := r.opts[len(r.opts)-1].Name; got != picked || started.Name != picked {
		t.Fatalf("the agent started as %q, not as approved (%q)", got, picked)
	}
	started.SpecialistRequest, started.SpecialistAttempt = req.ID, res.Attempt
	r.run(t, r.s.HandleAgentStarted(started))
	if strings.Contains(r.h.notice, "NOT") || !strings.Contains(r.h.notice, "Started lit-3") {
		t.Errorf("notice %q", r.h.notice)
	}
}
