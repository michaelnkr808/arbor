package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// resumedScene is the child of a fold scene paused, then resumed with w:
// Arbor started it again, and no poll has listed the new process yet, so its
// row is the "starting" row Arbor keeps for it.
func resumedScene(t *testing.T) *foldScene {
	t.Helper()
	s := newFoldScene(t, false, false, true)
	n := s.child
	n.Paused, n.ResumeID = true, "sess-child"
	parent := finished("pppp1111", "parent", s.parent.WorktreePath)
	s.listing(parent) // paused: its session is no longer listed
	pollAndLook(t, s.claudeEnv)
	restoreWorld(t, s.m, map[string]string{"sess-child": s.cwt})
	// ps reads the start of the process the resume starts (pid 9001), as it
	// does right after a real start: the record is written whole.
	s.m.agents.SetOutsideOps(t.TempDir(), func(pid int) (string, error) {
		if pid == 9001 {
			return "Sat Nov 14 09:00:01 2026", nil
		}
		if start, err := psStandIn(pid); err == nil {
			return start, nil
		}
		return "", errors.New("not running")
	}, nil)
	s.m.agents.SetCursorKey(agentsview.NodeRowKey(s.a.ID, n.ID))
	s.m.View()
	s.key("w")
	if n.Paused || !strings.HasPrefix(s.m.notice, "Resumed") {
		t.Fatalf("not resumed: %q", s.m.notice)
	}
	if row, ok := s.m.agents.CursorRow(); !ok || row.Key != "tmux:child-tmux" {
		t.Fatalf("after w the cursor is on %q (%v), want the child's starting row: %v", row.Key, ok, rowNames(s.m))
	}
	return s
}

// w on the row of an agent Arbor has just started again (a resume,
// :close or :restart), before a poll lists its new process, said "Arbor has
// no record of that agent". The row is that agent's record's own: w acts on
// it (here: asks to pause it).
func TestWOnTheStartingRowRightAfterAResumeFindsTheRecord(t *testing.T) {
	s := resumedScene(t)
	s.m.notice = ""
	s.key("w")
	if strings.Contains(s.m.notice, "no record") {
		t.Fatalf("w on the starting row: %q", s.m.notice)
	}
	if !strings.Contains(s.m.notice, "Pause child") {
		t.Errorf("w on the starting row: %q, want the pause question", s.m.notice)
	}
}

// r on that row said "Arbor can't tell which pane that agent is in",
// with nothing to say it only has to wait. It says the agent is still
// starting and to try again in a moment.
func TestROnTheStartingRowRightAfterAResumeSaysToWait(t *testing.T) {
	s := resumedScene(t)
	s.m.notice = ""
	s.key("r")
	if strings.Contains(s.m.notice, "can't tell which pane") || !strings.Contains(s.m.notice, "moment") {
		t.Errorf("r on the starting row: %q, want a word to wait a moment", s.m.notice)
	}
}

// Two windows: another window paused the agent (its record, read
// from the file, is paused), and this window's last poll still lists the
// process that pause stopped. w on that row said "Arbor has no record of that
// agent"; it says the agent just changed and that the list updates by itself
// in a moment.
func TestWOnARowAnotherWindowJustPausedSaysToWait(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	s.child.Paused = true // the other window's pause, as this window reads it from the file
	s.m.agents.SetCursorKey("claude:cccc2222")
	if row, ok := s.m.agents.CursorRow(); !ok || row.Key != "claude:cccc2222" {
		t.Fatalf("the cursor is not on the listed child: %v", rowNames(s.m))
	}
	s.m.View()
	s.m.notice = ""
	s.key("w")
	if strings.Contains(s.m.notice, "no record") || !strings.Contains(s.m.notice, "moment") {
		t.Errorf("w on the row of a process another window just paused: %q, want a word to wait a moment", s.m.notice)
	}
	if !s.child.Paused {
		t.Error("w resumed the agent the owner meant to pause")
	}
}

// :close on the starting row of an agent just resumed says it is still
// starting (before, the close's checks ran on a row no poll had listed).
func TestCloseOnTheStartingRowSaysToWait(t *testing.T) {
	s := resumedScene(t)
	s.m.closeCommand("")
	if !strings.Contains(s.m.notice, "still starting, so :close did nothing; try again in a moment") || s.m.closing.phase != closeNone {
		t.Errorf(":close on the starting row: %q (phase %v)", s.m.notice, s.m.closing.phase)
	}
}

// w on a line of Recent said "Arbor has no record of that agent"; it says the
// agent ended and how to start one.
func TestWOnARecentLineSaysTheAgentEnded(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	h := s.m.agents.History()
	h.Today = []workspace.HistoryRecord{{Name: "gone-one", ProjectID: s.a.ID, Ended: time.Now(), HowItEnded: workspace.EndedVanished}}
	h.Open = true
	var key string
	for _, r := range s.m.agents.AgentRows() {
		if r.ProjectID == agentsview.RecentKey && !r.Head {
			key = r.Key
		}
	}
	if key == "" {
		t.Fatalf("no Recent line: %v", rowNames(s.m))
	}
	s.m.agents.SetCursorKey(key)
	s.m.View()
	s.key("w")
	if !strings.Contains(s.m.notice, "gone-one has ended") || strings.Contains(s.m.notice, "no record") {
		t.Errorf("w on a Recent line: %q", s.m.notice)
	}
	// :close said "is in no project"; :restart offered to restart every
	// idle agent. Both say the line is of an agent that ended.
	s.m.notice = ""
	s.m.closeCommand("")
	if !strings.Contains(s.m.notice, "gone-one has ended") || s.m.closing.phase != closeNone {
		t.Errorf(":close on a Recent line: %q", s.m.notice)
	}
	s.m.notice = ""
	if cmd := s.m.restartCommand(""); cmd != nil || !strings.Contains(s.m.notice, "Recent lists past conversations") || s.m.tv.AgentFoldOpen() {
		t.Errorf(":restart on a Recent line: %q (a pane opened: %v)", s.m.notice, s.m.tv.AgentFoldOpen())
	}
}
