package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/arbormcp"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func eachFailingClaude(t *testing.T, run func(t *testing.T, home, why string)) {
	t.Helper()
	first := claudeFirstTry
	claudeFirstTry = 3 * time.Second
	t.Cleanup(func() { claudeFirstTry = first })
	for name, c := range map[string]struct{ body, why string }{
		"exits with an error": {"echo 'not signed in' >&2; exit 1", "not signed in"},
		"prints nonsense":     {"echo 'Welcome to Claude'", "did not print a JSON list"},
		"hangs":               {"exec sleep 60", "took too long"},
	} {
		t.Run(name, func(t *testing.T) {
			home := noClaudeRig(t, "codex", oneCodexTmux)
			writeScript(t, filepath.Join(strings.Split(os.Getenv("PATH"), ":")[0], "claude"), "#!/bin/sh\n"+c.body+"\n")
			run(t, home, c.why)
		})
	}
}

func checkNoted(t *testing.T, line []byte, why string) {
	t.Helper()
	snap, err := machines.Decode(line)
	if err != nil {
		t.Fatalf("%v: %s", err, line)
	}
	codex := false
	for _, r := range snap.Rows {
		codex = codex || r.ID == "codex:cx" && r.Pane == "%1"
	}
	if !codex {
		t.Errorf("the Codex agent is not reported: %s", line)
	}
	if n := snap.Rows[0]; !n.Header || !n.Dim || n.Heading || n.Pane != "" || !strings.Contains(n.Name, "Claude Code's running agents couldn't be read") || !strings.Contains(n.Name, why) {
		t.Errorf("the first row does not say why Claude Code's agents are missing: %+v", n)
	}
}

func TestReportShowsOtherProgramsAgentsWhenClaudeFails(t *testing.T) {
	eachFailingClaude(t, func(t *testing.T, home, why string) {
		var out, errOut bytes.Buffer
		if code := runReport([]string{"--once"}, home, &out, &errOut); code != 0 {
			t.Fatalf("exit %d: %s", code, errOut.String())
		}
		checkNoted(t, bytes.TrimSpace(out.Bytes()), why)
		if !strings.Contains(errOut.String(), why) {
			t.Errorf("stderr: %q", errOut.String())
		}
		reader := &lineReader{each: func(int) error { return errGone }}
		runReport(nil, home, reader, &errOut)
		checkNoted(t, []byte(strings.TrimSpace(reader.last)), why)
	})
}

func TestTheContinuousReportDropsTheNoteOnceClaudeAnswers(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	claude := filepath.Join(strings.Split(os.Getenv("PATH"), ":")[0], "claude")
	writeScript(t, claude, "#!/bin/sh\nexit 1\n")
	var lines []string
	reader := &lineReader{}
	reader.each = func(n int) error {
		lines = append(lines, reader.last)
		if n == 1 {
			writeScript(t, claude, "#!/bin/sh\necho '[]'\n")
			return nil
		}
		return errGone
	}
	var errOut bytes.Buffer
	runReport(nil, home, reader, &errOut)
	if len(lines) != 2 || !strings.Contains(lines[0], unreadNoteID) || strings.Contains(lines[1], unreadNoteID) || !strings.Contains(lines[1], "codex:cx") {
		t.Errorf("lines %q, err %q", lines, errOut.String())
	}
}

func TestReportWithOnlyAFailingClaudeIsAnError(t *testing.T) {
	home := noClaudeRig(t, "claude", "#!/bin/sh\nexit 0\n")
	var out, errOut bytes.Buffer
	if code := runReport([]string{"--once"}, home, &out, &errOut); code != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "could not list the Claude sessions") {
		t.Errorf("exit %d, out %q, err %q", code, out.String(), errOut.String())
	}
}

func TestTheReportsNoteFitsAFullSnapshotAndSaysWhenRowsAreOld(t *testing.T) {
	full := machines.Snapshot{Version: machines.Version, Rows: make([]machines.Row, machines.MaxRows)}
	if got := reportWithNote(full, "why"); len(got.Rows) != machines.MaxRows || got.Rows[0].Name != "why" {
		t.Errorf("%d rows, first %+v", len(got.Rows), got.Rows[0])
	}
	old := reportWithNote(machines.Snapshot{Rows: []machines.Row{{ID: "claude:a", Runtime: "claude", Pane: "%2"}}}, "why")
	if !strings.Contains(old.Rows[0].Name, "from the last time it answered") {
		t.Errorf("%+v", old.Rows[0])
	}
}

func TestActReachesOtherProgramsAgentsWhenClaudeFails(t *testing.T) {
	eachFailingClaude(t, func(t *testing.T, home, why string) {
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
			found = found || a.Row.ID == "codex:cx" && a.Why == "" && a.Target.PaneID == "%1"
		}
		if !found {
			t.Errorf("the Codex agent can't be acted on: %+v", agents)
		}
		if got := doAct(context.Background(), ops, machines.ActRequest{Act: machines.ActReply, Pane: "%8", ID: "claude:x", Text: "hi"}); got.Done || !strings.Contains(got.Said, why) {
			t.Errorf("a Claude Code agent: %+v", got)
		}
	})
}

func TestMCPListsAndWaitsWhenClaudeFails(t *testing.T) {
	eachFailingClaude(t, func(t *testing.T, home, why string) {
		p := saveInOnlyProject(t, home, agentRecord("cx", tree.RuntimeCodex, ""), agentRecord("cl", tree.RuntimeClaude, ""), agentRecord("oc", "opencode", ""))
		e := &reqEnv{t: t, home: home, ws: workspace.Open(home), project: p, paneOf: map[string]string{"%3": "oc"}, sessions: map[string]bool{"oc": true}}
		deps := mcpServeDeps{Unseen: programUnseen, Agents: func(ctx context.Context) ([]arbormcp.Agent, error) {
			list, err := mcpListAgents(ctx, home)
			return mcpAgents(list), err
		}}
		got := mcpServeAnswered(t, e.ops("%3"), deps,
			mcpToolCall("agents", "arbor_agents", map[string]any{}),
			mcpToolCall("cx", "arbor_wait", map[string]any{"name": "cx", "timeout_seconds": 1}),
			mcpToolCall("cl", "arbor_wait", map[string]any{"name": "cl", "timeout_seconds": 1}),
		)
		for id, wants := range map[string][]string{
			"agents": {"cx, codex: idle", "cl, claude: not known (", why},
			"cx":     {"cx is idle."},
			"cl":     {"Arbor can't tell whether cl is running: ", why},
		} {
			text, isErr := mcpText(t, got[id])
			for _, want := range wants {
				if isErr || !strings.Contains(text, want) {
					t.Errorf("%s: error %v, %q, want %q", id, isErr, text, want)
				}
			}
		}
	})
}

func TestMCPSaysTheListMayNotBeWholeWithNoClaudeAgentOnRecord(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	writeScript(t, filepath.Join(strings.Split(os.Getenv("PATH"), ":")[0], "claude"), "#!/bin/sh\nexit 1\n")
	p := saveInOnlyProject(t, home, agentRecord("cx", tree.RuntimeCodex, ""))
	e := &reqEnv{t: t, home: home, ws: workspace.Open(home), project: p, paneOf: map[string]string{"%1": "cx"}, sessions: map[string]bool{"cx": true}}
	deps := mcpServeDeps{Unseen: programUnseen, Agents: func(ctx context.Context) ([]arbormcp.Agent, error) {
		list, err := mcpListAgents(ctx, home)
		return mcpAgents(list), err
	}}
	got := mcpServeAnswered(t, e.ops("%1"), deps, mcpToolCall("agents", "arbor_agents", map[string]any{}))
	if text, _ := mcpText(t, got["agents"]); !strings.Contains(text, "cx, codex: idle") || !strings.Contains(text, "This list may not be whole: Claude Code's running agents couldn't be read") {
		t.Errorf("agents: %q", text)
	}
}
