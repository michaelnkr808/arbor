package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func otherPrograms() []programs.Kind {
	var out []programs.Kind
	for _, k := range programs.All() {
		if !k.IsClaudeCode() {
			out = append(out, k)
		}
	}
	return out
}

func onePaneOf(k programs.Kind) string {
	return "#!/bin/sh\ncase \"$*\" in\n*pane_start_command*) printf 'ag\\t%%1\\t" + k.Program + "\\tDIR\\t1700000000\\t" + k.Program + "\\n';;\nesac\n"
}

func TestTheReportHasThePaneOfEveryProgramsAgent(t *testing.T) {
	for _, k := range otherPrograms() {
		t.Run(k.Name, func(t *testing.T) {
			home := noClaudeRig(t, k.Program, onePaneOf(k))
			var out, errOut bytes.Buffer
			if code := runReport([]string{"--once"}, home, &out, &errOut); code != 0 {
				t.Fatalf("exit %d: %s", code, errOut.String())
			}
			snap, err := machines.Decode(bytes.TrimSpace(out.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, r := range snap.Rows {
				if r.ID == k.RowKey("ag") {
					found = true
					if r.Pane != "%1" || r.Runtime != k.Runtime {
						t.Errorf("the row is %+v", r)
					}
				}
			}
			if !found {
				t.Errorf("not reported: %s", out.String())
			}
		})
	}
}

func TestAnotherComputerCanActOnEveryProgramsAgent(t *testing.T) {
	for _, k := range otherPrograms() {
		t.Run(k.Name, func(t *testing.T) {
			ops, err := openActOps(noClaudeRig(t, k.Program, onePaneOf(k)))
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
				if a.Row.ID == k.RowKey("ag") {
					found = true
					if a.Why != "" || a.Program != k.Program || a.Target.PaneID != "%1" || a.Target.Session != "ag" {
						t.Errorf("%+v", a)
					}
				}
			}
			if !found {
				t.Errorf("not listed: %+v", agents)
			}
		})
	}
}

func rowOf(k programs.Kind) agentsview.HeadlessRow {
	r := agentsview.HeadlessRow{Row: agentsview.Row{Key: k.RowKey("ag"), TmuxName: "ag"}}
	r.Runtime = k.Runtime
	if k.IsClaudeCode() {
		r.Session = &claudecode.Session{ID: "ag", PID: 4321}
	}
	return r
}

func opsOf(t *testing.T, k programs.Kind) *fakeActOps {
	t.Helper()
	target, program, why := actTarget(rowOf(k), "%7")
	return &fakeActOps{closeDone: true, closeSaid: "closing ag", agents: []actAgent{
		{Row: machines.Row{ID: k.RowKey("ag"), Pane: "%7", Name: "ag"}, Target: target, Program: program, Why: why}}}
}

func ask(k programs.Kind, act string) machines.ActRequest {
	return machines.ActRequest{Version: machines.ActVersion, Act: act, ID: k.RowKey("ag"), Pane: "%7"}
}

func TestAReplyAndACloseReachEveryProgramsAgent(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			ops := opsOf(t, k)
			req := ask(k, machines.ActReply)
			req.Text = "go on"
			if r := runActLine(t, ops, req); !r.Done || len(ops.replies) != 1 || ops.programs[0] != k.Program || ops.targets[0].PaneID != "%7" || ops.targets[0].Session != "ag" {
				t.Errorf("reply: %+v, typed %q as %q into %+v", r, ops.replies, ops.programs, ops.targets)
			}
			if r := runActLine(t, ops, ask(k, machines.ActClose)); !r.Done || len(ops.closes) != 1 {
				t.Errorf("close: %+v, %q", r, ops.closes)
			}
		})
	}
}

func TestAPausedOrPanelessAgentOfAnyProgramIsRefused(t *testing.T) {
	for _, k := range programs.All() {
		paused := rowOf(k)
		paused.NodeID, paused.RecordRuntime = "1", k.Runtime
		if _, _, why := actTarget(paused, "%7"); why != "that agent is not running in a tmux session" {
			t.Errorf("%s paused: %q", k.Name, why)
		}
		if _, _, why := actTarget(rowOf(k), ""); why != "Arbor can't tell which pane that agent is in" {
			t.Errorf("%s with no pane: %q", k.Name, why)
		}
	}
}

func TestAQuestionIsRefusedInTheTablesWords(t *testing.T) {
	asked := 0
	for _, k := range programs.All() {
		if k.Has(programs.NumberedAnswers) {
			continue
		}
		asked++
		ops := opsOf(t, k)
		ops.screen = permissionScreen(t)
		answer := ask(k, machines.ActAnswer)
		answer.Choice, answer.Block = 1, tmuxdesk.ParsePrompt(ops.screen).Block
		for _, req := range []machines.ActRequest{ask(k, machines.ActPrompt), answer} {
			if r := runActLine(t, ops, req); r.Done || r.Said != k.Lacks(programs.NumberedAnswers) || len(ops.answers) != 0 {
				t.Errorf("%s %s: %+v, pressed %v", k.Name, req.Act, r, ops.answers)
			}
		}
	}
	if asked == 0 {
		t.Skip("every program takes numbered answers")
	}
}

func cardScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("../../internal/tmuxdesk/testdata/grok", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
