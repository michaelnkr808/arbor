package agentsview

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
)

func stoppedWorkers(t *testing.T, after string) []crew.Worker {
	t.Helper()
	home := t.TempDir()
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const sid = "11111111-2222-3333-4444-555555555555"
	dir := filepath.Join(home, ".claude", "projects", crew.Slug(cwd), sid, "subagents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"agent-a689a0f6479c7c9f1.meta.json", "agent-a689a0f6479c7c9f1.jsonl"} {
		data, err := os.ReadFile(filepath.Join("..", "crew", "testdata", "stopped", name))
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Ext(name) == ".jsonl" {
			data = append(data, after...)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lead := crew.NewReader(home).Lead(sid, cwd)
	if lead.Err != nil || len(lead.Workers) != 1 {
		t.Fatalf("lead = %+v", lead)
	}
	return lead.Workers
}

func liveWorkersRow(t *testing.T, s *State) int {
	t.Helper()
	for _, r := range s.RestartRows() {
		if r.ListID == "L1" {
			return r.LiveWorkers
		}
	}
	t.Fatal("the lead is not in the restart rows")
	return 0
}

func TestALeadWhoseOnlyWorkerWasStoppedCanClose(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle, stoppedWorkers(t, "")...)
	if got := liveWorkersRow(t, s); got != 0 {
		t.Errorf("RestartRow.LiveWorkers = %d for a lead whose only worker was stopped, want 0", got)
	}
	if why := s.deleteRefusal(findRow(t, s, "claude:L1")); why != "" {
		t.Errorf("d refused a lead whose only worker was stopped: %q", why)
	}
	if got := findRow(t, s, "workers:claude:L1").Name; got != MarkFolded+" 1 worker · all finished" {
		t.Errorf("workers line = %q", got)
	}
	if got := workerWords(s.agents.Crews["L1"].Workers[0]); got != "stopped" {
		t.Errorf("worker state = %q, want stopped", got)
	}
}

func TestALeadWhoseStoppedWorkerWasResumedStillWaits(t *testing.T) {
	s, _, alpha, _ := newState(t)
	resumed := "{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"tool_use\",\"id\":\"t9\",\"name\":\"Bash\",\"input\":{}}]}}\n"
	withCrew(s, alpha, "L1", claudecode.StateIdle, stoppedWorkers(t, resumed)...)
	if got := liveWorkersRow(t, s); got != 1 {
		t.Errorf("RestartRow.LiveWorkers = %d for a lead whose stopped worker was resumed, want 1", got)
	}
}
