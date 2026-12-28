package agentops

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func saysByHand(t *testing.T, n *tree.Node) bool {
	t.Helper()
	data, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(data), `"proc_by_hand":true`)
}

func TestARecordThatFollowsAProcessThePersonStartedSaysSo(t *testing.T) {
	eachByNameProgram(t, func(t *testing.T, k programs.Kind) {
		for _, paused := range []bool{false, true} {
			st, h, first, second := sameNameRig(t)
			dir := h.Project().Path
			e := first.listed(k, dir)
			e.StartedSkip = true
			polled(h, e)
			syncTimes(st, 2)
			n := recordsHolding(h, 100)[0]
			n.ResumeID = "conv-first"
			if !n.SkipPermissions || saysByHand(t, n) {
				t.Fatalf("Arbor's own start: skip %v, by hand %v", n.SkipPermissions, saysByHand(t, n))
			}
			if n.Paused = paused; paused {
				tracking.ClearProcess(n)
				tracking.Holding(n, "lyra")
			}
			h.running = map[int]string{200: startedAtOf(200)}
			e = notStartedHere(second.listed(k, dir))
			e.RunsConv = "conv-first"
			e.ListedPane, e.ListedPanePID, e.ListedPaneStart = "%9", 200, startedAtOf(200)
			e.ListedPaneArgv = []string{k.Program, k.Launch().Resume[0], "conv-first"}
			polled(h, e)
			syncTimes(st, 1)
			if paused && !k.IsCodex() {
				for _, o := range recordsHolding(h, 200) {
					if o.SkipPermissions {
						t.Errorf("a paused agent's skip went to a process the person started: %+v", o)
					}
				}
				continue
			}
			if n.Paused || n.Process.TmuxPID != 200 {
				t.Fatalf("paused %v: the record did not follow: %+v", paused, n.Process)
			}
			if !saysByHand(t, n) || !n.SkipPermissions {
				t.Errorf("paused %v: by hand %v, its own choice of skip %v", paused, saysByHand(t, n), n.SkipPermissions)
			}
			tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{ID: "%10", Session: "lyra", First: tracking.Proc{PID: 300, Start: startedAtOf(300)}}, At: time.Now()})
			if saysByHand(t, n) {
				t.Error("Arbor started it again and the record still says by hand")
			}
		}
	})
}

func TestAStartArborMadeThatAnsweredLateIsNotByHand(t *testing.T) {
	skip := programs.ByID(programs.IDCodex).Launch().SkipFlag
	started := func(e *AgentEntry, pane string, pid int) {
		e.StartedHere, e.StartedPane, e.StartedPID, e.StartedSkip = true, pane, pid, true
	}
	for name, c := range map[string]struct {
		prove  func(e *AgentEntry)
		byHand bool
	}{
		"its start entry":                 {func(e *AgentEntry) { started(e, "%42", 4200) }, false},
		"nothing proves it":               {func(*AgentEntry) {}, true},
		"a start entry of an earlier one": {func(e *AgentEntry) { started(e, "%42", 4100) }, true},
		"a start entry of another pane":   {func(e *AgentEntry) { started(e, "%41", 4200) }, true},
		"continued by hand below its shell": {func(e *AgentEntry) {
			started(e, "%42", 4200)
			e.RunsConv = "below"
			e.Below = tracking.Pane{Session: "que", ID: "%42", First: tracking.Proc{PID: 4300, Start: "S4300"}}
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			r, _, b := pausedInTheFolder(t)
			b.SkipPermissions = true
			r.h.resumeErrByName = map[string]error{"que": errors.New("tmux did not answer in time")}
			r.h.cursor = b.ID
			drain(t, r.st, r.st.PauseOrResume())
			if !b.Paused || !r.st.book().startedUnder[b.ID] {
				t.Fatalf("setup: paused %v notice %q", b.Paused, r.h.notice)
			}
			e := listedIn(r, "que", "%42", 4200, slices.Concat(resumeArgs(b.ResumeID), []string{skip}))
			c.prove(&e)
			if e.RunsConv != "" {
				e.RunsConv = b.ResumeID
			}
			polled(r.h, codexListed("par", r.repo), e)
			syncTimes(r.st, 2)
			if b.Paused || b.Process.TmuxPane != "%42" || !b.SkipPermissions {
				t.Fatalf("the record did not follow: paused %v skip %v %+v", b.Paused, b.SkipPermissions, b.Process)
			}
			if got := saysByHand(t, b); got != c.byHand {
				t.Errorf("by hand %v, want %v", got, c.byHand)
			}
		})
	}
}

func TestAStaleRecordThatFollowsArborsOwnRestartIsNotByHand(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := staleOwn(t, h)
	n.SkipPermissions = true
	h.live = map[string]LiveProcess{n.ID: {Session: "keen", Pane: "%9", PID: 900, Start: "S9"}}
	polled(h, liveEntry(n))
	st.SyncClaudeNodes(time.Now())
	if n.Process.TmuxPID != 900 || !n.SkipPermissions {
		t.Fatalf("the record did not follow: %+v", n.Process)
	}
	if saysByHand(t, n) {
		t.Error("Arbor's own start counts as by hand")
	}
}
