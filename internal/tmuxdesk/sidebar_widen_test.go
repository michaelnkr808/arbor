package tmuxdesk

import (
	"context"
	"strings"
	"testing"
)

// Widen makes Arbor's own pane about 60% of its window while an agent is
// shown, by one resize-pane on Arbor's own pane; Restore puts the width back.
func TestSidebarWidenResizesOnlyArborsPaneAndRestoreGivesTheWidthBack(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	ctx := context.Background()

	// nothing shown: Arbor already has the window, so Widen does nothing
	if err := sc.sb.Widen(ctx); err != nil || sc.srv.ranAny("resize-pane") {
		t.Fatalf("Widen with nothing shown: err %v, calls %v", err, sc.srv.calls())
	}
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.Widen(ctx); err != nil {
		t.Fatal(err)
	}
	if !sc.sb.Widened() {
		t.Fatal("Widen did not remember the old width")
	}
	var resizes []string
	for _, c := range sc.srv.calls() {
		if strings.Contains(c, "resize-pane") {
			resizes = append(resizes, c)
		}
	}
	if len(resizes) != 1 || !strings.Contains(resizes[0], "-t "+sc.arbor) || !strings.Contains(resizes[0], "-x 120") {
		t.Errorf("want one resize-pane of Arbor's pane to 120 (60%% of 200), got %v", resizes)
	}
	if err := sc.sb.Widen(ctx); err != nil || len(resizeCalls(sc)) != 1 {
		t.Error("a second Widen resized again")
	}
	if err := sc.sb.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	calls := resizeCalls(sc)
	if len(calls) != 2 || !strings.Contains(calls[1], "-t "+sc.arbor) || !strings.Contains(calls[1], "-x 66") {
		t.Errorf("Restore must put Arbor's pane back to 66, got %v", calls)
	}
	if sc.sb.Widened() {
		t.Error("still widened after Restore")
	}
	if err := sc.sb.Restore(ctx); err != nil || len(resizeCalls(sc)) != 2 {
		t.Error("Restore with nothing widened resized")
	}
	for _, c := range sc.srv.calls() {
		if strings.Contains(c, "bind-key") || strings.Contains(c, "set-option -g") || strings.Contains(c, "set-option -s") {
			t.Errorf("widening must set no binding or global option: %q", c)
		}
	}
}

// Putting the agent back while widened gives the width back first.
func TestSidebarHideRestoresAWidenedPane(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.Widen(context.Background()); err != nil {
		t.Fatal(err)
	}
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	if sc.sb.Widened() {
		t.Error("the pane is still marked widened after the agent went back")
	}
	if calls := resizeCalls(sc); len(calls) != 1 {
		t.Errorf("want the widen only (Arbor's pane takes the whole window when the stand-in goes), got %v", calls)
	}
}

// With other panes in Arbor's window the widened pane still goes back first.
func TestSidebarHideRestoresAWidenedPaneAmongOtherPanes(t *testing.T) {
	sc := newScene(t)
	sc.srv.addPaneTo(sc.arbor, "vim", 700)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.Widen(context.Background()); err != nil {
		t.Fatal(err)
	}
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	if calls := resizeCalls(sc); len(calls) != 2 {
		t.Errorf("want a widen and a restore, got %v", calls)
	}
}

// A terminal resize while widened must not leave Arbor at the old column count:
// Restore gives back the share of the window.
func TestSidebarRestoreKeepsTheShareWhenTheTerminalWasResized(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.Widen(context.Background()); err != nil {
		t.Fatal(err)
	}
	sc.srv.reload()
	sc.srv.model.WinW = 100 // the terminal got smaller while the pane was wide
	sc.srv.save()
	if err := sc.sb.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := resizeCalls(sc)
	if last := calls[len(calls)-1]; !strings.Contains(last, "-x 33") { // 66 of 200 is 33%
		t.Errorf("Restore after a resize to 100 columns must give 33, got %q", last)
	}
}

func resizeCalls(sc *scene) []string {
	var out []string
	for _, c := range sc.srv.calls() {
		if strings.Contains(c, "resize-pane") {
			out = append(out, c)
		}
	}
	return out
}

// Size gives Arbor's own pane its share of the window while an agent is shown
// (the one screen's list width), by one resize-pane on Arbor's own pane, and
// the width a panel later restores is that share.
func TestSidebarSizeSetsArborsShareAndRestoreKeepsIt(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	ctx := context.Background()
	if err := sc.sb.Size(ctx, 35, 30); err != nil || len(resizeCalls(sc)) != 0 {
		t.Fatalf("Size with nothing shown: err %v, calls %v", err, sc.srv.calls())
	}
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.Size(ctx, 35, 30); err != nil {
		t.Fatal(err)
	}
	calls := resizeCalls(sc)
	if len(calls) != 1 || !strings.Contains(calls[0], "-t "+sc.arbor) || !strings.Contains(calls[0], "-x 70") {
		t.Fatalf("want one resize-pane of Arbor's pane to 70 (35%% of 200), got %v", calls)
	}
	if err := sc.sb.Size(ctx, 35, 30); err != nil || len(resizeCalls(sc)) != 1 {
		t.Error("sizing to the width Arbor already has resized again")
	}
	if err := sc.sb.Widen(ctx); err != nil {
		t.Fatal(err)
	}
	if err := sc.sb.Size(ctx, 20, 30); err != nil || len(resizeCalls(sc)) != 2 {
		t.Error("Size while the pane is widened for a panel must do nothing")
	}
	if err := sc.sb.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	if calls = resizeCalls(sc); len(calls) != 3 || !strings.Contains(calls[2], "-x 70") {
		t.Errorf("Restore must give back the 35%% share (70), got %v", calls)
	}
	// the floor: 20% of 200 is 40, but a 50 column minimum wins; and the agent
	// always keeps its room
	if err := sc.sb.Size(ctx, 20, 50); err != nil {
		t.Fatal(err)
	}
	if calls = resizeCalls(sc); !strings.Contains(calls[len(calls)-1], "-x 50") {
		t.Errorf("a 50 column minimum must win over 20%%, got %q", calls[len(calls)-1])
	}
	if err := sc.sb.Size(ctx, 60, 30); err != nil {
		t.Fatal(err)
	}
	for _, c := range sc.srv.calls() {
		if strings.Contains(c, "bind-key") || strings.Contains(c, "set-option -g") || strings.Contains(c, "set-option -s") {
			t.Errorf("sizing must set no binding or global option: %q", c)
		}
	}
}
