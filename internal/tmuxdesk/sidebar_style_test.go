package tmuxdesk

import (
	"context"
	"testing"
)

var testLook = BorderLook{Line: "#2c2c2c", Accent: "#aa5500"}

// While an agent is shown the border styles and the label colour come from the
// look, and the window's own styles (the owner's green) come back on put-back.
func TestBorderStylesAreSetOnShowAndRestoredOnPutBack(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.srv.reload()
	m := &sc.srv.model
	m.win(m.Panes[m.paneIdx(sc.arbor)].Win).Opts = map[string]string{"pane-active-border-style": "fg=green"}
	sc.srv.save()
	ctx := context.Background()
	if err := sc.sb.SetBorderLook(ctx, testLook); err != nil {
		t.Fatal(err)
	}
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.sb.SetLabel(ctx, " F  agent1 ")
	w := sc.arborWinOpts()
	if w["pane-border-style"] != "fg=#2c2c2c" || w["pane-active-border-style"] != "fg=#2c2c2c" || w["@arbor-accent"] != "#aa5500" {
		t.Fatalf("window options while shown = %v", w)
	}
	if got := sc.paneOpts(sc.claude)["pane-border-format"]; got != "#{?pane_active,#[fg=#{@arbor-accent}],#[fg=terminal#,dim]}#{@arbor-label}" {
		t.Errorf("label format = %q", got)
	}
	if got, ok := sc.paneOpts(sc.arbor)["pane-border-format"]; !ok || got != "" {
		t.Errorf("Arbor's own format = %q, want blank (the list's title names Arbor)", got)
	}

	// The theme changes while the agent is shown: the borders follow at once.
	if err := sc.sb.SetBorderLook(ctx, BorderLook{Line: "#d0d0d0", Accent: "#005f87"}); err != nil {
		t.Fatal(err)
	}
	w = sc.arborWinOpts()
	if w["pane-border-style"] != "fg=#d0d0d0" || w["pane-active-border-style"] != "fg=#d0d0d0" || w["@arbor-accent"] != "#005f87" {
		t.Fatalf("after a theme change the window options = %v", w)
	}

	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, PutBack)
	w = sc.arborWinOpts()
	if len(w) != 1 || w["pane-active-border-style"] != "fg=green" {
		t.Errorf("the window's own styles did not come back: %v", w)
	}
}

// A window that set no style of its own has none again after the put-back.
func TestBorderStylesAreRemovedWhenTheWindowHadNone(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	ctx := context.Background()
	sc.sb.SetBorderLook(ctx, testLook)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.sb.SetLabel(ctx, " F  agent1 ")
	if sc.arborWinOpts()["pane-border-style"] == "" {
		t.Fatal("no border style while shown")
	}
	if err := sc.sb.Hide(ctx); err != nil {
		t.Fatal(err)
	}
	if w := sc.arborWinOpts(); len(w) != 0 {
		t.Errorf("window keeps options after hide: %v", w)
	}
}
