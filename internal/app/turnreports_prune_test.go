package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func reportFile(t *testing.T, ws *workspace.Workspace, age time.Duration) string {
	t.Helper()
	name, key, err := workspace.NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.OpenTurnReport(name, key); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(filepath.Join(ws.Home(), workspace.TurnReportDir, name+".json"), at, at); err != nil {
		t.Fatal(err)
	}
	return name
}

func saveReporting(t *testing.T, ws *workspace.Workspace, p workspace.Project, title, report string, change func(*tree.Node)) {
	t.Helper()
	tm, err := OpenTree(ws.SessionPath(p.ID))
	if err != nil {
		t.Fatal(err)
	}
	n, err := tm.AddAgentNode(tree.RootID, title, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.AgentRuntime, n.Kept, n.ClaudeCwd, n.ReportAs = title, tree.RuntimeCodex, true, p.Path, report
	if change != nil {
		change(n)
	}
	if err := tree.Save(ws.SessionPath(p.ID), tm.State()); err != nil {
		t.Fatal(err)
	}
}

func reportLeft(ws *workspace.Workspace, name string) bool {
	_, err := os.Stat(filepath.Join(ws.Home(), workspace.TurnReportDir, name+".json"))
	return err == nil
}

func TestReportFilesNoRecordUsesAreRemovedAtTheStart(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	a, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	used := reportFile(t, ws, 3*time.Hour)
	folded := reportFile(t, ws, 3*time.Hour)
	orphan := reportFile(t, ws, 3*time.Hour)
	young := reportFile(t, ws, time.Minute)
	saveReporting(t, ws, b, "cx", used, nil)
	saveReporting(t, ws, b, "cf", folded, func(n *tree.Node) { n.Status = tree.StatusFolded })

	openModel(t, ws, a, realDir(t))

	for name, want := range map[string]bool{used: true, folded: false, orphan: false, young: true} {
		if got := reportLeft(ws, name); got != want {
			t.Errorf("%s left %v, want %v", name, got, want)
		}
	}
}

func TestNoReportFileIsRemovedWhileAProjectsRecordsCantBeRead(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	a, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	b, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	orphan := reportFile(t, ws, 3*time.Hour)
	if err := os.MkdirAll(filepath.Dir(ws.SessionPath(b.ID)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.SessionPath(b.ID), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	openModel(t, ws, a, realDir(t))

	if !reportLeft(ws, orphan) {
		t.Error("a report file was removed while another project's records could not be read")
	}
}

func TestARecordWhoseReportIsGoneIsSettledAtTheStart(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	a, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	kept := reportFile(t, ws, time.Minute)
	saveReporting(t, ws, a, "cx", "0123456789abcdef0123456789abcdef", func(n *tree.Node) { n.ResumeID, n.ResumeReported = "t-1", true })
	saveReporting(t, ws, a, "cy", kept, func(n *tree.Node) { n.ResumeID, n.ResumeReported = "t-2", true })

	openModel(t, ws, a, realDir(t))

	loaded, err := tree.Load(ws.SessionPath(a.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range loaded.Nodes {
		switch n.Title {
		case "cx":
			if n.ReportAs != "" || n.ResumeReported || n.ResumeID != "t-1" {
				t.Errorf("a record whose report is gone: %q %v %q", n.ReportAs, n.ResumeReported, n.ResumeID)
			}
		case "cy":
			if n.ReportAs != kept || !n.ResumeReported {
				t.Errorf("a record whose report is there: %q %v", n.ReportAs, n.ResumeReported)
			}
		}
	}
}
