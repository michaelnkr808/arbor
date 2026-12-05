package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Review: the Arbor name is always the name. A worktree
// agent started as "Planner" (tmux session and --name Planner) whose branch
// is arbor/planner-2 (an old agent's branch planner was still there) reads
// Planner, as its tmux session and Claude do, never its branch's slug; a
// saved record keeps the name it had before the upgrade.
func TestAWorktreeAgentsRowShowsItsArborNameNotItsBranch(t *testing.T) {
	s, h, _, _ := newState(t)
	h.tree = tree.NewManager("Root")
	n, _ := h.tree.AddAgentNode(tree.RootID, "Planner", tree.NodeAgent, "")
	n.WorktreeBranch = "arbor/planner-2"
	sess := bindTo(s, n, "term-p", "Planner", 600)
	if got := s.agentName(sess); got != "Planner" {
		t.Errorf("row name %q, want Planner (its tmux session and --name)", got)
	}
	// Started under api_fix: the branch slug is api-fix.
	m, _ := h.tree.AddAgentNode(tree.RootID, "api_fix", tree.NodeAgent, "")
	m.WorktreeBranch = "arbor/api-fix"
	if got := s.agentName(bindTo(s, m, "term-a", "api_fix", 601)); got != "api_fix" {
		t.Errorf("row name %q, want api_fix", got)
	}
	// A new start tmux gave Planner-2 (another agent keeps Planner): its
	// row says what tmux and --name say.
	if err := h.tree.RemoveNode(n.ID); err != nil {
		t.Fatal(err)
	}
	s.agents.Sessions = []claudecode.Session{{ID: "term-q", SessionID: "q", Name: "Planner-2", NameByUser: true, PID: 602, Kind: claudecode.KindInteractive}}
	s.agents.TmuxNames = map[string]string{"term-q": "Planner-2"}
	s.agents.TmuxPanes = map[string]string{"term-q": "%6"}
	s.agents.PanePIDs = map[string]int{"term-q": 602}
	s.agents.restore.starts = map[string]string{"term-q": "S602"}
	s.agents.Started = map[string]StartedAgent{"Planner-2": {At: time.Now(), Pane: "%6", PID: 602, Start: "S602", Server: "srv"}}
	if got := s.agentName(s.agents.Sessions[0]); got != "Planner-2" {
		t.Errorf("a new start under Planner-2: row name %q", got)
	}
}

// Regression: :close gave the agent a new jump letter. Until the poll
// lists the new process, the list still shows the old one, which the
// :close's start replaced (tracking rule row 2): that row is the record's
// (never "outside"), so the letter stays with the record.
func TestTheListingAStartReplacedStaysTheRecordsRow(t *testing.T) {
	s, h, alpha, _ := newState(t)
	n, _ := h.tree.AddAgentNode(tree.RootID, "fa", tree.NodeAgent, "")
	n.ClaudeID, n.Kept = "term-old", true
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "fa", ID: "%1", First: tracking.Proc{PID: 100, Start: "S100"}}, At: time.Now()})
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "fa", ID: "%1", First: tracking.Proc{PID: 200, Start: "S200"}}, At: time.Now()}) // :close's start
	old := claudecode.Session{ID: "term-old", SessionID: "old", Cwd: alpha.Path, PID: 100, Kind: claudecode.KindInteractive, State: claudecode.StateIdle}
	place(s, nil, old)
	s.agents.Groups = groupSessions(s.host.Workspace(), []claudecode.Session{old})
	s.agents.TmuxNames, s.agents.TmuxPanes, s.agents.PanePIDs = map[string]string{"term-old": "fa"}, map[string]string{"term-old": "%1"}, map[string]int{"term-old": 100}
	s.agents.restore.starts = map[string]string{"term-old": "S100"}
	s.agents.restore.server, s.agents.restore.serverOK = "srv", true
	s.agents.Outside = map[string]OutsideSession{"term-old": {PID: 100, ProcStart: "S100", SessionID: "old", Cwd: alpha.Path, TmuxSession: "fa", Pane: "%1", PanePID: 100}}
	for _, r := range s.AgentRows() {
		if r.Session == nil || r.Session.ID != "term-old" {
			continue
		}
		if r.Outside != nil {
			t.Errorf("the listing the :close replaced is drawn outside")
		}
		if got := s.labelIdent(r); got != "record:"+alpha.ID+":"+n.ID {
			t.Errorf("its letter is kept by %q, want the record", got)
		}
		return
	}
	t.Fatal("no row for the replaced listing")
}

// Review: an agent Arbor did not start keeps the project whose tree
// holds its record (tracking.ProjectOf row 1), also once its folder is in no
// project: a saved record's project does not change on an upgrade.
func TestAnAdoptedAgentKeepsItsRecordsProject(t *testing.T) {
	s, h, alpha, _ := newState(t)
	n, _ := h.tree.AddAgentNode(tree.RootID, "hd", tree.NodeAgent, "")
	n.ClaudeID = "term-h"
	tracking.Adopt(n, tracking.AdoptedProc{PID: 300, Start: "S300", Session: "hand", Pane: "%2", PanePID: 290})
	sess := claudecode.Session{ID: "term-h", SessionID: "h", Cwd: t.TempDir(), PID: 300, Kind: claudecode.KindInteractive}
	s.agents.Sessions = []claudecode.Session{sess}
	s.agents.TmuxNames, s.agents.TmuxPanes, s.agents.PanePIDs = map[string]string{"term-h": "hand"}, map[string]string{"term-h": "%2"}, map[string]int{"term-h": 290}
	s.agents.restore.starts = map[string]string{"term-h": "S300"}
	if w := s.whoIs(sess); w.adopted != n || w.project != alpha.ID {
		t.Errorf("the adopted agent's project %q (record %v), want %s", w.project, w.adopted != nil, alpha.ID)
	}
}
