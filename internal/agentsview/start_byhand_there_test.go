package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestARestartOfAHandStartedAgentWhoseRowIsStillThereHasOneRow(t *testing.T) {
	r := newCutStart(t, programs.ByRuntime(""))
	n := r.stopped(t, "keen")
	n.Paused, n.Outside, n.Process.ClaudePID, n.Process.ClaudeStart = false, true, goneProcess(t), "Fri Nov 13 04:21:51 2026"
	record, err := tracking.StopRecord(n)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.again("keen"); err != nil {
		t.Fatal(err)
	}
	gone := goneProcess(t)
	starts, err := r.h.ws.StartNotes()
	if err != nil || len(starts) != 1 {
		t.Fatalf("notes %v, %v", starts, err)
	}
	for _, s := range starts {
		if s.Node != n.ID {
			t.Fatalf("the start's note names record %q, want %q", s.Node, n.ID)
		}
		s.Writer, s.WriterStart = gone, "then"
		if err := r.h.ws.PutStartNote(s); err != nil {
			t.Fatal(err)
		}
	}
	stop := workspace.StopNote{Token: "stop1", Project: r.alpha.ID, Node: n.ID, PID: n.Process.ClaudePID, Start: n.Process.ClaudeStart, For: "restart",
		Session: "keen", Flags: "--verbose", OwnerName: "Kit", Record: record, Writer: gone, WriterStart: "then", At: time.Now()}
	if err := r.h.ws.PutStopNote(stop); err != nil {
		t.Fatal(err)
	}
	r.open()
	r.heal(t)
	var all []*tree.Node
	for _, a := range r.h.tree.State().Nodes {
		if a.Type == tree.NodeAgent && a.ResumeID == r.conv() {
			all = append(all, a)
		}
	}
	if len(all) != 1 {
		t.Fatalf("%d records, notice %q", len(all), r.h.notice)
	}
	if a := all[0]; a.Paused || a.Outside || !a.Kept || a.Process.TmuxSession != "keen" || a.Process.TmuxPID <= 1 || a.AgentFlags != "--verbose" || a.AgentName != "Kit" {
		t.Errorf("record %+v, notice %q", a, r.h.notice)
	}
	if left := r.notes(t); left != 0 {
		t.Errorf("%d notes are left", left)
	}
}
