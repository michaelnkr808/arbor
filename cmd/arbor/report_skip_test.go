package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func reported(t *testing.T, home string) machines.Snapshot {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := runReport([]string{"--once"}, home, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	snap, err := machines.Decode(bytes.TrimSpace(out.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func onlySkipDiffers(t *testing.T, home, key string, records ...string) {
	t.Helper()
	t.Chdir(t.TempDir())
	before := reported(t, home)
	p := saveInOnlyProject(t, home, records...)
	after := reported(t, home)
	if len(before.Rows) != len(after.Rows) {
		t.Fatalf("%d rows without the record and %d with it: %+v", len(before.Rows), len(after.Rows), after.Rows)
	}
	found := false
	for i, r := range after.Rows {
		was := before.Rows[i]
		if r.ID == key {
			found = true
			if r.Tag != "skip" {
				t.Errorf("run outside %s, its agent's tag is %q", p.Name, r.Tag)
			}
		}
		r.Tag, r.Age, was.Tag, was.Age = "", "", "", ""
		if r != was {
			t.Errorf("another field changed:\n was %+v\n now %+v", was, r)
		}
	}
	if !found {
		t.Fatalf("not reported: %+v", after.Rows)
	}
}

func TestTheReportTagsASkippingAgentOfAProjectItDoesNotRunIn(t *testing.T) {
	for _, k := range otherPrograms() {
		if k.Launch().SkipFlag == "" {
			continue
		}
		t.Run(k.Name, func(t *testing.T) {
			tmux := "#!/bin/sh\ncase \"$*\" in\n*pane_start_command*) printf 'ag\\t%%1\\t" + k.Program + "\\tDIR\\t1700000000\\t/usr/bin/env A=b " + k.Program + "\\n';;\n*pane_width*pane_pid*) printf '%%1 80x24 4343\\n';;\nesac\n"
			home := noClaudeRig(t, k.Program, tmux)
			onlySkipDiffers(t, home, k.RowKey("ag"),
				agentRecord("ag", k.Runtime, `,"kept":true,"claude_id":"ag","tmux_pane":"%1","tmux_pid":4343,"skip_permissions":true`),
				agentRecord("resting", k.Runtime, `,"kept":true,"claude_id":"resting","paused":true,"skip_permissions":true`))
		})
	}
	t.Run(programs.ByID(programs.IDClaudeCode).Name, func(t *testing.T) {
		r := newReportRig(t)
		out, err := exec.Command("tmux", "list-panes", "-t", "=standin:", "-F", "#{pane_pid}").Output()
		if err != nil {
			t.Fatal(err)
		}
		pid := strings.TrimSpace(string(out))
		if _, err := strconv.Atoi(pid); err != nil {
			t.Fatal(err)
		}
		ps := exec.Command("ps", "-o", "lstart=", "-p", pid)
		ps.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=C")
		start, err := ps.Output()
		if err != nil {
			t.Fatal(err)
		}
		began := strings.Join(strings.Fields(string(start)), " ")
		t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(r.userHome, ".claude"))
		writeScript(t, filepath.Join(r.userHome, ".claude", "sessions", pid+".json"), `{"pid":`+pid+`,"sessionId":"00000000-1111","kind":"interactive","status":"busy","procStart":"`+began+`"}`)
		onlySkipDiffers(t, r.arborHome, "claude:ab12",
			agentRecord("standin", "claude", `,"kept":true,"claude_id":"ab12","tmux_pane":"`+r.pane+`","tmux_pid":`+pid+`,"agent_pid":`+pid+`,"agent_start":"`+began+`","claude_start":"`+began+`","skip_permissions":true`))
	})
}

func TestTheReportReadsARecordSavedWhileItRuns(t *testing.T) {
	home := noClaudeRig(t, "codex", oneCodexTmux)
	saved := savedTrees{ws: workspace.Open(home)}
	count := func() (n int) {
		for _, p := range saved.all() {
			n += len(p.Tree.State().Nodes)
		}
		return n
	}
	before := count()
	saveInOnlyProject(t, home, agentRecord("one", "codex", ""))
	first := count()
	saveInOnlyProject(t, home, agentRecord("one", "codex", ""), agentRecord("two", "codex", ""))
	if second := count(); first <= before || second != first+1 {
		t.Errorf("%d nodes, then %d, then %d", before, first, second)
	}
}
