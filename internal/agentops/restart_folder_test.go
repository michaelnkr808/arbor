package agentops

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// folderRestartRow is the rig's parent: an agent Arbor started in the project
// folder itself (no worktree), with a recorded tmux session, pane and process.
func folderRestartRow(t *testing.T, r *foldRig) RestartRow {
	t.Helper()
	p := r.parent
	// The record Arbor wrote when it started the agent (its process's
	// identity), in the conversation the row lists.
	tracking.WriteProcess(p, tracking.Written{Pane: tracking.Pane{Server: r.h.server, Session: "par", ID: "%3", First: tracking.Proc{PID: 300, Start: "S300"}}, At: time.Now()})
	p.ClaudeCwd, p.ResumeID = r.repo, "sess-P1"
	return RestartRow{Key: "claude:P1", Name: "parent", Project: "Proj", Runtime: tree.RuntimeClaude, State: "idle", ListID: "P1",
		SessionID: "sess-P1", Cwd: r.repo, TmuxName: "par", Pane: "%3", PID: 300, ProcStart: "S300"}
}

// :restart covers an agent Arbor started in the project folder: it stops the
// recorded session and starts the same conversation again in the same folder.
func TestRestartCoversAnAgentInTheProjectFolder(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	r.h.restartRows = []RestartRow{folderRestartRow(t, r)}
	r.beginRestart(t)
	if items := r.st.fold.Restart.Items; len(items) != 1 || !items[0].Own || items[0].Dir != r.repo || items[0].Name != "par" {
		t.Fatalf("items %+v skipped %+v", items, r.st.fold.Restart.Skipped)
	}
	r.press(t, "y")
	if want := []string{"par %3 300"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Errorf("stops = %v, want %v", r.h.stopCalls, want)
	}
	if want := []resumeCall{{tree.RuntimeClaude, "sess-P1", r.repo, "par", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes = %v, want %v", r.h.resumes, want)
	}
	if !strings.Contains(r.h.notice, "Restarted 1 agent") {
		t.Errorf("notice %q", r.h.notice)
	}
}

// Every other check stays: the pane, the folder and the recorded process must
// match what Arbor recorded, or the agent is skipped.
func TestRestartInTheProjectFolderStillChecksWhichAgentItIs(t *testing.T) {
	for name, change := range map[string]func(row *RestartRow, n *tree.Node){
		"wrong pane":    func(row *RestartRow, _ *tree.Node) { row.Pane = "%99" },
		"wrong folder":  func(row *RestartRow, _ *tree.Node) { row.Cwd = "/somewhere/else" },
		"no folder":     func(_ *RestartRow, n *tree.Node) { n.ClaudeCwd = "" },
		"no process":    func(_ *RestartRow, n *tree.Node) { n.Process.TmuxPID = 0 },
		"not in tmux":   func(_ *RestartRow, n *tree.Node) { n.Process.TmuxSession, n.Process.TmuxPane = "", "" },
		"working":       func(row *RestartRow, _ *tree.Node) { row.State = "working" },
		"arbor's own":   func(row *RestartRow, _ *tree.Node) { row.OwnHost = true },
		"waiting on us": func(row *RestartRow, _ *tree.Node) { row.State = "needs-you" },
	} {
		r := newFoldRigMode(t, rigProjectParent)
		row := folderRestartRow(t, r)
		change(&row, r.parent)
		r.h.restartRows = []RestartRow{row}
		r.h.polled = true
		if r.st.BeginRestartAll(); r.st.AgentFoldOpen() {
			t.Errorf("%s: the agent was offered", name)
		}
	}
}
