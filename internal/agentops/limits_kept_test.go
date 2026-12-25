package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestRestartOfAnAgentThatLostItsDenyRulesStartsItAskingAndSaysSo(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := ownAgent(t, h, "keen", "a1", t.TempDir())
	n.ResumeID = "conv-a"
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: h.server, Session: "keen", ID: "%1", First: tracking.Proc{PID: 100, Start: "S1"}}})
	n.AgentFlags, n.LaunchLost, n.SkipPermissions = "--chrome", "--disallowedTools", true
	h.running = map[int]string{100: "S1"}
	h.entries = []AgentEntry{{Key: agentKey(n), Runtime: tree.RuntimeClaude, ID: "a1", Name: "keen", State: "idle", TmuxName: "keen", PID: 100, ProcStart: "S1", SessionID: "conv-a",
		Cwd: n.ClaudeCwd, Pane: "%1", PanePID: 100}}
	h.polled = true
	was := ProcessGone
	ProcessGone = func(pid int) bool { _, runs := h.running[pid]; return !runs }
	t.Cleanup(func() { ProcessGone = was })
	syncTimes(st, 1)
	it, why := st.restartItemFor(RestartRow{Key: agentKey(n), ListID: "a1", Name: "keen", SessionID: "conv-a", Runtime: tree.RuntimeClaude, TmuxName: "keen", PID: 100, ProcStart: "S1", Pane: "%1", State: "idle", Cwd: n.ClaudeCwd})
	if why != "" {
		t.Fatal(why)
	}
	it.ProjectID = "p1"
	run := &restartRun{Items: []restartItem{it}}
	st.fold = &agentFold{Mode: modeRestartAll, Restart: run}
	question := st.restartHint()
	delete(h.running, 100)
	drain(t, st, st.restartStep(0))
	if len(h.resumes) != 1 || h.resumes[0].Skip || n.SkipPermissions || n.LaunchGone != "--disallowedTools" || n.LaunchLost != "" {
		t.Errorf("resumes %+v, skip %v, gone %q, lost %q, notice %q", h.resumes, n.SkipPermissions, n.LaunchGone, n.LaunchLost, h.notice)
	}
	for where, said := range map[string]string{"the question": question, "the notice": h.notice, "the log": strings.Join(h.events, "\n")} {
		if !strings.Contains(said, "--disallowedTools") || !strings.Contains(said, "so it asks for permissions") {
			t.Errorf("%s: %q", where, said)
		}
	}
	if tracking.SkipAgain(n) || !tracking.SkipBarred(n) {
		t.Error("the next start would skip permissions again")
	}
}
