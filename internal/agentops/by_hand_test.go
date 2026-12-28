package agentops

import (
	"encoding/json"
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
