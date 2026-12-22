package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func askWorker(t *testing.T, e *reqEnv, pane string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := runWorker(append([]string{"request"}, args...), &out, &errOut, e.ops(pane))
	return code, out.String(), errOut.String()
}

func TestArborWorkerRequestOnEveryProgram(t *testing.T) {
	for _, program := range workspace.RoleBackends() {
		t.Run(program, func(t *testing.T) {
			e := newReqEnv(t)
			code, out, errOut := askWorker(t, e, "%1", "--program", program, "--name", "w1", "--task", "fix the flaky test")
			if code != 0 {
				t.Fatalf("exit %d: %s", code, errOut)
			}
			k := programs.ByID(program)
			if !strings.Contains(out, "Asked for a worker named w1 in web, on "+k.Name+", in a worktree of its own") {
				t.Errorf("output:\n%s", out)
			}
			if k.IsOpenCode() != strings.Contains(out, "An OpenCode worker always waits for the owner's yes") {
				t.Errorf("the OpenCode line:\n%s", out)
			}
			if !k.IsOpenCode() && !strings.Contains(out, "Nothing starts until the owner approves it") {
				t.Errorf("with the setting off it waits for the owner:\n%s", out)
			}
			if (k.IsGrok() || k.IsAntigravity()) != strings.Contains(out, "gets no arbor MCP tools") {
				t.Errorf("the MCP line:\n%s", out)
			}
			if workspace.MailProgram(k.Program) == strings.Contains(out, "arbor send can't reach") {
				t.Errorf("the messages line:\n%s", out)
			}
			reqs, _, _ := e.ws.ListRequests()
			if len(reqs) != 1 || reqs[0].Kind != workspace.RequestWorker || reqs[0].Program != program || reqs[0].Lead != "boss" {
				t.Errorf("requests %+v", reqs)
			}
		})
	}
}

func provenWorkerOps(e *reqEnv, p *mcpProof, pane string, self int) requestOps {
	ops := p.ops(e, pane)
	deps := p.deps()
	deps.Self = self
	ops.Prove = func() (string, error) { return mcpProve(context.Background(), ops, e.ws, deps) }
	return ops
}

func askWorkerWith(t *testing.T, ops requestOps, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := runWorker(append([]string{"request"}, args...), &out, &errOut, ops)
	return code, out.String(), errOut.String()
}

func workersOn(t *testing.T, e *reqEnv) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.home, "settings.json"), []byte(`{"leads_start_workers": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func onlyRequest(t *testing.T, e *reqEnv) workspace.Request {
	t.Helper()
	list, _, err := e.ws.ListRequests()
	if err != nil || len(list) != 1 {
		t.Fatalf("requests %v, %v", list, err)
	}
	return list[0]
}

func TestASpoofedPaneNeverStartsAWorkerByItself(t *testing.T) {
	e, p := provenEnv(t)
	workersOn(t, e)
	p.parents[7000] = 400
	code, out, errOut := askWorkerWith(t, provenWorkerOps(e, p, "%1", 7000), "--program", workspace.BackendGrok, "--name", "w1", "--task", "x")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if strings.Contains(out, "as soon as") || !strings.Contains(out, "could not prove this request came from boss's own pane") {
		t.Errorf("a spoofed pane was told its worker starts alone:\n%s", out)
	}
	r := onlyRequest(t, e)
	if r.Proven || workspace.WorkerAutoStarts(true, r) {
		t.Errorf("a spoofed pane's request counts as proven: %+v", r)
	}
	if title := inboxview.RequestTitle(r); !strings.Contains(title, "(unproven)") {
		t.Errorf("the inbox line does not say unproven: %q", title)
	}
}

func TestARealChildOfThePaneStartsAWorkerUnderTheSetting(t *testing.T) {
	for _, program := range []string{workspace.BackendGrok, workspace.BackendAntigravity} {
		t.Run(program, func(t *testing.T) {
			e, p := provenEnv(t)
			workersOn(t, e)
			code, out, errOut := askWorkerWith(t, provenWorkerOps(e, p, "%1", 9000), "--program", program, "--name", "w1", "--task", "x")
			if code != 0 {
				t.Fatalf("exit %d: %s", code, errOut)
			}
			if !strings.Contains(out, "Arbor starts it as soon as its window reads the request") || strings.Contains(out, "could not prove") {
				t.Errorf("a real child of the pane was not told it starts alone:\n%s", out)
			}
			r := onlyRequest(t, e)
			if !r.Proven || !workspace.WorkerAutoStarts(true, r) {
				t.Errorf("a real child's request is not proven: %+v", r)
			}
			if title := inboxview.RequestTitle(r); strings.Contains(title, "unproven") {
				t.Errorf("a proven request is called unproven: %q", title)
			}
		})
	}
}

func TestAWorkerRequestWithNoWayToProveWaitsForTheOwner(t *testing.T) {
	e := newReqEnv(t)
	workersOn(t, e)
	_, out, _ := askWorker(t, e, "%1", "--program", workspace.BackendCodex, "--name", "w1", "--task", "x")
	if strings.Contains(out, "as soon as") || !strings.Contains(out, "Nothing starts until the owner approves it") {
		t.Errorf("an unproven request was told it starts alone:\n%s", out)
	}
}

func TestArborWorkerRequestSaysItStartsAtOnceWhenTheSettingIsOn(t *testing.T) {
	e, p := provenEnv(t)
	workersOn(t, e)
	_, out, _ := askWorkerWith(t, provenWorkerOps(e, p, "%1", 9000), "--program", workspace.BackendCodex, "--name", "w1", "--task", "x")
	if !strings.Contains(out, "Arbor starts it as soon as its window reads the request") {
		t.Errorf("codex with the setting on:\n%s", out)
	}
	_, out, _ = askWorkerWith(t, provenWorkerOps(e, p, "%1", 9000), "--program", workspace.BackendOpenCode, "--name", "w2", "--task", "x")
	if !strings.Contains(out, "An OpenCode worker always waits for the owner's yes") || strings.Contains(out, "as soon as") {
		t.Errorf("opencode with the setting on:\n%s", out)
	}
}

func TestArborWorkerRequestRefusals(t *testing.T) {
	e := newReqEnv(t)
	if code, _, errOut := askWorker(t, e, "%2", "--program", "codex", "--name", "w1", "--task", "x"); code != 1 || !strings.Contains(errOut, "someone is not a project's lead or specialist") {
		t.Errorf("a plain agent: %d %q", code, errOut)
	}
	if code, _, errOut := askWorker(t, e, "%1", "--program", "codex", "--model", "opus", "--name", "w1", "--task", "x"); code != 1 || !strings.Contains(errOut, "model opus on Codex") {
		t.Errorf("a model of another family: %d %q", code, errOut)
	}
	if code, _, errOut := askWorker(t, e, "%1", "--program", "codex", "--name", "someone", "--task", "x"); code != 1 || !strings.Contains(errOut, "taken") {
		t.Errorf("a taken name: %d %q", code, errOut)
	}
	if code, _, _ := askWorker(t, e, "%1", "--program", "codex", "--name", "w1"); code != 2 {
		t.Errorf("no task: %d", code)
	}
	if code, _, errOut := askWorker(t, e, "%1", "--name", "w1", "--task", "x"); code != 1 || !strings.Contains(errOut, "--program") {
		t.Errorf("no program: %d %q", code, errOut)
	}
}
