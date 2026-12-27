package agentops

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func provenOf(s nameStart, dir string) tracking.ProvenStart {
	return tracking.ProvenStart{Pane: tracking.Pane{Session: "lyra", ID: s.pane, First: tracking.Proc{PID: s.pid, Start: startedAtOf(s.pid)}},
		Model: s.model, Effort: s.effort, Dir: dir, Report: s.report}
}

func notStartedHere(e AgentEntry) AgentEntry {
	e.StartedHere, e.StartedPane, e.StartedPID, e.StartedStart, e.StartedServer = false, "", 0, "", ""
	e.StartedModel, e.StartedEffort, e.StartedDir, e.StartedAsked = "", "", "", ""
	e.StartedReport.Name = ""
	return e
}

func TestAProvenStartFillsOnlyARecordOfItsOwn(t *testing.T) {
	k := programs.ByID(programs.IDCodex)
	for name, c := range map[string]struct {
		change func(st *State, n *tree.Node)
		healed bool
	}{
		"its process is gone":           {func(*State, *tree.Node) {}, true},
		"it ended":                      {func(_ *State, n *tree.Node) { n.Status = tree.StatusKilled }, true},
		"it is paused":                  {func(_ *State, n *tree.Node) { n.Paused = true }, false},
		"it waits for a start":          {func(_ *State, n *tree.Node) { n.StoppedByRestart = true }, false},
		"it is being stopped":           {func(st *State, n *tree.Node) { st.book().stopping = map[string]bool{n.ID: true} }, false},
		"it was written since the look": {func(_ *State, n *tree.Node) { n.Process.ProcAt = time.Now().Add(time.Hour).UnixMilli() }, false},
		"it has no process":             {func(_ *State, n *tree.Node) { n.Process.TmuxPID = 0 }, false},
		"it holds that very start":      {func(_ *State, n *tree.Node) { n.Process.TmuxPID, n.Process.TmuxPane = 200, "%9" }, false},
	} {
		t.Run(name, func(t *testing.T) {
			st, h, first, second := sameNameRig(t)
			dir := h.Project().Path
			polled(h, first.listed(k, dir))
			syncTimes(st, 2)
			n := recordsHolding(h, 100)[0]
			n.AgentRole, n.AgentPermission, n.SkipPermissions, n.AgentFlags = "Lead", "plan", true, "--search"
			c.change(st, n)
			said := []any{n.AgentRole, n.AgentPermission, n.SkipPermissions, n.AgentFlags, n.AgentEffort, n.AgentModel, n.ReportAs}
			h.running = map[int]string{200: startedAtOf(200)}
			e := notStartedHere(second.listed(k, dir))
			e.Proven = provenOf(second, dir)
			polled(h, e)
			st.SyncClaudeNodes(time.Now())
			got := slices.DeleteFunc(recordsHolding(h, 200), func(o *tree.Node) bool { return o.ID == n.ID })
			if (len(got) == 1) != c.healed {
				t.Fatalf("%d records made of the proven start, want one %v", len(got), c.healed)
			}
			if c.healed && (got[0].ReportAs != second.report || got[0].AgentEffort != "low" || !got[0].Kept) {
				t.Errorf("the record made: %+v", got[0])
			}
			if now := []any{n.AgentRole, n.AgentPermission, n.SkipPermissions, n.AgentFlags, n.AgentEffort, n.AgentModel, n.ReportAs}; !slices.Equal(now, said) {
				t.Errorf("the record there already says %v now, it said %v", now, said)
			}
		})
	}
}

func TestAnEndedAgentsConversationResumedByHandBringsItsRecordBack(t *testing.T) {
	eachByNameProgram(t, func(t *testing.T, k programs.Kind) {
		for name, c := range map[string]struct {
			runs  string
			shell bool
			back  bool
		}{
			"in its pane":          {"conv-first", false, true},
			"below a shell":        {"conv-first", true, true},
			"another conversation": {"", false, false},
		} {
			t.Run(name, func(t *testing.T) {
				st, h, first, second := sameNameRig(t)
				h.server = "srv-1"
				dir := h.Project().Path
				polled(h, first.listed(k, dir))
				syncTimes(st, 2)
				n := recordsHolding(h, 100)[0]
				n.ResumeID = "conv-first"
				h.running = map[int]string{200: startedAtOf(200)}
				polled(h)
				syncTimes(st, 4)
				if tracking.LiveClaim(n) {
					t.Fatal("the first did not end")
				}
				e := notStartedHere(second.listed(k, dir))
				e.RunsConv = c.runs
				e.ListedPane, e.ListedPanePID, e.ListedPaneStart, e.ListedPaneArgv = "", 0, "", nil
				if c.back && !c.shell {
					e.ListedPane, e.ListedPanePID, e.ListedPaneStart = "%9", 200, startedAtOf(200)
					e.ListedPaneArgv = []string{k.Program, k.Launch().Resume[0], "conv-first"}
				}
				polled(h, e)
				for i := 0; i < 5; i++ {
					syncTimes(st, 1)
					if tracking.LiveClaim(n) != c.back {
						t.Fatalf("look %d: its record runs %v, want %v", i+1, tracking.LiveClaim(n), c.back)
					}
				}
				if n.ResumeID != "conv-first" || n.AgentEffort != "high" {
					t.Errorf("the record: %+v", n)
				}
				if c.back && !c.shell && (n.Process.TmuxPID != 200 || n.Process.TmuxPane != "%9") {
					t.Errorf("it does not hold the pane it runs in: %+v", n.Process)
				}
			})
		}
	})
}

func TestAConversationIsNotToldForAProcessArborCantProveItStarted(t *testing.T) {
	eachByNameProgram(t, func(t *testing.T, k programs.Kind) {
		st, h, first, second := sameNameRig(t)
		dir := h.Project().Path
		polled(h, first.listed(k, dir))
		syncTimes(st, 2)
		n := recordsHolding(h, 100)[0]
		if !k.Learns(programs.ConversationReported) {
			n.ResumeID = "conv-first"
		}
		if why := st.followsEnded(n); why != "" {
			t.Errorf("while its own process runs: %q", why)
		}
		byHand := second.listed(k, dir)
		byHand.StartedHere, byHand.StartedPane, byHand.StartedPID, byHand.StartedStart = false, "", 0, ""
		h.running = map[int]string{200: startedAtOf(200)}
		polled(h, byHand)
		syncTimes(st, 5)
		if got := recordsHolding(h, 200); len(got) != 0 {
			t.Fatalf("a process with no proof got a record: %+v", got[0])
		}
		if !tracking.LiveClaim(n) {
			t.Fatalf("its record ended while the row is listed: %+v", n)
		}
		for name, read := range map[string]func() (string, string){
			"now":  func() (string, string) { return st.conversationOf(n) },
			"kept": func() (string, string) { return st.conversationKept(n) },
			"end":  func() (string, string) { return st.conversationToEnd(n) },
		} {
			id, why := read()
			if id != "" || !strings.Contains(why, "earlier start under that name") || !strings.Contains(why, "start it again from Arbor") {
				t.Errorf("%s: %q, %q", name, id, why)
			}
		}
	})
}
