package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
)

const cantTellRuns = "Arbor can't tell whether Claude Code agents are running"

func TestAnEmptyListFromAGuessedClaudeIsNotTakenAsNoAgents(t *testing.T) {
	home := silentRig(t)
	usual := t.TempDir()
	setKnown(t, usual)
	claude := filepath.Join(usual, "claude")
	writeScript(t, claude, "#!/bin/sh\necho '[]'\n")
	var out, errOut bytes.Buffer
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 0 {
		t.Fatalf("list: exit %d: %s", code, errOut.String())
	}
	var doc listDoc
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Agents) != 1 || len(doc.Unseen) != 1 || !strings.Contains(doc.Unseen[0].Reason, cantTellRuns) || !strings.Contains(doc.Unseen[0].Reason, claude) {
		t.Errorf("list: %s %s", out.String(), errOut.String())
	}
	out.Reset()
	if code := runReport([]string{"--once"}, home, &out, &errOut); code != 0 || !strings.Contains(out.String(), cantTellRuns) || !strings.Contains(out.String(), "codex:cx") {
		t.Errorf("report --once: exit %d, %s", code, out.String())
	}
	reader := &lineReader{each: func(int) error { return errGone }}
	runReport(nil, home, reader, &errOut)
	if !strings.Contains(reader.last, cantTellRuns) || !strings.Contains(reader.last, "codex:cx") {
		t.Errorf("report: %s", reader.last)
	}
	ops, err := openActOps(home)
	if err != nil {
		t.Fatal(err)
	}
	defer ops.Release()
	if got := doAct(context.Background(), ops, machines.ActRequest{Act: machines.ActReply, Pane: "%8", ID: "claude:x", Text: "hi"}); got.Done || !strings.Contains(got.Said, cantTellRuns) {
		t.Errorf("act: %+v", got)
	}
	if _, err := mcpListAgents(context.Background(), home); err != nil || !strings.Contains(programUnseen("claude"), cantTellRuns) {
		t.Errorf("mcp: %v, %q", err, programUnseen("claude"))
	}
}

func TestAnEmptyListFromTheClaudeInUseIsBelieved(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	used := t.TempDir()
	setKnown(t, used)
	writeScript(t, filepath.Join(used, "claude"), "#!/bin/sh\necho '[]'\n")
	t.Setenv("SHELL", answeringShell(t, t.TempDir(), "PATH=$PATH:"+used))
	var out, errOut bytes.Buffer
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 0 || strings.Contains(out.String(), "can't tell") || strings.Contains(errOut.String(), "can't tell") {
		t.Errorf("exit %d: %s %s", code, out.String(), errOut.String())
	}
}
