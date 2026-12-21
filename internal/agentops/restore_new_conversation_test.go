package agentops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
)

func restoreStopped(t *testing.T, r *foldRig) {
	t.Helper()
	restoreStoppedAs(t, r, true)
}

func restoreStoppedAs(t *testing.T, r *foldRig, fresh bool) {
	t.Helper()
	r.child.StoppedByRestart = true
	r.h.restoreRes = &RestoreResult{Pane: tracking.Pane{Session: r.child.Process.TmuxSession, ID: "%88", First: tracking.Proc{PID: 8888}}, Fresh: fresh}
	drain(t, r.st, r.st.restoreOne(r.child))
}

func paneStarted(r *foldRig) {
	r.child.Process.PaneStart = sessionBegan.Format(tracking.PSTimeLayout)
}

func checkStaysStopped(t *testing.T, r *foldRig, says string) {
	t.Helper()
	if len(r.h.restores) != 0 || !r.h.tree.Get(r.child.ID).StoppedByRestart {
		t.Fatalf("restores %+v notice %q", r.h.restores, r.h.notice)
	}
	if strings.Contains(r.h.notice, "first turn") || !strings.Contains(r.h.notice, says) {
		t.Errorf("notice %q", r.h.notice)
	}
}

func checkResumed(t *testing.T, r *foldRig, id string) {
	t.Helper()
	if len(r.h.restores) != 1 || r.h.restores[0].ID != id || r.h.restores[0].NoConversation {
		t.Fatalf("restores %+v notice %q", r.h.restores, r.h.notice)
	}
	if n := r.h.tree.Get(r.child.ID); n.StoppedByRestart || n.ResumeID != id {
		t.Errorf("record after the restore %+v, notice %q", n, r.h.notice)
	}
}

func checkStartedNew(t *testing.T, r *foldRig) {
	t.Helper()
	if len(r.h.restores) != 1 {
		t.Fatalf("restores %+v, notice %q", r.h.restores, r.h.notice)
	}
	if spec := r.h.restores[0]; spec.ID != "" || spec.Dir == "" || spec.Name != r.child.Process.TmuxSession {
		t.Errorf("spec %+v", spec)
	}
	n := r.h.tree.Get(r.child.ID)
	if n.StoppedByRestart || n.ResumeID != "" {
		t.Errorf("record after the restore %+v", n)
	}
	if strings.Contains(r.h.notice, "finished its first turn") || !strings.Contains(r.h.notice, "as a new conversation") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestACodexAgentARestartStoppedBeforeItsFirstTurnComesBackAsANewConversation(t *testing.T) {
	codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	paneStarted(r)
	r.child.ReportAs = "report-of-add-b"
	restoreStopped(t, r)
	checkStartedNew(t, r)
	if c := r.h.restores[0]; c.Runtime != "codex" {
		t.Errorf("runtime %q", c.Runtime)
	}
}

func TestAMuseAgentWithNoKnownSessionComesBackAsANewConversation(t *testing.T) {
	museHome(t)
	r := newFoldRig(t, true)
	museChild(r)
	paneStarted(r)
	restoreStopped(t, r)
	checkStartedNew(t, r)
}

func TestACodexAgentWithAConversationArborCantFindStillStaysStopped(t *testing.T) {
	codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	r.child.ResumeID = "t-gone"
	restoreStopped(t, r)
	if len(r.h.restores) != 0 || !r.h.tree.Get(r.child.ID).StoppedByRestart {
		t.Errorf("restores %+v notice %q", r.h.restores, r.h.notice)
	}
}

func TestAfterARebootACodexAgentWithTwoConversationsInItsWorktreeStaysStopped(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	paneStarted(r)
	codexThread(t, home, "t-one", r.cwt, time.Minute)
	codexThread(t, home, "t-two", r.cwt, 2*time.Minute)
	restoreStopped(t, r)
	checkStaysStopped(t, r, "more than one Codex conversation")
}

func TestAfterARebootACodexAgentThatWorkedWhileNoArborWasOpenResumesItsConversation(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	paneStarted(r)
	codexThread(t, home, "t-own", r.cwt, time.Minute)
	restoreStoppedAs(t, r, false)
	checkResumed(t, r, "t-own")
	if n := r.h.tree.Get(r.child.ID); n.ResumeSince == "" {
		t.Errorf("no since kept: %+v", n)
	}
}

func TestAReportingCodexAgentRebootedInItsFirstTurnResumesItsPartialConversation(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	paneStarted(r)
	r.child.ReportAs = "report-of-add-b"
	codexThread(t, home, "t-partial", r.cwt, time.Minute)
	restoreStoppedAs(t, r, false)
	checkResumed(t, r, "t-partial")
}

func TestAConversationThatBeganBeforeTheAgentOrThatCloseEndedDoesNotKeepItStopped(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	paneStarted(r)
	r.child.PrevResumeIDs = []string{"t-closed"}
	codexThread(t, home, "t-older", r.cwt, -time.Hour)
	codexThread(t, home, "t-closed", r.cwt, time.Minute)
	restoreStopped(t, r)
	checkStartedNew(t, r)
}

func TestACodexAgentWhoseStartArborNeverRecordedStaysStoppedWithoutAskingToWait(t *testing.T) {
	codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	r.child.ReportAs = "report-of-add-b"
	restoreStopped(t, r)
	checkStaysStopped(t, r, "doesn't say when it started")
}

func TestAfterARebootAMuseAgentWithOneSessionInItsWorktreeResumesIt(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	museChild(r)
	paneStarted(r)
	id := "0b7e3d4a-1c2d-4e5f-8a9b-0c1d2e3f4a5b"
	museRan(t, data, r.cwt, id, 0, time.Minute)
	restoreStoppedAs(t, r, false)
	checkResumed(t, r, id)
}

func TestAfterARebootAMuseAgentWithTwoSessionsInItsWorktreeStaysStopped(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	museChild(r)
	paneStarted(r)
	museRan(t, data, r.cwt, "0b7e3d4a-1c2d-4e5f-8a9b-0c1d2e3f4a5b", 0, time.Minute)
	museRan(t, data, r.cwt, "1b7e3d4a-1c2d-4e5f-8a9b-0c1d2e3f4a5b", 0, 2*time.Minute)
	restoreStopped(t, r)
	checkStaysStopped(t, r, "more than one Muse Code conversation")
}

func unreadable(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

func TestACodexAgentWhoseSessionsArborCantReadStaysStopped(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	paneStarted(r)
	r.child.ReportAs = "report-of-add-b"
	unreadable(t, filepath.Join(home, "sessions", "2026"))
	restoreStopped(t, r)
	checkStaysStopped(t, r, "Arbor couldn't read Codex's sessions for this agent: ")
}

func TestAMuseAgentWhoseSessionsArborCantReadStaysStopped(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	museChild(r)
	paneStarted(r)
	unreadable(t, filepath.Join(data, "sessions", "2026"))
	restoreStopped(t, r)
	checkStaysStopped(t, r, "Arbor couldn't read Muse Code's sessions for this agent: ")
}

func TestARestoreOfAConversationFoundOnDiskTakesTheRecordsClaim(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	paneStarted(r)
	codexThread(t, home, "t-new", r.cwt, time.Minute)
	r.h.claimedElsewhere = map[string]bool{tracking.StartClaimKey(r.child, r.h.Project().ID): true}
	restoreStoppedAs(t, r, false)
	if len(r.h.restores) != 0 || !strings.Contains(r.h.notice, "Restored in the other Arbor window") {
		t.Errorf("restores %+v notice %q", r.h.restores, r.h.notice)
	}
}

func TestAConversationFoundOnDiskCarriesItsSinceAndTheClosedOnesToTheStart(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	paneStarted(r)
	r.child.PrevResumeIDs = []string{"t-closed"}
	codexThread(t, home, "t-closed", r.cwt, time.Minute)
	codexThread(t, home, "t-own", r.cwt, 2*time.Minute)
	restoreStoppedAs(t, r, false)
	checkResumed(t, r, "t-own")
	if spec := r.h.restores[0]; !spec.FoundSince.Equal(sessionBegan) || len(spec.Ended) != 1 || spec.Ended[0] != "t-closed" {
		t.Errorf("spec %+v", spec)
	}
}

func TestACodexFileWithNoStartTimeCountsAsBegun(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	paneStarted(r)
	day := filepath.Join(home, "sessions", "2026", "12", "01")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"session_meta","payload":{"id":"t-cut","cwd":"` + r.cwt + `","originator":"codex-tui","source":"cli"}}` + "\n"
	if err := os.WriteFile(filepath.Join(day, "rollout-2026-12-01T10-01-00-t-cut.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	r.child.ReportAs = "report-of-add-b"
	restoreStoppedAs(t, r, false)
	if len(r.h.restores) == 1 && r.h.restores[0].NoConversation {
		t.Errorf("started fresh beside a conversation with no start time: %+v", r.h.restores)
	}
}

func TestAMuseSessionLastWrittenBeforeTheAgentStartedIsNotItsOwn(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	museChild(r)
	paneStarted(r)
	sdir := museRan(t, data, r.cwt, "0b7e3d4a-1c2d-4e5f-8a9b-0c1d2e3f4a5b", 0, -time.Hour)
	old := sessionBegan.Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(sdir, "session.jsonl"), old, old); err != nil {
		t.Fatal(err)
	}
	restoreStopped(t, r)
	checkStartedNew(t, r)
}
