package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func addCodexRecord(t *testing.T, tm *tree.Manager, p workspace.Project, name string, change func(*tree.Node)) string {
	t.Helper()
	n, err := tm.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.ClaudeName, n.AgentRuntime, n.Kept, n.ClaudeCwd = name, name, tree.RuntimeCodex, true, p.Path
	n.ResumeID, n.ResumeReported = "0199a2b3-c4d5-7e6f-8a9b-0000000000"+name[:2], true
	gone, _, err := workspace.NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	n.ReportAs = gone
	tracking.ClearProcess(n)
	change(n)
	return n.ID
}

func todaysLog(t *testing.T, ws *workspace.Workspace) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(ws.Home(), "log", time.Now().Format(workspace.DayLayout)+".md"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func lostLine(name string) string {
	return "Agent \"" + name + "\"" + agentops.LostReportWords
}

func TestAFoldedOrEndedCodexAgentNeverLosesItsReportAtTheNextStart(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	p, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	tm, err := OpenTree(ws.SessionPath(p.ID))
	if err != nil {
		t.Fatal(err)
	}
	folded := addCodexRecord(t, tm, p, "fo", func(n *tree.Node) { n.Status = tree.StatusFolded })
	ended := addCodexRecord(t, tm, p, "en", func(n *tree.Node) {
		n.EndedByYou, n.WorktreePath, n.WorktreeBranch = true, t.TempDir(), "arbor/en"
	})
	paused := addCodexRecord(t, tm, p, "pa", func(n *tree.Node) { n.Paused = true })
	if err := tree.Save(ws.SessionPath(p.ID), tm.State()); err != nil {
		t.Fatal(err)
	}

	openModel(t, ws, p, realDir(t))

	log := todaysLog(t, ws)
	for _, c := range []struct{ id, name string }{{folded, "fo"}, {ended, "en"}} {
		n := recordOnDisk(t, ws, p, c.id)
		if n == nil || n.ReportAs == "" || !n.ResumeReported {
			t.Errorf("%s: the record lost its report: %+v", c.name, n)
		}
		if strings.Contains(log, lostLine(c.name)) {
			t.Errorf("%s: the log says it lost its report:\n%s", c.name, log)
		}
	}
	if n := recordOnDisk(t, ws, p, paused); n == nil || n.ReportAs != "" || !strings.Contains(log, lostLine("pa")) {
		t.Errorf("a paused record whose report is gone: %+v, log:\n%s", n, log)
	}
}
