package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func eachByNameProgram(t *testing.T, f func(t *testing.T, k programs.Kind)) {
	t.Helper()
	ran := 0
	for _, k := range programs.All() {
		if tracking.ListsByProcess(k.Runtime) {
			continue
		}
		ran++
		t.Run(k.Name, func(t *testing.T) { f(t, k) })
	}
	if ran < 5 {
		t.Fatalf("%d programs are listed by name", ran)
	}
}

type nameStart struct {
	pane, effort, model string
	pid                 int
	report              string
}

func openedReport(t *testing.T, h *fakeHost) string {
	t.Helper()
	name, key, err := workspace.NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.ws.OpenTurnReport(name, key); err != nil {
		t.Fatal(err)
	}
	reportKeys[name] = key
	return name
}

func (s nameStart) listed(k programs.Kind, dir string) AgentEntry {
	e := AgentEntry{Key: k.RowKey("lyra"), Runtime: k.Runtime, ID: "lyra", Name: "lyra", State: "idle", TmuxName: "lyra", Worktree: dir,
		SessionBegan: sessionBegan, ShownConvPID: s.pid,
		StartedHere: true, StartedPane: s.pane, StartedPID: s.pid, StartedStart: startedAtOf(s.pid), StartedServer: "srv-1",
		StartedModel: s.model, StartedEffort: s.effort, StartedDir: dir, StartedAsked: "lyra"}
	if k.Learns(programs.ConversationReported) {
		e.ListedPane, e.ListedPanePID, e.ListedPaneStart = s.pane, s.pid, startedAtOf(s.pid)
		e.ListedPaneArgv = []string{"codex", "-c", "x"}
		e.StartedReport = tmuxdesk.Report{Name: s.report}
	}
	return e
}

func startedAtOf(pid int) string {
	return time.Date(2026, 12, 1, 10, 0, pid%60, 0, time.UTC).Format(time.ANSIC)
}

func recordsHolding(h *fakeHost, pid int) (hit []*tree.Node) {
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.Process.TmuxPID == pid {
			hit = append(hit, n)
		}
	}
	return hit
}

func sameNameRig(t *testing.T) (*State, *fakeHost, nameStart, nameStart) {
	t.Helper()
	st, h := newState(t, newFakeProvider("x"))
	h.server = "srv-1"
	first := nameStart{pane: "%8", pid: 100, effort: "high", model: "one", report: openedReport(t, h)}
	second := nameStart{pane: "%9", pid: 200, effort: "low", model: "two", report: openedReport(t, h)}
	h.running = map[int]string{100: startedAtOf(100)}
	return st, h, first, second
}

func checkSecond(t *testing.T, h *fakeHost, k programs.Kind, second nameStart) *tree.Node {
	t.Helper()
	got := recordsHolding(h, second.pid)
	if len(got) != 1 {
		t.Fatalf("%d records hold the second start's process", len(got))
	}
	n := got[0]
	if !tracking.LiveClaim(n) || !n.Kept || n.Process.TmuxPane != second.pane || n.Process.ClaudeStart != startedAtOf(second.pid) {
		t.Errorf("the second start's record: status %v kept %v process %+v", n.Status, n.Kept, n.Process)
	}
	if n.AgentEffort != second.effort || n.AgentModel != second.model {
		t.Errorf("it holds model %q effort %q, want %q %q", n.AgentModel, n.AgentEffort, second.model, second.effort)
	}
	if k.Learns(programs.ConversationReported) && n.ReportAs != second.report {
		t.Errorf("it holds report %q, want %q", n.ReportAs, second.report)
	}
	if n.ResumeID == "conv-first" {
		t.Error("it holds the first agent's conversation")
	}
	live := 0
	for _, o := range h.tree.State().Nodes {
		if o.Type == tree.NodeAgent && agentKey(o) == k.RowKey("lyra") && tracking.LiveClaim(o) {
			live++
		}
	}
	if live != 1 {
		t.Errorf("%d live records share the name", live)
	}
	return n
}

func TestASecondStartUnderTheNameOfAnEndedAgentGetsARecordOfItsOwn(t *testing.T) {
	eachByNameProgram(t, func(t *testing.T, k programs.Kind) {
		for name, c := range map[string]struct {
			gonePolls int
			conv      string
			reopened  bool
		}{
			"judged ended, no turn":          {3, "", false},
			"judged ended, a turn":           {3, "conv-first", false},
			"not judged ended yet, no turn":  {0, "", false},
			"not judged ended yet, a turn":   {0, "conv-first", false},
			"one poll without it":            {1, "", false},
			"judged ended, Arbor reopened":   {3, "conv-first", true},
			"not judged yet, Arbor reopened": {0, "conv-first", true},
		} {
			t.Run(name, func(t *testing.T) {
				st, h, first, second := sameNameRig(t)
				dir := h.Project().Path
				polled(h, first.listed(k, dir))
				syncTimes(st, 2)
				old := recordsHolding(h, 100)
				if len(old) != 1 {
					t.Fatalf("%d records of the first start", len(old))
				}
				old[0].ResumeID = c.conv
				h.running = map[int]string{200: startedAtOf(200)}
				polled(h)
				syncTimes(st, c.gonePolls)
				if c.reopened {
					h.book = Book{}
				}
				polled(h, second.listed(k, dir))
				syncTimes(st, 2)
				n := checkSecond(t, h, k, second)
				if n.ID == old[0].ID {
					t.Fatal("the first agent's record was taken for the second start")
				}
				if o := recordsHolding(h, 100); len(o) != 1 || tracking.LiveClaim(o[0]) || o[0].ResumeID != c.conv || o[0].AgentEffort != "high" {
					t.Errorf("the first agent's record: %+v", o)
				}
				syncTimes(st, 5)
				checkSecond(t, h, k, second)
			})
		}
	})
}

func TestAThirdStartUnderOneNameStillGetsARecordOfItsOwn(t *testing.T) {
	eachByNameProgram(t, func(t *testing.T, k programs.Kind) {
		st, h, first, second := sameNameRig(t)
		third := nameStart{pane: "%10", pid: 300, effort: "medium", model: "three", report: openedReport(t, h)}
		dir := h.Project().Path
		for _, s := range []nameStart{first, second, third} {
			h.running = map[int]string{s.pid: startedAtOf(s.pid)}
			polled(h, s.listed(k, dir))
			syncTimes(st, 2)
			checkSecond(t, h, k, s)
		}
	})
}

func TestTheConversationsOfTwoStartsUnderOneNameNeverMix(t *testing.T) {
	home := codexHome(t)
	st, h, first, second := sameNameRig(t)
	k := programs.ByID(programs.IDCodex)
	dir := t.TempDir()
	h.projectPath = dir
	codexThread(t, home, reportedA, dir, time.Minute)
	codexThread(t, home, reportedB, dir, 2*time.Minute)
	finish := func(s nameStart, id string) {
		if err := h.ws.SaveTurnReport(s.report, reportKeys[s.report], id, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	polled(h, first.listed(k, dir))
	syncTimes(st, 1)
	finish(first, reportedA)
	syncTimes(st, 1)
	old := recordsHolding(h, 100)[0]
	if old.ResumeID != reportedA {
		t.Fatalf("the first learned %q", old.ResumeID)
	}
	h.running = map[int]string{200: startedAtOf(200)}
	polled(h, second.listed(k, dir))
	syncTimes(st, 2)
	n := checkSecond(t, h, k, second)
	if id, why := st.conversationOf(n); id != "" || why == "" {
		t.Errorf("before its first turn the second is in %q (%q)", id, why)
	}
	finish(second, reportedB)
	syncTimes(st, 1)
	if id, why := st.conversationOf(n); id != reportedB || why != "" {
		t.Errorf("the second is in %q (%q)", id, why)
	}
	if old.ResumeID != reportedA {
		t.Errorf("the first's record moved to %q", old.ResumeID)
	}
}
