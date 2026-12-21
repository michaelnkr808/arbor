package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// worktreeRowOf starts an agent of program k in a new worktree, lets its pane
// be listed for a few polls, and puts the cursor on its row.
func worktreeRowOf(t *testing.T, k programs.Kind) (*deskEnv, string) {
	t.Helper()
	e := newDeskEnv(t)
	m := e.m
	canStart(m)
	name := "wt-" + k.Runtime
	wt := filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name)
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	codexThreadIn(t, wt)
	m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: k.Runtime, ProjectID: e.a.ID,
		Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1", PID: 71000, Start: listedStart, Server: name}})
	m.agents.Inner().Polling = false
	e.setSessions(name)
	e.setPanes(name + "\t%1\t" + k.Process() + "\t" + wt + "\t1700000000\t/usr/bin/env " + k.Program)
	setCapture(t, idleScreen)
	e.listing()
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	goView(m, common.ViewAgents)
	m.agents.PointAgentsAt(k.RowKey(name))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	_ = oneScreenText(m)
	if row, ok := m.agents.CursorRow(); !ok || row.Key != k.RowKey(name) {
		t.Fatalf("the cursor is not on %s's row: %+v (rows %v)", name, row, rowNames(m))
	}
	return e, name
}

// w and d on a running agent of another program, started in a worktree,
// act on its record: a Codex agent is asked about as its Pause and Delete
// cells allow, every other program gets its own cell's reason, and none of
// them is told Arbor has no record of it.
func TestWAndDOnAnotherProgramsWorktreeAgentFindItsRecord(t *testing.T) {
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		for key, action := range map[string]programs.Action{"w": programs.Pause, "d": programs.Delete} {
			t.Run(k.Runtime+" "+key, func(t *testing.T) {
				e, name := worktreeRowOf(t, k)
				press(e.m, key)
				said := e.m.notice + "\n" + oneScreenText(e.m)
				if strings.Contains(said, "no record") {
					t.Fatalf("%s on %s: %q", key, name, e.m.notice)
				}
				if ok, why := k.May(action); !ok {
					if e.m.notice != why {
						t.Errorf("%s on %s: %q, want the table's %q", key, name, e.m.notice, why)
					}
					return
				}
				if k.IsGrok() && key == "w" {
					if !strings.Contains(e.m.notice, "Arbor doesn't know which Grok Build session it is in") {
						t.Errorf("w on %s: %q, want the honest refusal: its record has no session Arbor named", name, e.m.notice)
					}
					return
				}
				if k.IsOpenCode() && key == "w" {
					if !strings.Contains(e.m.notice, "Arbor doesn't know which OpenCode session it is in") {
						t.Errorf("w on %s: %q, want the honest refusal: its record has no session Arbor named", name, e.m.notice)
					}
					return
				}
				if k.IsMuse() && key == "w" {
					if !strings.Contains(e.m.notice, "Arbor doesn't know which Muse Code session it is in") {
						t.Errorf("w on %s: %q, want the honest refusal: no session of Muse Code's names its process", name, e.m.notice)
					}
					return
				}
				if k.IsAntigravity() && key == "w" {
					if !strings.Contains(e.m.notice, "Arbor doesn't know which Antigravity conversation it is in") {
						t.Errorf("w on %s: %q, want the honest refusal: no Antigravity process of it holds a conversation open", name, e.m.notice)
					}
					return
				}
				want := map[string]string{"w": "Pause branch: " + name + "? y/n", "d": "Delete branch: " + name + "? y/n"}[key]
				if !strings.Contains(said, want) {
					t.Fatalf("%s on %s asked nothing: %q", key, name, e.m.notice)
				}
				_ = oneScreenText(e.m)
				press(e.m, "y")
				if got := map[string]string{"w": "Pausing branch: " + name, "d": "Deleting branch: " + name}[key]; !strings.HasPrefix(e.m.notice, got) {
					t.Errorf("y after %s on %s: %q, want %q", key, name, e.m.notice, got)
				}
			})
		}
	}
}
