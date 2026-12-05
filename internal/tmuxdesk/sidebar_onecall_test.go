package tmuxdesk

import (
	"context"
	"os"
	"strings"
	"testing"
)

// batches returns the tmux calls the fake received, one string each (the
// commands of one call joined by " ; "), since the last forgetBatches.
func (s *fakeServer) batches() []string {
	data, _ := os.ReadFile(s.path + ".batches")
	if len(data) == 0 {
		return nil
	}
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
}

func (s *fakeServer) forgetBatches() { os.Remove(s.path + ".batches") }

// batchesWith returns the calls that contain the text.
func (s *fakeServer) batchesWith(text string) []string {
	var out []string
	for _, b := range s.batches() {
		if strings.Contains(b, text) {
			out = append(out, b)
		}
	}
	return out
}

// Putting the agent back changes Arbor's window in ONE tmux call: the swap, the
// stand-in's removal, the border setting and the layout. Every size change
// makes Arbor redraw a half-finished frame.
func TestPutBackChangesArborsWindowInOneTmuxCall(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.SetLabel(context.Background(), "agent one"); err != nil {
		t.Fatal(err)
	}
	sc.srv.forgetBatches()
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)

	one := sc.srv.batchesWith("swap-pane")
	if len(one) != 1 {
		t.Fatalf("want the swap in one call, got %v", one)
	}
	for _, want := range []string{
		"if-shell -F -t", // the stand-in goes, guarded by its tag
		"kill-pane -t",
		"set-option -w -u -t @1 pane-border-status",
		"set-option -w -u -t @1 " + borderPrevOption,
		"select-layout -t @1 arbor-layout",
	} {
		if !strings.Contains(one[0], want) {
			t.Errorf("the put-back call lacks %q: %s", want, one[0])
		}
	}
	for _, other := range []string{"pane-border-status", "select-layout", "kill-pane", "swap-pane"} {
		if n := len(sc.srv.batchesWith(other)); n != 1 {
			t.Errorf("%q appears in %d calls, want only the put-back's one", other, n)
		}
	}
	if len(resizeCalls(sc)) != 0 {
		t.Errorf("no resize of Arbor's pane was wanted: %v", sc.srv.batches())
	}
	sc.srv.reload()
	if len(sc.srv.model.panesOf(sc.srv.model.Panes[sc.srv.model.paneIdx(sc.arbor)].Win)) != 1 {
		t.Error("the stand-in is still in Arbor's window")
	}
	for _, w := range sc.srv.model.Wins {
		if len(w.Opts) != 0 {
			t.Errorf("window %s keeps options %v", w.ID, w.Opts)
		}
	}
	if o := sc.paneOpts(sc.claude); o["@arbor-origin"] != "" || o["@arbor-label"] != "" {
		t.Errorf("the agent pane keeps Arbor's options: %v", o)
	}
}

// The kill is guarded by tmux itself: when the stand-in no longer carries the
// tag that names the shown pane, it is not killed.
func TestPutBackChainDoesNotKillAPaneThatIsNotTheStandIn(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.reload()
	var holder string
	for i := range sc.srv.model.Panes {
		if sc.srv.model.Panes[i].Opts["@arbor-holder"] != "" {
			holder = sc.srv.model.Panes[i].ID
			sc.srv.model.Panes[i].Opts["@arbor-holder"] = "%999" // someone retagged it
		}
	}
	sc.srv.save()
	chain := swapBackChain(sc.claude, marker{Holder: holder})
	if _, err := sc.d.tmux(context.Background(), sc.d.Timeout, chain...); err != nil {
		t.Fatal(err)
	}
	sc.srv.reload()
	if sc.srv.model.paneIdx(holder) < 0 {
		t.Error("the pane was killed although its tag does not name the shown pane")
	}
}

// A put-back whose swap fails changes nothing: the border, its memory and the
// shown pane stay as they were.
func TestFailedSwapInThePutBackLeavesBorderAndStateAsTheyWere(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.SetLabel(context.Background(), "agent one"); err != nil {
		t.Fatal(err)
	}
	during := sc.srv.layout()
	winBefore := sc.arborWinOpts()
	sc.srv.refuse("swap-pane")
	if _, err := sc.toggle(sc.claudeTarget(), ProgramClaude); err == nil {
		t.Fatal("expected the failed swap to be reported")
	}
	sc.srv.refuse("")
	if sc.srv.layout() != during || sc.sb.ShownPane() != sc.claude {
		t.Error("a failed put-back must leave the agent shown")
	}
	if w := sc.arborWinOpts(); w["pane-border-status"] != "top" || w[borderPrevOption] != winBefore[borderPrevOption] || !sc.hasBorderLabel(sc.claude) {
		t.Errorf("the border state changed by a failed put-back: %v", w)
	}
	// and a later put-back works
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
}

// A layout restore that fails inside the chain is still a put-back: the pane
// is back, the border is given back, no error.
func TestPutBackWithARefusedLayoutStillGivesTheBorderBack(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.refuse("select-layout")
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	sc.srv.refuse("")
	if w := sc.arborWinOpts(); len(w) != 0 {
		t.Errorf("Arbor's window keeps options %v", w)
	}
	if sc.sb.ShownPane() != "" {
		t.Error("the pane is not back")
	}
}

// Switching from one shown agent to another is one tmux call that puts the
// first back and opens the split for the next at the list's share: Arbor's
// pane is never the whole window in between, and its border stays on.
func TestSwitchIsOneTmuxCallAtTheListShare(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.SetLabel(context.Background(), "agent one"); err != nil {
		t.Fatal(err)
	}
	if err := sc.sb.Size(context.Background(), 35, 30); err != nil {
		t.Fatal(err)
	}
	sc.srv.forgetBatches()
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, Switched)

	one := sc.srv.batchesWith("swap-pane -d -s " + sc.claude)
	if len(one) != 1 || !strings.Contains(one[0], "split-window -d -h -l 129 -t "+sc.arbor) {
		t.Fatalf("want the put-back and the split of the next agent in one call, got %v", sc.srv.batches())
	}
	if strings.Contains(one[0], "pane-border-status") || strings.Contains(one[0], "select-layout") {
		t.Errorf("the border stays on through a switch: %s", one[0])
	}
	if len(resizeCalls(sc)) != 0 {
		t.Errorf("Arbor's pane must not be resized: %v", resizeCalls(sc))
	}
	if err := sc.sb.SetLabel(context.Background(), "agent two"); err != nil {
		t.Fatal(err)
	}
	if err := sc.sb.Size(context.Background(), 35, 30); err != nil || len(resizeCalls(sc)) != 0 {
		t.Errorf("Size after the switch found something to resize: %v %v", err, resizeCalls(sc))
	}
	sc.srv.reload()
	if w := sc.srv.model.PaneW[sc.arbor]; w != 70 {
		t.Errorf("Arbor's pane is %d wide, want 70", w)
	}
	if sc.sb.ShownPane() != sc.multi {
		t.Errorf("shown = %q, want the multi pane", sc.sb.ShownPane())
	}
	// RestoreSize gives back the width from before the FIRST show (the whole 200 columns).
	if err := sc.sb.RestoreSize(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c := resizeCalls(sc); len(c) != 1 || !strings.Contains(c[0], "-x 200") {
		t.Errorf("RestoreSize after a switch: %v", c)
	}
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, PutBack)
	if w := sc.arborWinOpts(); len(w) != 0 {
		t.Errorf("Arbor's window keeps options %v after the last put-back", w)
	}
}

// A switch whose split fails after the first pane went back leaves that pane
// home, nothing shown, and the window as it was.
func TestSwitchWithARefusedSplitLeavesTheFirstPaneBack(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.refuse("split-window")
	if _, err := sc.toggle(sc.multiTarget(), ProgramClaude); err == nil {
		t.Fatal("expected the failed split to be reported")
	}
	sc.srv.refuse("")
	if sc.sb.ShownPane() != "" {
		t.Error("nothing should be shown")
	}
	sc.srv.reload()
	if w := sc.srv.model.win(sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)].Win); w == nil || w.Session != "agent1" {
		t.Error("the first agent pane is not back in its own window")
	}
	if w := sc.arborWinOpts(); len(w) != 0 {
		t.Errorf("Arbor's window keeps options %v", w)
	}
}

// TakeOwnSize says what size the last layout change gave Arbor's pane (nothing
// when it changed nothing), so Arbor can draw at the new size before tmux's
// resize signal reaches it.
func TestTakeOwnSizeIsWhatTheLastSizeSet(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	if _, _, ok := sc.sb.TakeOwnSize(); ok {
		t.Error("a size before any layout change")
	}
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown) // no share known: the 60% split
	if w, h, ok := sc.sb.TakeOwnSize(); !ok || w != 66 || h != 49 {
		t.Errorf("after the split Arbor's pane is %dx%d (%v), want 66x49 (the fake gives a 60%% split no width; a row less for the border)", w, h, ok)
	}
	if _, _, ok := sc.sb.TakeOwnSize(); ok {
		t.Error("the same size was handed out twice")
	}
	if err := sc.sb.Size(context.Background(), 35, 30); err != nil {
		t.Fatal(err)
	}
	if w, h, ok := sc.sb.TakeOwnSize(); !ok || w != 70 || h != 49 {
		t.Errorf("after Size Arbor's pane is %dx%d (%v), want 70x49", w, h, ok)
	}
	if err := sc.sb.Size(context.Background(), 35, 30); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := sc.sb.TakeOwnSize(); ok {
		t.Error("a Size that changed nothing must hand out nothing")
	}
}
