package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func linksNamed(d *Desk, name string) []map[string]any {
	d.T.Helper()
	files, _ := filepath.Glob(filepath.Join(d.ArborHome, "projects", "*", "session.json"))
	var out []map[string]any
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s struct {
			Nodes map[string]map[string]any `json:"nodes"`
		}
		if json.Unmarshal(data, &s) != nil {
			continue
		}
		for id, n := range s.Nodes {
			if n["type"] == "agent_link" && (n["title"] == name || n["tmux_session"] == name) {
				n["id"] = id
				out = append(out, n)
			}
		}
	}
	return out
}

func oneWholeRecord(d *Desk, name string) {
	d.T.Helper()
	var links []map[string]any
	var a Agent
	var p Pane
	defer func() {
		if d.T.Failed() {
			d.T.Logf("%s: stand-in %+v pane %+v records %v", name, a, p, links)
		}
	}()
	d.Wait("one record of "+name+" with its worktree, branch, conversation, pane and claude", Timeout, func() bool {
		var ok bool
		a, p, ok = agentIn(d, name)
		links = linksNamed(d, name)
		if !ok || len(links) != 1 {
			return false
		}
		n := links[0]
		return n["status"] != "killed" && n["worktree_path"] != nil && n["worktree_branch"] != nil && n["resume_id"] == a.SessionID &&
			n["tmux_pid"] == float64(p.PID) && n["agent_pid"] == float64(a.PID)
	})
}

func TestAWrappedWorktreeStartSavesOneWholeRecordThroughPauseAndResume(t *testing.T) {
	d, pane := wrappedClaudeDesk(t)
	name := startAgent(d, pane)
	reply(d, pane, name, "first message for "+name)
	oneWholeRecord(d, name)
	pause(d, pane, name)
	if links := linksNamed(d, name); len(links) != 1 || links[0]["paused"] != true {
		t.Errorf("records of %s after w paused it: %v", name, links)
	}
	resume(d, pane, name)
	oneWholeRecord(d, name)
}

func TestAWrappedWorktreeAgentKeepsOneRecordThroughEveryStartAgainAndItsEnd(t *testing.T) {
	d, pane := wrappedClaudeDesk(t)
	name := startAgent(d, pane)
	reply(d, pane, name, "first message for "+name)
	oneWholeRecord(d, name)

	restartAgent(d, pane, name)
	oneWholeRecord(d, name)

	old, _, _ := agentIn(d, name)
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	waitNewConversation(d, name, old)
	listRow(d, pane, name, "idle")
	oneWholeRecord(d, name)
	reply(d, pane, name, "second message for "+name)
	oneWholeRecord(d, name)

	old, _, _ = agentIn(d, name)
	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "stopped")
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	waitSameConversation(d, name, old)
	waitRow(d, pane, name, "idle")
	oneWholeRecord(d, name)

	a, _, _ := agentIn(d, name)
	if err := syscall.Kill(a.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	d.Wait("the record of "+name+" to end", Timeout, func() bool {
		links := linksNamed(d, name)
		return len(links) == 1 && links[0]["status"] == "killed"
	})
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
		links := linksNamed(d, name)
		if len(links) != 1 || links[0]["stopped_by_restart"] == true {
			t.Fatalf("records of %s after it ended: %v", name, links)
		}
		for _, row := range rowsOf(d.Screen(pane), name) {
			if listRowSays(row, "stopped") {
				t.Fatalf("R offers %s again after it ended: %q", name, row)
			}
		}
	}
}

func TestEightWrappedWorktreeStartsSaveEightRecords(t *testing.T) {
	d, pane := wrappedClaudeDesk(t)
	var names []string
	for i := 0; i < 8; i++ {
		names = append(names, startAgent(d, pane))
	}
	for _, name := range names {
		reply(d, pane, name, "first message for "+name)
	}
	for _, name := range names {
		oneWholeRecord(d, name)
	}
}

func TestAPlainWorktreeStartSavesOneWholeRecord(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	reply(d, pane, name, "first message for "+name)
	oneWholeRecord(d, name)
}

func listRowSays(row, word string) bool {
	for _, f := range strings.Fields(row) {
		if f == word {
			return true
		}
	}
	return false
}
