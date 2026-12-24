package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/arbormcp"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func saveInOnlyProject(t *testing.T, home string, agents ...string) workspace.Project {
	t.Helper()
	ws := workspace.Open(home)
	list, err := ws.ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if !p.IsPersonal() {
			(&reqEnv{t: t, home: home, ws: ws, project: p}).saveAgents(t, p.ID, agents...)
			return p
		}
	}
	t.Fatal("no project")
	return workspace.Project{}
}

func TestReportWorksWithoutClaude(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	var out, errOut bytes.Buffer
	if code := runReport([]string{"--once"}, home, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	var snap machines.Snapshot
	if err := json.Unmarshal(out.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range snap.Rows {
		found = found || r.ID == "codex:cx" && r.Pane == "%1"
	}
	if !found {
		t.Errorf("the Codex agent is not reported: %s", out.String())
	}
	if !strings.Contains(errOut.String(), claudeGoneText) {
		t.Errorf("nothing says Claude Code is missing: %q", errOut.String())
	}
}

func TestActFindsAnotherProgramsAgentWithoutClaude(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	ops, err := openActOps(home)
	if err != nil {
		t.Fatal(err)
	}
	defer ops.Release()
	agents, err := ops.Agents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range agents {
		found = found || a.Row.ID == "codex:cx" && a.Why == "" && a.Target.PaneID == "%1" && a.Program == "codex"
	}
	if !found {
		t.Errorf("the Codex agent can't be acted on: %+v", agents)
	}
	if got := doAct(context.Background(), ops, machines.ActRequest{Act: machines.ActReply, Pane: "%8", ID: "claude:x", Text: "hi"}); got.Done || !strings.Contains(got.Said, claudeGoneText) {
		t.Errorf("a Claude Code agent: %+v", got)
	}
}

func TestMCPListsAndWaitsWithoutClaude(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	p := saveInOnlyProject(t, home, agentRecord("cx", tree.RuntimeCodex, ""), agentRecord("cl", tree.RuntimeClaude, ""), agentRecord("oc", "opencode", ""))
	if err := workspace.Open(home).SetProjectLead(p.ID, "oc"); err != nil {
		t.Fatal(err)
	}
	e := &reqEnv{t: t, home: home, ws: workspace.Open(home), project: p, paneOf: map[string]string{"%3": "oc"}, sessions: map[string]bool{"oc": true}}
	deps := mcpServeDeps{Unseen: programUnseen, Agents: func(ctx context.Context) ([]arbormcp.Agent, error) {
		list, err := mcpListAgents(ctx, home)
		return mcpAgents(list), err
	}}
	got := mcpServeAnswered(t, e.ops("%3"), deps,
		mcpToolCall("who", "arbor_whoami", map[string]any{}),
		mcpToolCall("agents", "arbor_agents", map[string]any{}),
		mcpToolCall("cx", "arbor_wait", map[string]any{"name": "cx", "timeout_seconds": 1}),
		mcpToolCall("cl", "arbor_wait", map[string]any{"name": "cl", "timeout_seconds": 1}),
		mcpToolCall("brief", "arbor_brief", map[string]any{}),
		mcpToolCall("team", "arbor_team", map[string]any{}),
		mcpToolCall("requests", "arbor_request_status", map[string]any{}),
	)
	for id, want := range map[string]string{
		"who": "running OpenCode", "agents": "cx, codex: idle", "cx": "cx is idle.",
		"cl": "Arbor can't tell whether cl is running: " + claudeGoneText, "brief": "", "team": "", "requests": "",
	} {
		text, isErr := mcpText(t, got[id])
		if isErr || !strings.Contains(text, want) {
			t.Errorf("%s: error %v, %q, want %q", id, isErr, text, want)
		}
	}
	if text, _ := mcpText(t, got["agents"]); !strings.Contains(text, "cl, claude: not known ("+claudeGoneText+")") {
		t.Errorf("agents: %q", text)
	}
}

type answerCount struct {
	bytes.Buffer
	left int
	done func()
}

func (a *answerCount) Write(p []byte) (int, error) {
	n, err := a.Buffer.Write(p)
	if a.left -= bytes.Count(p, []byte("\n")); a.left == 0 {
		a.done()
	}
	return n, err
}

func mcpServeAnswered(t *testing.T, ops requestOps, deps mcpServeDeps, calls ...string) map[string]map[string]any {
	t.Helper()
	in, feed := io.Pipe()
	out := &answerCount{left: len(calls), done: func() { feed.Close() }}
	go func() {
		for _, c := range calls {
			_, _ = io.WriteString(feed, c+"\n")
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := arbormcp.Serve(ctx, in, out, mcpServeConfig(ops, deps)); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		id, _ := m["id"].(string)
		got[id] = m
	}
	return got
}

func TestMCPSendsAndAsksFromACodexLeadWithoutClaude(t *testing.T) {
	bare := t.TempDir()
	t.Setenv("PATH", bare)
	e, p := provenEnv(t)
	if err := e.ws.SetProjectLead(e.project.ID, "cx"); err != nil {
		t.Fatal(err)
	}
	p.parents = map[int]int{9000: 8000, 8000: 503, 503: 400, 400: 1}
	deps := p.deps()
	deps.Unseen = programUnseen
	got := mcpServeRunWith(t, p.ops(e, "%3"), deps,
		mcpToolCall("send", "arbor_send", map[string]any{"to": "boss", "message": "please run the tests"}),
		mcpToolCall("brief", "arbor_brief", map[string]any{"text": "The plan."}),
		mcpToolCall("specialist", "arbor_request_specialist", map[string]any{"identity": "Literature", "why": "we need the related work"}),
		mcpToolCall("worker", "arbor_request_worker", map[string]any{"name": "w1", "task": "fix the test", "program": "codex"}),
		mcpToolCall("identity", "arbor_propose_identity", map[string]any{"name": "Stats", "text": newCraft}),
	)
	for _, id := range []string{"send", "brief", "specialist", "worker", "identity"} {
		if text, isErr := mcpText(t, got[id]); isErr {
			t.Errorf("%s: %q", id, text)
		}
	}
	if n := len(e.requests()); n != 3 {
		t.Errorf("%d requests, want 3", n)
	}
}

func TestWithNoAgentProgramEveryCommandNamesTheOnesItLookedFor(t *testing.T) {
	home := noClaudeRig(t, "", oneCodexTmux)
	var out, errOut bytes.Buffer
	if code := runReport([]string{"--once"}, home, &out, &errOut); code != 1 || out.Len() != 0 {
		t.Errorf("report: exit %d, out %q", code, out.String())
	}
	said := map[string]string{"report": errOut.String()}
	if _, err := openActOps(home); err != nil {
		said["act"] = err.Error()
	}
	if _, err := mcpListAgents(context.Background(), home); err != nil {
		said["mcp"] = err.Error()
	}
	for _, name := range []string{"report", "act", "mcp"} {
		for _, program := range []string{"claude not found on PATH", "Claude Code (claude)", "Codex (codex)", "OpenCode (opencode)", "Grok Build (grok)", "Antigravity (agy)", "Muse Code (muse)"} {
			if !strings.Contains(said[name], program) {
				t.Errorf("%s does not name %q: %q", name, program, said[name])
			}
		}
	}
}

func TestWithoutClaudeAFailingTmuxIsAnError(t *testing.T) {
	home := noClaudeRig(t, "codex", "#!/bin/sh\necho 'tmux: badly wrong' >&2\nexit 1\n")
	var out, errOut bytes.Buffer
	if code := runReport([]string{"--once"}, home, &out, &errOut); code != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "could not ask tmux") {
		t.Errorf("report: exit %d, out %q, err %q", code, out.String(), errOut.String())
	}
	if _, err := mcpListAgents(context.Background(), home); err == nil || !strings.Contains(err.Error(), "could not ask tmux") {
		t.Errorf("mcp: %v", err)
	}
}
