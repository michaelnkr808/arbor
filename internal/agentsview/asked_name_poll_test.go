package agentsview

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestWGoesBackToTheAskedNameTheLastPollSawItsOwnRecordHold(t *testing.T) {
	r, calls := resumeRig(t)
	n := askedRecord(t, r, "exp", "exp")
	n.Process.TmuxSession, n.Paused = "exp-2", true
	r.s.agents.Started["exp-2"] = StartedAgent{At: time.Now()}
	r.s.syncRoles()
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "exp-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "exp" || o.Again != "exp-2" {
		t.Errorf("w on the paused exp-2, asked as exp, with no other record and no session under exp: options = %+v", o)
	}
}

func movedToExp2(t *testing.T, r *branchRig) *tree.Node {
	t.Helper()
	n := askedRecord(t, r, "exp", "exp")
	n.Process.TmuxSession, n.Paused = "exp-2", true
	r.s.agents.Started["exp-2"] = StartedAgent{At: time.Now()}
	r.s.syncRoles()
	return n
}

func TestRAndCloseGoBackToTheAskedNameTheLastPollSawItsOwnRecordHold(t *testing.T) {
	r, calls := resumeRig(t)
	movedToExp2(t, r)
	if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{ID: "sess-1", Dir: r.alpha.Path, Name: "exp-2", AskedName: "exp", ProjectID: r.alpha.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.StartFreshAs(context.Background(), r.alpha.Path, "exp-2", false, ""); err != nil {
		t.Fatal(err)
	}
	for i, what := range []string{"R", ":close"} {
		if o := (*calls)[i]; o.Name != "exp" || o.Again != "exp-2" {
			t.Errorf("%s on exp-2, asked as exp, its own record the only one the last poll saw under exp: options = %+v", what, o)
		}
	}
}

func TestWKeepsTheDigitsWhileAnotherAgentHoldsTheAskedName(t *testing.T) {
	r, calls := resumeRig(t)
	other, err := r.h.tree.AddAgentNode(tree.RootID, "exp", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	other.ClaudeID, other.Process.TmuxSession, other.Paused = "term-other", "exp", true
	movedToExp2(t, r)
	r.s.AfterUpdate()
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "exp-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "exp-2" || o.Again != "" {
		t.Errorf("w on exp-2 while another paused agent keeps exp: options = %+v", o)
	}
}

func TestWTakesTheAskedNameAnotherRecordGaveUpSinceTheLastPoll(t *testing.T) {
	r, calls := resumeRig(t)
	other, err := r.h.tree.AddAgentNode(tree.RootID, "exp", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	other.ClaudeID, other.Process.TmuxSession, other.Paused = "term-other", "exp", true
	askedRecord(t, r, "exp-2", "exp").Paused = true
	r.s.agents.Started["exp-2"] = StartedAgent{At: time.Now()}
	other.Status = tree.StatusKilled
	r.s.AfterUpdate()
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "exp-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "exp" || o.Again != "exp-2" {
		t.Errorf("w on exp-2 after the record that held exp ended: options = %+v", o)
	}
}

func TestWReadsAnotherWindowsSaveOfItsOwnRecordAsItsOwn(t *testing.T) {
	r, calls := resumeRig(t)
	n := movedToExp2(t, r)
	r.s.AfterUpdate()
	saved := filepath.Join(r.h.ws.Home(), "projects", r.alpha.ID, "session.json")
	writeLines(t, saved, `{"root_id":"1","nodes":{"`+n.ID+`":{"id":"`+n.ID+`","type":"agent_link","status":"idle","tmux_session":"exp","paused":true}}}`)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "exp-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "exp" || o.Again != "exp-2" {
		t.Errorf("w on exp-2 while the other window's save still has its own record under exp: options = %+v", o)
	}
	writeLines(t, saved, `{"root_id":"1","nodes":{"9.9":{"id":"9.9","type":"agent_link","status":"idle","tmux_session":"exp","paused":true}}}`)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "exp-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[1]; o.Name != "exp-2" || o.Again != "" {
		t.Errorf("w on exp-2 while the other window saved another paused agent under exp: options = %+v", o)
	}
}

func TestWKeepsTheDigitsWhileARemovedProjectsRecordKeepsTheAskedName(t *testing.T) {
	r, calls := resumeRig(t)
	n := movedToExp2(t, r)
	r.s.AfterUpdate()
	left := filepath.Join(r.h.ws.Home(), "projects", "removed-123", "session.json")
	writeLines(t, left, `{"root_id":"1","nodes":{"`+n.ID+`":{"id":"`+n.ID+`","type":"agent_link","status":"idle","tmux_session":"exp","paused":true}}}`)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "exp-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "exp-2" || o.Again != "" {
		t.Errorf("w on exp-2 while a removed project's paused record, with the same node id, keeps exp: options = %+v", o)
	}
}

func twoRecordsUnderExp2(t *testing.T, r *branchRig) (x, y *tree.Node) {
	t.Helper()
	x = askedRecord(t, r, "exp-2", "exp")
	y = askedRecord(t, r, "exp-2", "exp")
	x.Paused, y.Paused = true, true
	r.s.agents.Started["exp-2"] = StartedAgent{At: time.Now()}
	r.s.AfterUpdate()
	return x, y
}

func TestTwoRecordsUnderOneSessionNameGiveNoOwnRecord(t *testing.T) {
	for i := range 16 {
		r, calls := resumeRig(t)
		x, y := twoRecordsUnderExp2(t, r)
		if asked, self := r.s.ownRecord(r.alpha.ID, "exp-2"); asked != "exp" || self != (tracking.NameHolder{}) {
			t.Fatalf("two records under exp-2: asked %q, own record %+v; want exp and none", asked, self)
		}
		held := x
		if i%2 == 1 {
			held = y
		}
		saved := filepath.Join(r.h.ws.Home(), "projects", r.alpha.ID, "session.json")
		writeLines(t, saved, `{"root_id":"1","nodes":{"`+held.ID+`":{"id":"`+held.ID+`","type":"agent_link","status":"idle","tmux_session":"exp","paused":true}}}`)
		if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "exp-2", false); err != nil {
			t.Fatal(err)
		}
		if o := (*calls)[0]; o.Name == "exp" {
			t.Fatalf("round %d: w on exp-2, two records under it, the other window's save holding exp with one of them: took exp (options %+v)", i, o)
		}
	}
}

func TestRStartsAgainAsTheNodeItWasGiven(t *testing.T) {
	r, calls := resumeRig(t)
	x, _ := twoRecordsUnderExp2(t, r)
	saved := filepath.Join(r.h.ws.Home(), "projects", r.alpha.ID, "session.json")
	writeLines(t, saved, `{"root_id":"1","nodes":{"`+x.ID+`":{"id":"`+x.ID+`","type":"agent_link","status":"idle","tmux_session":"exp","paused":true}}}`)
	if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{ID: "sess-1", Dir: r.alpha.Path, Name: "exp-2", AskedName: "exp", ProjectID: r.alpha.ID, Node: x.ID}); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "exp" {
		t.Errorf("R of node %s, whose own save holds exp: options = %+v", x.ID, o)
	}
}
