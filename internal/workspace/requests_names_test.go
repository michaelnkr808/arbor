package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// One rule for a taken name (Workspace.NameTaken), asked both when a
// specialist's name is picked and when y approves it: a name is taken by
// anything that runs or can be brought back under it, in any project, and not
// by a finished agent's Recent card.

// saveTree writes a project's saved tree: a root and the given agent nodes,
// each a JSON object (so a record's tmux session can be written as a file has it).
func saveTree(t *testing.T, w *Workspace, projectID string, agents ...string) {
	t.Helper()
	nodes := []string{`"root":{"id":"root","type":"root","title":"root","status":"idle"}`}
	for i, a := range agents {
		id := "n" + string(rune('a'+i))
		nodes = append(nodes, `"`+id+`":`+strings.Replace(a, "{", `{"id":"`+id+`","parent_id":"root",`, 1))
	}
	text := `{"root_id":"root","active_node_id":"root","nodes":{` + strings.Join(nodes, ",") + `}}`
	if err := os.MkdirAll(filepath.Dir(w.SessionPath(projectID)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.SessionPath(projectID), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestNameTakenIsOneRuleWithARowForEachKindOfHolder(t *testing.T) {
	w, p, now := requestHome(t)
	other, err := w.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := w.AddSpecialist(p.ID, "mine-spec"); err != nil {
		t.Fatal(err)
	}
	live := func(n string) (bool, error) { return n == "live-one", nil }
	saveTree(t, w, other.ID,
		`{"type":"agent_link","title":"x","status":"idle","paused":true,"tmux_session":"paused-one"}`,
		`{"type":"agent_link","title":"x","status":"idle","stopped_by_restart":true,"tmux_session":"restart-stopped"}`,
		// Its process was killed but the record is kept: w can bring it back.
		`{"type":"agent_link","title":"x","status":"idle","tmux_session":"kept-one"}`,
		// Ended by the owner, killed or folded: nothing to bring back.
		`{"type":"agent_link","title":"x","status":"idle","ended_by_you":true,"tmux_session":"ended-one"}`,
		`{"type":"agent_link","title":"x","status":"killed","tmux_session":"killed-one"}`,
		`{"type":"agent_link","title":"x","status":"folded","tmux_session":"folded-one"}`,
	)
	if _, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Literature", Name: "waiting-one", Why: "x"}, now); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		"live-one":        true,  // a tmux session runs under it
		"boss":            true,  // a project's lead
		"mine-spec":       true,  // a project's specialist
		"paused-one":      true,  // a paused record in another project
		"restart-stopped": true,  // a record a restart stopped
		"kept-one":        true,  // a record whose process was killed but is kept
		"waiting-one":     true,  // a request that waits
		"ended-one":       false, // ended by the owner
		"killed-one":      false,
		"folded-one":      false,
		"never-heard-of":  false,
	} {
		got, err := w.NameTaken(name, now, "", live)
		if err != nil || got != want {
			t.Errorf("NameTaken(%s) = %v, %v; want %v", name, got, err, want)
		}
	}
	// The request being approved holds its own name, and nothing else's.
	r, _, _ := w.ListRequests()
	if got, _ := w.NameTaken("waiting-one", now, r[0].ID, live); got {
		t.Error("a request is refused its own name")
	}
	// A tree nobody can read: nobody can tell.
	if err := os.WriteFile(w.SessionPath(other.ID), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.NameTaken("never-heard-of", now, "", live); err == nil || !strings.Contains(err.Error(), "can't read "+w.SessionPath(other.ID)) || !strings.Contains(err.Error(), "fix its permissions, then try again") {
		t.Errorf("an unreadable tree: %v", err)
	}
	// The plain check of asking is the same rule with no look at what runs.
	if err := os.Remove(w.SessionPath(other.ID)); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.AgentNameTaken("live-one", now); got {
		t.Error("AgentNameTaken looked at a live session")
	}
}
