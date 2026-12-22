package main

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestASpecialistRequestNamesItsProgramAndModel(t *testing.T) {
	e := newReqEnv(t)
	code, out, errs := e.run("%1", "specialist", "request", "--identity", "Literature", "--why", "related work", "--program", "codex", "--model", "gpt-5.5")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	reqs := e.requests()
	if len(reqs) != 1 || reqs[0].Program != workspace.BackendCodex || reqs[0].Model != "gpt-5.5" {
		t.Fatalf("requests %+v", reqs)
	}
	if !strings.Contains(out, "on codex with the model gpt-5.5") {
		t.Errorf("output %q", out)
	}
	snap, err := e.ws.SnapshotRequest(reqs[0].ID)
	if err != nil || !strings.HasPrefix(snap.Facts, "on Codex · model gpt-5.5") {
		t.Errorf("facts %q %v", snap.Facts, err)
	}
}

func TestASpecialistRequestRefusesAProgramOrModelThatCantStart(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--program", "cursor"}, "no program is called"},
		{[]string{"--program", "opencode"}, "OpenCode agents are started by the owner only"},
		{[]string{"--program", "codex", "--model", "two words"}, "not a model name"},
		{[]string{"--program", "grok", "--model", "grok-4"}, "starts on its own model"},
		{[]string{"--program", "codex", "--model", "opus"}, "opus is a Claude Code model, not one Codex starts on"},
	} {
		e := newReqEnv(t)
		args := append([]string{"specialist", "request", "--identity", "Literature", "--why", "related work"}, c.args...)
		code, _, errs := e.run("%1", args...)
		if code == 0 || !strings.Contains(errs, c.want) || len(e.requests()) != 0 {
			t.Errorf("%v: exit %d, %q", c.args, code, errs)
		}
	}
}

func TestMCPServeAsksForASpecialistOnAProgramAndModel(t *testing.T) {
	e, p := provenEnv(t)
	got := mcpServeRunWith(t, p.ops(e, "%1"), p.deps(),
		mcpToolCall("specialist", "arbor_request_specialist", map[string]any{"identity": "Literature", "why": "related work", "program": "codex", "model": "gpt-5.5"}),
	)
	if text, isErr := mcpText(t, got["specialist"]); isErr {
		t.Fatalf("specialist: %q", text)
	}
	reqs := e.requests()
	if len(reqs) != 1 || reqs[0].Program != workspace.BackendCodex || reqs[0].Model != "gpt-5.5" {
		t.Errorf("requests %+v", reqs)
	}
}

func TestMCPServeRefusesAModelOfAnotherProgram(t *testing.T) {
	e, p := provenEnv(t)
	got := mcpServeRunWith(t, p.ops(e, "%1"), p.deps(),
		mcpToolCall("specialist", "arbor_request_specialist", map[string]any{"identity": "Literature", "why": "related work", "program": "codex", "model": "opus"}),
	)
	if text, isErr := mcpText(t, got["specialist"]); !isErr || !strings.Contains(text, "not one Codex starts on") {
		t.Errorf("specialist: %q", text)
	}
	if reqs := e.requests(); len(reqs) != 0 {
		t.Errorf("requests %+v", reqs)
	}
}
