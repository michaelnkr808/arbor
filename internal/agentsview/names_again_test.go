package agentsview

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestWOnAnAgentWithNoRecordHereDoesNotTakeTheNameAnotherRecordKeeps(t *testing.T) {
	r, calls := resumeRig(t)
	r.s.agents.Started["web"] = StartedAgent{At: time.Now(), ProjectID: r.alpha.ID}
	kept := filepath.Join(r.h.ws.Home(), "projects", "removed-123", "session.json")
	writeLines(t, kept, `{"root_id":"1","nodes":{"9.9":{"id":"9.9","type":"agent_link","status":"idle","tmux_session":"web","paused":true}}}`)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "web", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "web-2" {
		t.Errorf("w on web, which this project has no record of, while another record keeps web: options = %+v", o)
	}
}

func betaKeepsWeb(t *testing.T, r *branchRig) *tree.Node {
	t.Helper()
	other := tree.NewManager("beta")
	theirs, err := other.AddAgentNode(tree.RootID, "web", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	theirs.ClaudeID, theirs.ResumeID, theirs.Process.TmuxSession, theirs.AskedName, theirs.Paused = "term-beta", "beta-conv", "web", "web", true
	r.h.others = append(r.h.others, ProjectTree{ID: "beta-123", Tree: other})
	r.s.syncRoles()
	r.s.RefreshNameClaims()
	return theirs
}

func keptUntouched(t *testing.T, n *tree.Node) {
	t.Helper()
	if n.Process.TmuxSession != "web" || !n.Paused || n.ResumeID != "beta-conv" {
		t.Errorf("beta's record changed: %+v", n)
	}
}

func TestWOnAnAgentAlphaHasNoRecordOfLeavesTheNameBetaKeeps(t *testing.T) {
	r, calls := resumeRig(t)
	theirs := betaKeepsWeb(t, r)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "web", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "web-2" || o.ProjectID != r.alpha.ID {
		t.Errorf("w on web while beta keeps web: options = %+v", o)
	}
	keptUntouched(t, theirs)
}

func TestStartFreshAsOnAnAgentAlphaHasNoRecordOfLeavesTheNameBetaKeeps(t *testing.T) {
	r, calls := resumeRig(t)
	theirs := betaKeepsWeb(t, r)
	if _, err := r.s.StartFreshAs(context.Background(), r.alpha.Path, "web", false, ""); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "web-2" || o.ProjectID != r.alpha.ID {
		t.Errorf(":close on web while beta keeps web: options = %+v", o)
	}
	keptUntouched(t, theirs)
}

func TestResumeKeepingOnAnAgentAlphaHasNoRecordOfLeavesTheNameBetaKeeps(t *testing.T) {
	r, calls := resumeRig(t)
	theirs := betaKeepsWeb(t, r)
	if _, err := r.s.ResumeKeeping(context.Background(), "sess-1", r.alpha.Path, "web", RestartLaunch{}); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "web-2" || o.ProjectID == "beta-123" {
		t.Errorf(":restart of an adopted web while beta keeps web: options = %+v", o)
	}
	keptUntouched(t, theirs)
}

func TestARecordBetaKeepsIsNotTakenAsTheProjectOfAnAgentRunInNoProject(t *testing.T) {
	r, _ := resumeRig(t)
	betaKeepsWeb(t, r)
	if got := r.s.roles.projectOfSession("web", "sess-1"); got != "" {
		t.Errorf("a paused record of another conversation gave the project %q", got)
	}
	if got := r.s.roles.projectOfSession("web", "beta-conv"); got != "beta-123" {
		t.Errorf("the paused record's own conversation gave the project %q", got)
	}
}

func TestStartFreshAsTakesTheProjectFromTheRecordNotFromTheFolder(t *testing.T) {
	r, calls := resumeRig(t)
	askedRecord(t, r, "exp-2", "exp")
	elsewhere := t.TempDir()
	if _, err := r.s.StartFreshAs(context.Background(), elsewhere, "exp-2", false, ""); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "exp" || o.Again != "exp-2" || o.ProjectID != r.alpha.ID {
		t.Errorf(":close on exp-2, run in a folder no project owns, its record asked as exp: options = %+v", o)
	}
}

func TestResumeKeepingTakesTheProjectFromTheRecordNotFromTheFolder(t *testing.T) {
	r, calls := resumeRig(t)
	askedRecord(t, r, "exp-2", "exp")
	elsewhere := t.TempDir()
	writeLines(t, filepath.Join(claudeSessionDir(r.h.home, elsewhere), "sess-1.jsonl"), `{}`)
	if _, err := r.s.ResumeKeeping(context.Background(), "sess-1", elsewhere, "exp-2", RestartLaunch{}); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "exp-2" || o.SeriesOf != "exp" {
		t.Errorf(":restart of an adopted exp-2, run in a folder no project owns, its record asked as exp: options = %+v", o)
	}
}

func TestWTakesTheProjectFromTheRecordWhenNoStartNotedIt(t *testing.T) {
	r, calls := resumeRig(t)
	n := movedToExp2(t, r)
	n.ResumeID = "sess-1"
	r.s.syncRoles()
	delete(r.s.agents.Started, "exp-2")
	elsewhere := t.TempDir()
	writeLines(t, filepath.Join(claudeSessionDir(r.h.home, elsewhere), "sess-1.jsonl"), `{}`)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", elsewhere, "exp-2", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "exp" || o.Again != "exp-2" || o.ProjectID != r.alpha.ID {
		t.Errorf("w on exp-2 with no start noted, run in a folder no project owns: options = %+v", o)
	}
}
