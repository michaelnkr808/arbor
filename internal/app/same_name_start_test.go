package app

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	firstThread  = "0199a2b3-c4d5-7e6f-8a9b-0000000000a1"
	secondThread = "0199a2b3-c4d5-7e6f-8a9b-0000000000a2"
)

type namedRun struct {
	k       programs.Kind
	pane    string
	pid     int
	argv    []string
	stamped bool
}

type sameNameEnv struct {
	*deskEnv
	runs map[int]namedRun
	desk string
}

func newSameNameEnv(t *testing.T) *sameNameEnv {
	t.Helper()
	t.Setenv("CODEX_HOME", t.TempDir())
	s := &sameNameEnv{deskEnv: newDeskEnv(t), runs: map[int]namedRun{}, desk: t.TempDir()}
	script := "#!/bin/sh\ncase \"$*\" in\n" +
		"*list-panes*'#{==:#{@arbor-pid}'*) cat '" + s.desk + "/stamps'; exit ;;\n" +
		"*list-panes*'#{pane_width}x#{pane_height} #{pane_pid}'*) cat '" + s.desk + "/sizes'; exit ;;\n" +
		"*list-panes*'#{pane_start_path}'*'#{@arbor-project}'*) cat '" + s.desk + "/owners'; exit ;;\nesac\n" +
		"exec '" + s.deskEnv.desk.TmuxBin + "' \"$@\"\n"
	bin := filepath.Join(s.desk, "tmux")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s.deskEnv.desk.TmuxBin, s.deskEnv.desk.ReportHome = bin, s.ws.Home()
	s.deskEnv.desk.ReadArgv = func(pid int) ([]string, error) {
		if r, ok := s.runs[pid]; ok {
			return r.argv, nil
		}
		return nil, errors.New("no such process")
	}
	agentsview.SetStandInPS(func(pid int) (string, error) {
		if _, ok := s.runs[pid]; ok {
			return listedStart, nil
		}
		return psStandIn(pid)
	})
	t.Cleanup(func() { agentsview.SetStandInPS(psStandIn) })
	setCapture(t, idleScreen)
	s.listing()
	s.shows(t)
	return s
}

func (s *sameNameEnv) shows(t *testing.T, runs ...namedRun) {
	t.Helper()
	clear(s.runs)
	var panes, owners, sizes, stamps string
	for _, r := range runs {
		s.runs[r.pid] = r
		pid := strconv.Itoa(r.pid)
		panes += "lyra\t" + r.pane + "\t" + r.k.Process() + "\t" + s.a.Path + "\t1700000000\t/usr/bin/env " + r.k.Program + "\n"
		owners += pid + " 0 80x24\tlyra\t" + r.pane + "\t" + s.a.Path + "\t\t\t\t\t\n"
		sizes += r.pane + " 80x24 " + pid + "\n"
		if r.stamped {
			stamps += r.pane + "\t" + pid + "\t1\n"
		} else {
			stamps += r.pane + "\t" + pid + "\t0\n"
		}
	}
	for name, text := range map[string]string{"owners": owners, "sizes": sizes, "stamps": stamps} {
		if err := os.WriteFile(filepath.Join(s.desk, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s.setPanes(strings.TrimSuffix(panes, "\n"))
	if len(runs) > 0 {
		s.setSessions("lyra")
	} else {
		s.setSessions()
	}
}

func (s *sameNameEnv) polls(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		s.m.agents.Inner().Polling = false
		s.poll(t)
	}
}

func (s *sameNameEnv) begins(t *testing.T, r namedRun, effort string) {
	t.Helper()
	canStart(s.m)
	s.m.Update(agentsview.AgentStartedMsg{Name: "lyra", Requested: "lyra", Runtime: r.k.Runtime, Program: r.k.Program, ProjectID: s.a.ID,
		Dir: s.a.Path, Pane: r.pane, PID: r.pid, Start: listedStart, Model: "m-" + effort, Effort: effort})
	s.shows(t, r)
}

func (s *sameNameEnv) reported(t *testing.T) (name, key string) {
	t.Helper()
	name, key, err := workspace.NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ws.OpenTurnReport(name, key); err != nil {
		t.Fatal(err)
	}
	return name, key
}

func (s *sameNameEnv) thread(t *testing.T, id string) {
	t.Helper()
	day := filepath.Join(os.Getenv("CODEX_HOME"), "sessions", "2026", "12", "01")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	line := "{\"type\":\"session_meta\",\"payload\":{\"id\":\"" + id + "\",\"cwd\":\"" + s.a.Path + "\",\"originator\":\"codex-tui\",\"source\":\"cli\",\"timestamp\":\"2026-12-01T10:00:00.000Z\"}}\n"
	if err := os.WriteFile(filepath.Join(day, "rollout-2026-12-01T10-00-00-"+id+".jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (s *sameNameEnv) records(t *testing.T, pid int) (hit []*tree.Node) {
	t.Helper()
	for _, n := range onDisk(t, s.ws, s.a).State().Nodes {
		if n.Type == tree.NodeAgent && n.Process.TmuxPID == pid {
			hit = append(hit, n)
		}
	}
	return hit
}

func (s *sameNameEnv) reportArgv(t *testing.T, report, home string, chained bool, more ...string) []string {
	t.Helper()
	k := programs.ByID(programs.IDCodex)
	line := tmuxdesk.ReportCommand("/opt/arbor", home, tmuxdesk.Report{Name: report, Key: "made-up"})
	if chained {
		words := k.Launch().ReportWords(line)
		line = []string{"/opt/helper", "turn-ended", codexcli.PreviousNotify, strings.TrimPrefix(words[1], k.Launch().ReportKey+"=")}
	}
	return append(append([]string{k.Program}, k.Launch().ReportWords(line)...), more...)
}

func TestAnAgentStartedAgainUnderTheNameOfOneThatEndedHasItsOwnRecord(t *testing.T) {
	for _, k := range programs.All() {
		if tracking.ListsByProcess(k.Runtime) {
			continue
		}
		for how, polls := range map[string]int{"at once": 0, "once the first is judged ended": agentsview.MissesToRemove + 1} {
			for _, reopens := range []bool{false, true} {
				t.Run(k.Name+" "+how+" reopened "+strconv.FormatBool(reopens), func(t *testing.T) {
					s := newSameNameEnv(t)
					s.begins(t, namedRun{k: k, pane: "%8", pid: 71000, argv: []string{k.Program}}, "high")
					s.polls(t, 2)
					if got := s.records(t, 71000); len(got) != 1 || got[0].AgentEffort != "high" {
						t.Fatalf("the first start's records: %+v", got)
					}
					if polls > 0 {
						s.shows(t)
						s.polls(t, polls)
					}
					s.begins(t, namedRun{k: k, pane: "%9", pid: 72000, argv: []string{k.Program}}, "low")
					s.polls(t, 2)
					if reopens {
						reopen(t, s.deskEnv)
					}
					got := s.records(t, 72000)
					if len(got) != 1 {
						t.Fatalf("%d records hold the second start's process", len(got))
					}
					n := got[0]
					if !tracking.LiveClaim(n) || n.AgentEffort != "low" || n.AgentModel != "m-low" || n.Process.TmuxPane != "%9" {
						t.Errorf("the second start's record: %+v", n)
					}
					if old := s.records(t, 71000); len(old) != 1 || tracking.Current(old[0]) || old[0].AgentEffort != "high" {
						t.Errorf("the first start's record: %+v", old)
					}
				})
			}
		}
	}
}

func (s *sameNameEnv) broken(t *testing.T, conv string) (report, key string) {
	t.Helper()
	first, _ := s.reported(t)
	report, key = s.reported(t)
	saveReporting(t, s.ws, s.a, "lyra", first, func(n *tree.Node) {
		n.ClaudeName, n.AgentEffort, n.AgentRole, n.ResumeID, n.ResumeReported = "lyra", "max", "First", conv, conv != ""
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Session: "lyra", ID: "%8", First: tracking.Proc{PID: 71000, Start: listedStart}}, At: time.Now().Add(-time.Hour)})
	})
	s.thread(t, firstThread)
	s.thread(t, secondThread)
	if err := s.ws.SaveTurnReport(report, key, secondThread, time.Now()); err != nil {
		t.Fatal(err)
	}
	return report, key
}

func TestARecordLeftOnAnEarlierStartHealsWhenTheRunningOneIsProvenArbors(t *testing.T) {
	k := programs.ByID(programs.IDCodex)
	for name, c := range map[string]struct {
		conv    string
		chained bool
	}{"no conversation": {"", false}, "the first's conversation": {firstThread, false}, "the person's notify first": {"", true}} {
		t.Run(name, func(t *testing.T) {
			s := newSameNameEnv(t)
			report, _ := s.broken(t, c.conv)
			old := filepath.Join(s.ws.Home(), workspace.TurnReportDir, report+".json")
			at := time.Now().Add(-3 * time.Hour)
			if err := os.Chtimes(old, at, at); err != nil {
				t.Fatal(err)
			}
			l := k.Launch()
			s.shows(t, namedRun{k: k, pane: "%9", pid: 72000, stamped: true,
				argv: s.reportArgv(t, report, s.ws.Home(), c.chained, l.ModelFlag, "gpt-x", l.EffortFlag, l.EffortPrefix+"xhigh")})
			reopen(t, s.deskEnv)
			s.polls(t, agentsview.MissesToRemove+1)
			got := s.records(t, 72000)
			if len(got) != 1 {
				t.Fatalf("%d records hold the running process", len(got))
			}
			n := got[0]
			if !tracking.LiveClaim(n) || !n.Kept || n.ReportAs != report || n.ResumeID != secondThread || n.AgentEffort != "xhigh" || n.AgentModel != "gpt-x" || n.AgentRole != "" {
				t.Errorf("the healed record: %+v", n)
			}
			if was := s.records(t, 71000); len(was) != 1 || tracking.Current(was[0]) || was[0].ResumeID != c.conv || was[0].AgentRole != "First" {
				t.Errorf("the earlier start's record: %+v", was)
			}
			selectAgent(t, s.m, "lyra")
			colon(s.m, "close")
			if s.m.closing.phase != closeConfirm {
				t.Errorf(":close asked nothing: %q", s.m.notice)
			}
		})
	}
}

func TestARecordLeftOnAnEarlierStartIsNeverHealedByItsNameAlone(t *testing.T) {
	k := programs.ByID(programs.IDCodex)
	for name, c := range map[string]struct {
		stamped, otherHome, noFile, bare bool
	}{
		"no note on the pane":    {},
		"another Arbor's report": {stamped: true, otherHome: true},
		"the report is gone":     {stamped: true, noFile: true},
		"no report in its words": {stamped: true, bare: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSameNameEnv(t)
			report, _ := s.broken(t, "")
			home := s.ws.Home()
			if c.otherHome {
				home = t.TempDir()
			}
			if c.noFile {
				s.ws.DropTurnReport(report)
			}
			argv := s.reportArgv(t, report, home, false)
			if c.bare {
				argv = argv[:1]
			}
			s.shows(t, namedRun{k: k, pane: "%9", pid: 72000, stamped: c.stamped, argv: argv})
			reopen(t, s.deskEnv)
			s.polls(t, 2)
			if got := s.records(t, 72000); len(got) != 0 {
				t.Fatalf("a process Arbor can't prove it started got a record: %+v", got[0])
			}
			selectAgent(t, s.m, "lyra")
			colon(s.m, "close")
			if s.m.closing.phase != closeNone || !strings.Contains(s.m.notice, "earlier start under that name") || !strings.Contains(s.m.notice, "start it again from Arbor") {
				t.Errorf("phase %v, notice %q", s.m.closing.phase, s.m.notice)
			}
		})
	}
}

func TestAReportARunningAgentMayWriteToIsKeptWhileItsNamesRecordHasEnded(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	p, err := ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	unnamed := reportFile(t, ws, 3*time.Hour)
	saveReporting(t, ws, p, "lyra", reportFile(t, ws, 3*time.Hour), func(n *tree.Node) {
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Session: "lyra", ID: "%8", First: tracking.Proc{PID: 71000, Start: listedStart}}, At: time.Now().Add(-time.Hour)})
	})
	openModel(t, ws, p, realDir(t))
	if !reportLeft(ws, unnamed) {
		t.Error("the report of a start no record names was removed while a record follows a process that is gone")
	}
}

func TestASavedRecordOfAnEarlierStartIsNotTakenForTheNewOne(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			record := func(id, pane string, pid int, status tree.NodeStatus) *tree.Node {
				n := &tree.Node{ID: id, ParentID: tree.RootID, Type: tree.NodeAgent, AgentRuntime: k.Runtime, Title: "lyra", ClaudeID: "lyra", Kept: true, Status: status}
				if tracking.ListsByProcess(k.Runtime) {
					n.ClaudeID = "tmux:lyra"
				}
				tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Session: "lyra", ID: pane, First: tracking.Proc{PID: pid}}, At: time.Now()})
				n.LiveKey = tracking.RecordKey(n)
				return n
			}
			root := func(kids ...string) *tree.Node { return &tree.Node{ID: tree.RootID, ChildrenIDs: kids} }
			old := func() *tree.Node { return record("1.1", "%8", 71000, tree.StatusKilled) }
			st := &tree.TreeState{RootID: tree.RootID, ActiveNodeID: tree.RootID, Nodes: map[string]*tree.Node{
				tree.RootID: root("1.1", "1.2"), "1.1": old(), "1.2": record("1.2", "%9", 72000, tree.StatusIdle)}}
			fresh := &tree.TreeState{RootID: tree.RootID, ActiveNodeID: tree.RootID, Nodes: map[string]*tree.Node{tree.RootID: root("1.1"), "1.1": old()}}
			gone, _ := mergeFresh(st, fresh, map[string]bool{tree.RootID: true, "1.1": true})
			if n := st.Nodes["1.2"]; gone["1.2"] || n == nil || n.Process.TmuxPID != 72000 {
				t.Errorf("the new start's record was dropped for the ended one: gone %v", gone)
			}
		})
	}
}
