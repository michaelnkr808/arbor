package agentops

import (
	"slices"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAPollMovesTheRecordToTheSessionOnTheScreenSoRBringsItBack(t *testing.T) {
	eachNamed(t, func(t *testing.T, r *foldRig, _ *showingHost, k programs.Kind, own, other string) {
		n := r.child
		e := AgentEntry{Key: k.RowKey("add-b"), Runtime: k.Runtime, ID: "add-b", Name: "add-b", State: "idle", TmuxName: "add-b", Worktree: r.cwt,
			StartedHere: true, StartedPane: "%5", StartedPID: n.Process.TmuxPID, StartedConv: own,
			ShownConv: other, ShownConvFrom: "an earlier session", ShownConvPID: n.Process.TmuxPID}
		polled(r.h, e)
		syncTimes(r.st, 1)
		if n.ResumeID != own {
			t.Fatalf("a poll that began in another session moved the record to %q", n.ResumeID)
		}
		e.ShownConvFrom = own
		polled(r.h, e)
		syncTimes(r.st, 1)
		if n.ResumeID != other || !slices.Equal(n.PrevResumeIDs, []string{own}) {
			t.Fatalf("record %q %v", n.ResumeID, n.PrevResumeIDs)
		}
		e.ShownConvFrom = other
		polled(r.h, e)
		syncTimes(r.st, 2)
		if n.ResumeID != other {
			t.Fatalf("later polls put it back in %q", n.ResumeID)
		}
		r.h.running = map[int]string{}
		n.StoppedByRestart = true
		if it, why := r.st.restoreItemFor(n); why != "" || it.Spec.ID != other {
			t.Errorf("R: %q %q", it.Spec.ID, why)
		}
		n.StoppedByRestart = false
		e.ShownConv, e.ShownConvFrom = own, other
		polled(r.h, e)
		syncTimes(r.st, 1)
		if n.ResumeID != own || !slices.Equal(n.PrevResumeIDs, []string{other}) {
			t.Errorf("back in the first: %q %v", n.ResumeID, n.PrevResumeIDs)
		}
	})
}

func TestACodexReportIsJudgedAgainOnceItsFileIsThere(t *testing.T) {
	codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	folderCodex(t, r, r.parent, "par", "%3", 300)
	reportingStart(t, r, r.parent)
	if err := r.h.ws.SaveTurnReport(r.parent.ReportAs, reportKeys[r.parent.ReportAs], reportedA, time.Now().Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	there := false
	was := codexAgentConversation
	t.Cleanup(func() { codexAgentConversation = was })
	codexAgentConversation = func(reported []codexcli.Reported, dir string) string {
		if there {
			return reportedA
		}
		return ""
	}
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 1)
	there = true
	syncTimes(r.st, 1)
	if r.parent.ResumeID != "" {
		t.Fatal("judged again at once")
	}
	j := r.st.book().reportsJudged[r.parent.ID]
	j.looked = j.looked.Add(-2 * time.Minute)
	r.st.book().reportsJudged[r.parent.ID] = j
	syncTimes(r.st, 1)
	if r.parent.ResumeID != reportedA {
		t.Errorf("learned %q", r.parent.ResumeID)
	}
}
