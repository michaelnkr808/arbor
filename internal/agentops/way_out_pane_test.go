package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestTheRestartQuestionKeepsTheWayOutWithSeveralLostIdentities(t *testing.T) {
	r := newFoldRig(t, true)
	run := &restartRun{}
	for _, n := range []string{"demo-presentations", "demo-literature", "demo-experiment"} {
		run.Items = append(run.Items, restartItem{Row: restartRow(n, 101), Own: true, Left: tracking.Left{Name: n, Identity: "research-" + strings.TrimPrefix(n, "demo-")}})
	}
	r.st.fold = &agentFold{Restart: run, Phase: foldReady}
	view := r.st.restartView()
	for _, it := range run.Items {
		if want := it.Left.Identity + " identity, which Arbor can't bring back; :close " + it.Row.Name + ", then i, gives it one"; !strings.Contains(view, want) {
			t.Errorf("the pane lacks %q:\n%s", want, view)
		}
	}
	line := strings.Join(ui.WrapNote(r.st.restartHint(), 80, 3), " ")
	if !strings.Contains(line, ":close NAME, then i, gives it one") {
		t.Errorf("the line at 80 columns: %q", line)
	}
}
