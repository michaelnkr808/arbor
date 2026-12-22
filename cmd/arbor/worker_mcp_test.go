package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/arbormcp"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestTheMCPWorkerToolFilesTheSameRequestAsTheCommand(t *testing.T) {
	e := newReqEnv(t)
	ask := mcpServeConfig(e.ops("%1"), mcpServeDeps{}).Backend.RequestWorker
	out, err := ask(arbormcp.WorkerAsk{Name: "w1", Task: "fix the flaky test", Program: workspace.BackendCodex, Effort: "high"})
	if err != nil || !strings.Contains(out, "Asked for a worker named w1") || !strings.Contains(out, "Nothing starts until the owner approves it") {
		t.Fatalf("out %q err %v", out, err)
	}
	reqs, _, _ := e.ws.ListRequests()
	if len(reqs) != 1 || reqs[0].Kind != workspace.RequestWorker || reqs[0].Program != workspace.BackendCodex || reqs[0].Effort != "high" || reqs[0].Task != "fix the flaky test" {
		t.Errorf("requests %+v", reqs)
	}
	if _, err := ask(arbormcp.WorkerAsk{Name: "w2", Task: "x", Program: workspace.BackendCodex, Model: "opus"}); err == nil || !strings.Contains(err.Error(), "model opus on Codex") {
		t.Errorf("a model of another family: %v", err)
	}
}

func TestTheMCPWorkerToolFollowsTheSettingButOpenCodeAlwaysWaits(t *testing.T) {
	e := newReqEnv(t)
	if err := os.WriteFile(filepath.Join(e.home, "settings.json"), []byte(`{"leads_start_workers": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ask := mcpServeConfig(e.ops("%1"), mcpServeDeps{}).Backend.RequestWorker
	if out, err := ask(arbormcp.WorkerAsk{Name: "w1", Task: "x", Program: workspace.BackendGrok}); err != nil || !strings.Contains(out, "as soon as its window reads the request") {
		t.Errorf("grok: %q %v", out, err)
	}
	if out, err := ask(arbormcp.WorkerAsk{Name: "w2", Task: "x", Program: workspace.BackendOpenCode}); err != nil || !strings.Contains(out, "An OpenCode worker always waits for the owner's yes") {
		t.Errorf("opencode: %q %v", out, err)
	}
}
