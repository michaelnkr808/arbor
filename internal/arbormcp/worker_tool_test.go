package arbormcp

import (
	"strings"
	"testing"
)

func workerEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.cfg.Backend.RequestWorker = func(w WorkerAsk) (string, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.asked = append(e.asked, strings.Join([]string{w.Name, w.Task, w.Program, w.Model, w.Effort, w.Identity}, "|"))
		return "Asked for a worker.", nil
	}
	return e
}

func TestAWorkerRequestPassesEveryFieldOn(t *testing.T) {
	e := workerEnv(t)
	c := e.start()
	args := map[string]any{"name": " fix ", "task": "make the test pass", "program": "muse", "model": "m1", "effort": "high", "identity": "Literature"}
	if text, isErr := c.tool("arbor_request_worker", args); isErr || text != "Asked for a worker." {
		t.Fatalf("request: %q", text)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.asked) != 1 || e.asked[0] != "fix|make the test pass|muse|m1|high|Literature" {
		t.Errorf("asked %v", e.asked)
	}
}

func TestAWorkerIsAskedForOnlyByTheLeadOrASpecialist(t *testing.T) {
	e := workerEnv(t)
	c := e.start()
	e.set(func() { e.me = "helper" })
	if text, isErr := c.tool("arbor_request_worker", map[string]any{"name": "w1", "task": "x", "program": "codex"}); !isErr || !strings.Contains(text, "only they can ask for a worker") {
		t.Errorf("a plain agent: %q", text)
	}
	if err := e.ws.AddSpecialist(e.web.ID, "helper"); err != nil {
		t.Fatal(err)
	}
	if text, isErr := c.tool("arbor_request_worker", map[string]any{"name": "w1", "task": "x", "program": "codex"}); isErr || text != "Asked for a worker." {
		t.Errorf("a specialist: %q", text)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.asked) != 1 {
		t.Errorf("asked %v", e.asked)
	}
}

func TestAWorkerRequestNeedsANameATaskAndTheProvenPane(t *testing.T) {
	e := workerEnv(t)
	c := e.start()
	if text, isErr := c.tool("arbor_request_worker", map[string]any{"name": "w1", "task": " "}); !isErr || !strings.Contains(text, "name and task are needed") {
		t.Errorf("no task: %q", text)
	}
	e.set(func() { e.prover = "cx" })
	if text, isErr := c.tool("arbor_request_worker", map[string]any{"name": "w1", "task": "x"}); !isErr || !strings.Contains(text, "comes from cx's pane") {
		t.Errorf("another pane: %q", text)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.asked) != 0 {
		t.Errorf("asked %v", e.asked)
	}
}

func TestAWorkerRequestIsNotAvailableWithoutItsBackend(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	if text, isErr := c.tool("arbor_request_worker", map[string]any{"name": "w1", "task": "x"}); !isErr || !strings.Contains(text, "not available") {
		t.Errorf("request: %q", text)
	}
}
