package tmuxdesk

import (
	"context"
	"strings"
	"testing"
)

// paneOpts is the options the fake server holds for a pane.
func (sc *scene) paneOpts(pane string) map[string]string {
	sc.srv.reload()
	return sc.srv.model.Panes[sc.srv.model.paneIdx(pane)].Opts
}

// arborWinOpts is the options the fake server holds for Arbor's window.
func (sc *scene) arborWinOpts() map[string]string {
	sc.srv.reload()
	m := &sc.srv.model
	return m.win(m.Panes[m.paneIdx(sc.arbor)].Win).Opts
}

func (sc *scene) hasBorderLabel(pane string) bool {
	o := sc.paneOpts(pane)
	return o["@arbor-label"] != "" || o["pane-border-format"] != ""
}

func TestTheBorderLabelIsSetOnTheShownPaneAndClearedWhenItIsSwappedOut(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	if err := sc.sb.SetLabel(context.Background(), " F  agent1 "); err != nil {
		t.Fatal(err)
	}
	o := sc.paneOpts(sc.claude)
	if o["@arbor-label"] != " F  agent1 " || o["pane-border-format"] != "#{@arbor-label}" {
		t.Fatalf("border options on the shown pane = %v", o)
	}
	if w := sc.arborWinOpts(); w["pane-border-status"] != "top" {
		t.Errorf("Arbor's window options = %v, want a top border line while a label shows", w)
	}
	// Arbor's own pane gets a blank border text (set, so tmux's default pane
	// title does not show): the list's box title already names Arbor.
	if v, ok := sc.paneOpts(sc.arbor)["pane-border-format"]; !ok || v != "" {
		t.Errorf("Arbor's own pane should have a blank border text: %v", sc.paneOpts(sc.arbor))
	}

	// Another agent is swapped in: the first one's label goes, and the new one
	// has none until it is set.
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, Switched)
	if sc.hasBorderLabel(sc.claude) {
		t.Errorf("swapped-out pane keeps its border label: %v", sc.paneOpts(sc.claude))
	}
	if sc.hasBorderLabel(sc.multi) {
		t.Errorf("new pane has a label nobody set: %v", sc.paneOpts(sc.multi))
	}
	if err := sc.sb.SetLabel(context.Background(), " J  multi "); err != nil {
		t.Fatal(err)
	}
	if sc.paneOpts(sc.multi)["@arbor-label"] != " J  multi " {
		t.Error("second label not set")
	}

	// Put back by the same key, and by Hide: the label goes either way, and
	// the window is as it was.
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, PutBack)
	if sc.hasBorderLabel(sc.multi) {
		t.Errorf("put-back pane keeps its label: %v", sc.paneOpts(sc.multi))
	}
	if w := sc.arborWinOpts(); len(w) != 0 {
		t.Errorf("Arbor's window keeps options after the put-back: %v", w)
	}
	if sc.hasBorderLabel(sc.arbor) {
		t.Errorf("Arbor's own pane keeps its border text: %v", sc.paneOpts(sc.arbor))
	}
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.sb.SetLabel(context.Background(), " F  agent1 ")
	if err := sc.sb.Hide(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sc.hasBorderLabel(sc.claude) || len(sc.arborWinOpts()) != 0 {
		t.Errorf("hidden pane keeps its label: %v / window %v", sc.paneOpts(sc.claude), sc.arborWinOpts())
	}
}

func TestTheWindowsOwnBorderSettingComesBackAsItWas(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.srv.reload()
	m := &sc.srv.model
	m.win(m.Panes[m.paneIdx(sc.arbor)].Win).Opts = map[string]string{"pane-border-status": "bottom"}
	sc.srv.save()
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.sb.SetLabel(context.Background(), " F  agent1 ")
	if w := sc.arborWinOpts(); w["pane-border-status"] != "top" {
		t.Fatalf("window options while shown = %v", w)
	}
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	if w := sc.arborWinOpts(); len(w) != 1 || w["pane-border-status"] != "bottom" {
		t.Errorf("the window's own setting did not come back: %v", w)
	}
}

func TestACrashedArborsBorderLabelIsClearedWhenArborStarts(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.sb.SetLabel(context.Background(), " F  agent1 ")
	// A new Arbor (nothing remembered) starts in the same window.
	sc.sb = NewSidebar(sc.d)
	sc.sb.OwnPID = func() int { return 4242 }
	if _, err := sc.sb.RestoreMarked(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sc.hasBorderLabel(sc.claude) || len(sc.arborWinOpts()) != 0 {
		t.Errorf("a crash left a border label: %v / window %v", sc.paneOpts(sc.claude), sc.arborWinOpts())
	}
}

func TestTheBorderLabelTouchesOnlyArborsOwnPanesAndWindow(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.sb.SetLabel(context.Background(), " F  a ")
	mustToggle(t, sc, sc.multiTarget(), ProgramClaude, Switched)
	sc.srv.reload()
	arborWin := sc.srv.model.Panes[sc.srv.model.paneIdx(sc.arbor)].Win
	n := 0
	for _, c := range sc.srv.calls() {
		if !strings.HasPrefix(c, "set-option") || !strings.Contains(c, "border") && !strings.Contains(c, "@arbor-label") {
			continue
		}
		n++
		f := strings.Fields(c)
		has := func(flag string) bool {
			for _, a := range f {
				if a == flag {
					return true
				}
			}
			return false
		}
		if has("-g") || has("-s") {
			t.Errorf("a border option call on the server or a session: %s", c)
		}
		switch {
		case has("-w"):
			if !strings.Contains(c, "-t "+arborWin+" ") {
				t.Errorf("a window option set on a window that is not Arbor's: %s", c)
			}
		case has("-p"):
			if !strings.Contains(c, "-t %") {
				t.Errorf("a pane option call not aimed at a pane id: %s", c)
			}
		default:
			t.Errorf("a border option call with no pane or window scope: %s", c)
		}
	}
	if n == 0 {
		t.Error("no border option calls were seen")
	}
}

func TestSetLabelWithNothingShownIsAnError(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	if err := sc.sb.SetLabel(context.Background(), "x"); err == nil {
		t.Error("labelled a pane when nothing is shown")
	}
}
