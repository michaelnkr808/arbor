package agentsview

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// An agent Arbor started for a project stays under that project, even when its
// process later cds elsewhere (Claude Code's Bash tool often moves to the git
// root). Here the project is a subfolder of another project's repo.
func startProjectRig(t *testing.T) (*filingRig, workspace.Project, workspace.Project, claudecode.Session) {
	t.Helper()
	r := newFilingRig(t)
	parentDir, err := workspace.CanonicalPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(parentDir, "sub")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	parent, err := r.h.ws.AddProject(parentDir)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := r.h.ws.AddProject(subDir)
	if err != nil {
		t.Fatal(err)
	}
	parent.Name, sub.Name = "parent", "sub"
	for _, p := range []workspace.Project{parent, sub} {
		if err := r.h.ws.RenameProject(p.ID, p.Name); err != nil {
			t.Fatal(err)
		}
	}
	s := claudecode.Session{ID: "own-1", SessionID: "own-1", Name: "ours", Cwd: parentDir, Kind: claudecode.KindInteractive, PID: 4242, State: claudecode.StateIdle, Started: time.Now()}
	return r, parent, sub, s
}

// startedOurs is this window's start record of the rig's agent: in pane %1
// on server srv, whose shell (900, S900) the claude started below at procA.
func startedOurs(project workspace.Project) StartedAgent {
	return StartedAgent{At: tracking.ParseStart(procA), ProjectID: project.ID, Dir: project.Path, Pane: "%1", PID: 900, Start: "S900", Server: "srv"}
}

func TestStartedAgentStaysUnderItsProjectWhenItsFolderMovesToTheParentRepo(t *testing.T) {
	r, _, sub, sess := startProjectRig(t)
	r.s.agents.Started = map[string]StartedAgent{"ours": startedOurs(sub)}
	r.poll(r.s, []claudecode.Session{sess}, map[string]string{sess.ID: "ours"}, "ours")
	if got := projectOf(r.s, "claude:own-1"); got != sub.ID {
		t.Errorf("an agent Arbor started for sub is under %q, want %q", got, sub.ID)
	}
}

// ownRecord is the record Arbor wrote of the rig's agent when it started it.
func ownRecord(t *testing.T, tr *tree.Manager) *tree.Node {
	t.Helper()
	n, err := tr.AddAgentNode(tree.RootID, "ours", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept = "own-1", true
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "ours", ID: "%1", First: tracking.Proc{PID: 4242, Start: procA}}, At: time.Now()})
	return n
}

func TestStartedAgentFoundByItsSavedNodeStaysUnderTheOpenProject(t *testing.T) {
	r, _, sub, sess := startProjectRig(t)
	r.h.project = sub // the open project: its tree holds the record
	ownRecord(t, r.h.tree)
	r.poll(r.s, []claudecode.Session{sess}, map[string]string{sess.ID: "ours"}, "ours")
	if got := projectOf(r.s, "claude:own-1"); got != sub.ID {
		t.Errorf("after a restart the agent is under %q, want %q", got, sub.ID)
	}
}

func TestAnAgentTheOwnerStartedKeepsFolderGrouping(t *testing.T) {
	r, parent, _, sess := startProjectRig(t)
	r.poll(r.s, []claudecode.Session{sess}, map[string]string{sess.ID: "mine"}, "mine")
	if got := projectOf(r.s, "claude:own-1"); got != parent.ID {
		t.Errorf("an outside agent in the parent folder is under %q, want %q", got, parent.ID)
	}
}

// After a restart of Arbor (no start record), with another project open,
// the record decides (tracking.ProjectOf row 1): the agent stays with the
// project whose tree holds its record, not its folder's. (The folder tmux
// started its pane in no longer decides: the design's project table has no
// such row.)
func TestStartedAgentAfterARestartStaysWithItsRecordsProjectWithAnotherProjectOpen(t *testing.T) {
	r, parent, sub, sess := startProjectRig(t)
	held := tree.NewManager("sub")
	ownRecord(t, held)
	r.h.others = []ProjectTree{{ID: sub.ID, Tree: held}}
	r.poll(r.s, []claudecode.Session{sess}, map[string]string{sess.ID: "ours"}, "ours")
	if got := projectOf(r.s, "claude:own-1"); got != sub.ID {
		t.Errorf("under %q, want %q (its cwd is in %q)", got, sub.ID, parent.ID)
	}
}

// proving is the marks of an agent Arbor started for project (origin row 4).
func proving(project string) tracking.Marks {
	return tracking.Marks{Project: project, KnownProject: true, OnlyArborFlags: true, PromptFiles: 1, PromptForSession: true, AloneInConv: true}
}

// With no start record and no record (Arbor restarted, the record was never
// written), the marks of its start decide (origin row 4, project row 3),
// whatever project is open: all of them. The session's project mark alone
// is no proof (agent-tracking.md, "Did Arbor start it?" row 4): such an agent goes
// by its folder.
func TestTheMarksOfItsStartWinWhateverProjectIsOpenAndNoNode(t *testing.T) {
	r, parent, sub, sess := startProjectRig(t)
	r.recognised = map[string]recognisedAgent{"own-1": {Marks: proving(sub.ID), ProjectID: sub.ID, PID: 4242, ProcStart: procA, Session: "ours", Pane: "%1"}}
	r.poll(r.s, []claudecode.Session{sess}, map[string]string{sess.ID: "ours"}, "ours")
	if got := projectOf(r.s, "claude:own-1"); got != sub.ID {
		t.Errorf("under %q, want %q", got, sub.ID)
	}
	marks := proving(sub.ID)
	marks.PromptFiles = 0 // its session's mark, nothing more
	r.recognised["own-1"] = recognisedAgent{Marks: marks, ProjectID: sub.ID}
	r.poll(r.s, []claudecode.Session{sess}, map[string]string{sess.ID: "ours"}, "ours")
	if got := projectOf(r.s, "claude:own-1"); got != parent.ID {
		t.Errorf("the project mark alone: under %q, want its folder's %q", got, parent.ID)
	}
}

func TestMarksNamingAnUnknownProjectFallThrough(t *testing.T) {
	r, parent, _, sess := startProjectRig(t)
	marks := proving("gone-project")
	marks.KnownProject = false
	r.recognised = map[string]recognisedAgent{"own-1": {Marks: marks, ProjectID: "gone-project"}}
	r.poll(r.s, []claudecode.Session{sess}, map[string]string{sess.ID: "ours"}, "ours")
	if got := projectOf(r.s, "claude:own-1"); got != parent.ID {
		t.Errorf("an unknown marked project: under %q, want folder grouping %q", got, parent.ID)
	}
}

func TestMFilingBeatsTheStartedProject(t *testing.T) {
	r, parent, sub, sess := startProjectRig(t)
	r.s.agents.Started = map[string]StartedAgent{"ours": startedOurs(sub)}
	r.poll(r.s, []claudecode.Session{sess}, map[string]string{sess.ID: "ours"}, "ours")
	pick(t, r.s, "claude:own-1", "parent")
	if got := projectOf(r.s, "claude:own-1"); got != parent.ID {
		t.Errorf("after m the agent is under %q, want %q", got, parent.ID)
	}
}
