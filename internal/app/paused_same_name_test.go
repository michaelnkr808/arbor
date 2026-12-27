package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func (s *sameNameEnv) twoOfOneName(t *testing.T, k programs.Kind) (paused, running string) {
	t.Helper()
	tm, err := OpenTree(s.ws.SessionPath(s.a.ID))
	if err != nil {
		t.Fatal(err)
	}
	add := func(pane string, pid int, conv string, ago time.Duration) *tree.Node {
		report, _ := s.reported(t)
		n, err := tm.AddAgentNode(tree.RootID, "lyra", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.Kept, n.AgentRuntime, n.ClaudeID, n.ClaudeName, n.ClaudeCwd, n.ResumeID = true, k.Runtime, "lyra", "lyra", s.a.Path, conv
		if k.Learns(programs.ConversationReported) {
			n.ReportAs, n.ResumeReported = report, true
		}
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Session: "lyra", ID: pane, First: tracking.Proc{PID: pid, Start: listedStart}}, At: time.Now().Add(-ago)})
		s.thread(t, conv)
		return n
	}
	old := add("%8", 71000, firstThread, 2*time.Hour)
	old.Paused = true
	now := add("%9", 72000, secondThread, time.Hour)
	if err := tree.Save(s.ws.SessionPath(s.a.ID), tm.State()); err != nil {
		t.Fatal(err)
	}
	return old.ID, now.ID
}

func TestThePausedRecordOfAnEarlierStartIsNotInTheWayOfTheRunningOne(t *testing.T) {
	for _, k := range programs.All() {
		if tracking.ListsByProcess(k.Runtime) {
			continue
		}
		t.Run(k.Name, func(t *testing.T) {
			s := newSameNameEnv(t)
			paused, running := s.twoOfOneName(t, k)
			s.shows(t, namedRun{k: k, pane: "%9", pid: 72000, stamped: true, argv: []string{k.Program}})
			reopen(t, s.deskEnv)
			s.polls(t, agentsview.MissesToRemove+1)
			said := map[string]string{}
			for _, word := range []string{"close", "restart lyra"} {
				s.m.agents.PointAgentsAt(k.RowKey("lyra"))
				s.m.notice = ""
				colon(s.m, word)
				said[word] = s.m.notice
				if strings.Contains(s.m.notice, "has no record") || strings.Contains(s.m.notice, "are named lyra") {
					t.Errorf(":%s: %q", word, s.m.notice)
				}
				if k.IsCodex() && word == "close" && s.m.closing.phase != closeConfirm {
					t.Errorf(":close asked nothing: %q", s.m.notice)
				}
				if s.m.closing.phase == closeConfirm {
					if s.m.closing.node != "" && s.m.closing.node != running || s.m.closing.oldID != secondThread {
						t.Errorf(":close is about %q %q, want the running one", s.m.closing.node, s.m.closing.oldID)
					}
					press(s.m, "n")
				}
			}
			for word, notice := range said {
				if strings.Contains(notice, "paused") {
					t.Errorf(":%s is about the paused one: %q", word, notice)
				}
			}
			tm := onDisk(t, s.ws, s.a)
			if n := tm.Get(paused); n == nil || !n.Paused || n.ResumeID != firstThread || !tracking.Current(n) {
				t.Errorf("the paused record: %+v", n)
			}
			if n := tm.Get(running); n == nil || !tracking.LiveClaim(n) || n.ResumeID != secondThread || n.Process.TmuxPID != 72000 {
				t.Errorf("the running record: %+v", n)
			}
		})
	}
}
