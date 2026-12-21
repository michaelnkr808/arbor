package agentops

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const (
	titleThreadA = "0199a2b3-c4d5-7e6f-8a9b-00000000001a"
	subThreadA   = "0199a2b3-c4d5-7e6f-8a9b-00000000002a"
	titleThreadB = "0199a2b3-c4d5-7e6f-8a9b-00000000001b"
)

// subAgentThread writes Codex's file of a sub-agent thread id that the
// conversation parent spawned in dir.
func subAgentThread(t *testing.T, home, id, parent, dir string) {
	t.Helper()
	at := sessionBegan.Add(90 * time.Second)
	day := filepath.Join(home, "sessions", at.Format("2006"), at.Format("01"), at.Format("02"))
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"session_meta","payload":{"id":"` + id + `","parent_thread_id":"` + parent + `","cwd":"` + dir + `","originator":"codex-tui","source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + parent + `","depth":1}}},"timestamp":"` + at.Format(time.RFC3339Nano) + `"}}` + "\n"
	if err := os.WriteFile(filepath.Join(day, "rollout-"+at.Format("2006-01-02T15-04-05")+"-"+id+".jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCodexsOwnThreadsNeverTakeTheAgentsConversation(t *testing.T) {
	home := codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	a := r.parent
	row := folderCodex(t, r, a, "par", "%3", 300)
	reportingStart(t, r, a)
	codexThread(t, home, reportedA, r.repo, time.Minute)
	turnDone(t, r, a, reportedA)
	turnDone(t, r, a, titleThreadA)
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 1)
	if a.ResumeID != reportedA || !a.ResumeReported {
		t.Fatalf("after the title thread reported: %q %v", a.ResumeID, a.ResumeReported)
	}
	subAgentThread(t, home, subThreadA, reportedA, r.repo)
	turnDone(t, r, a, subThreadA)
	syncTimes(r.st, 1)
	if a.ResumeID != reportedA {
		t.Fatalf("after a sub-agent reported: %q", a.ResumeID)
	}
	if id, why := r.st.conversationNow(a); id != reportedA || why != "" {
		t.Errorf("at a use: %q %q", id, why)
	}
	r.h.restartRows = []RestartRow{row}
	if run := r.st.planRestart(r.h.restartRows); len(run.Items) != 1 || len(run.Skipped) != 0 {
		t.Errorf(":restart: %v %v", run.Items, run.Skipped)
	}

	codexThread(t, home, reportedB, r.repo, 3*time.Minute)
	turnDone(t, r, a, reportedB)
	turnDone(t, r, a, titleThreadB)
	syncTimes(r.st, 1)
	if a.ResumeID != reportedB {
		t.Fatalf("after /new: %q", a.ResumeID)
	}
	r.h.cursor = a.ID
	drain(t, r.st, r.st.PauseOrResume())
	r.press(t, "y")
	if !a.Paused || a.ResumeID != reportedB {
		t.Fatalf("paused %v in %q: %q", a.Paused, a.ResumeID, r.h.notice)
	}
	drain(t, r.st, r.st.PauseOrResume())
	if n := len(r.h.resumes); n != 1 || r.h.resumes[0].ID != reportedB {
		t.Errorf("resumed %+v", r.h.resumes)
	}
}

func TestAReportOfOnlyCodexsOwnThreadsIsNotTheAgentsConversation(t *testing.T) {
	home := codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	a := r.parent
	folderCodex(t, r, a, "par", "%3", 300)
	reportingStart(t, r, a)
	subAgentThread(t, home, subThreadA, reportedA, r.repo)
	turnDone(t, r, a, titleThreadA)
	turnDone(t, r, a, subThreadA)
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 1)
	if a.ResumeID != "" || a.ResumeReported {
		t.Fatalf("learned %q from Codex's own threads", a.ResumeID)
	}
	r.h.cursor = a.ID
	drain(t, r.st, r.st.PauseOrResume())
	if r.st.AgentFoldOpen() || a.Paused || len(r.h.stopCalls) != 0 {
		t.Errorf("w on an agent whose conversation Arbor doesn't know: open %v paused %v (%q)", r.st.AgentFoldOpen(), a.Paused, r.h.notice)
	}
}

func TestABurstOfCodexsOwnThreadsAfterNewKeepsTheNewConversation(t *testing.T) {
	home := codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	a := r.parent
	folderCodex(t, r, a, "par", "%3", 300)
	reportingStart(t, r, a)
	codexThread(t, home, reportedA, r.repo, time.Minute)
	turnDone(t, r, a, reportedA)
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 1)
	if a.ResumeID != reportedA {
		t.Fatalf("before /new: %q", a.ResumeID)
	}
	codexThread(t, home, reportedB, r.repo, 3*time.Minute)
	turnDone(t, r, a, reportedB)
	for i := range 12 {
		id := fmt.Sprintf("0199a2b3-c4d5-7e6f-8a9b-%012x", 0x300+i)
		if i > 0 {
			subAgentThread(t, home, id, reportedB, r.repo)
		}
		turnDone(t, r, a, id)
	}
	syncTimes(r.st, 1)
	if a.ResumeID != reportedB {
		t.Fatalf("after /new and a burst of 12 of Codex's own threads: %q, want %q", a.ResumeID, reportedB)
	}
	if id, why := r.st.conversationNow(a); id != reportedB || why != "" {
		t.Errorf("at a use: %q %q", id, why)
	}
}
