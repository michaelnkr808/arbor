package tmuxdesk

import (
	"context"
	"strings"
	"testing"
)

func TestQuitStartedTypesNothingUnlessTheProgramIsIdleAtAnEmptyBox(t *testing.T) {
	for mode, why := range map[string]string{
		"ask":   "Arbor did not type /exit: it is asking a question",
		"busy":  "Arbor did not type /exit: it is working",
		"draft": "Arbor did not type /exit: something is already typed in its input box",
	} {
		r := newQuitRig(t, mode)
		out, try, err := r.d.QuitStarted(context.Background(), "kid", r.pane, r.pid, agyQuit)
		if err != nil || out != Stopped || try.Entered || try.Quit || try.Why != why {
			t.Errorf("%s: %v %+v %v, want why %q", mode, out, try, err, why)
		}
		if got := r.entered(); got != "" {
			t.Errorf("%s: keys reached the program: %q", mode, got)
		}
	}
}

func TestQuitStartedTypesNothingIntoAPaneInCopyMode(t *testing.T) {
	r := newQuitRig(t, "")
	r.run("copy-mode", "-t", r.pane)
	if got := strings.TrimSpace(r.run("display-message", "-p", "-t", r.pane, "#{pane_in_mode}")); got != "1" {
		t.Fatalf("pane_in_mode %q", got)
	}
	out, try, err := r.d.QuitStarted(context.Background(), "kid", r.pane, r.pid, agyQuit)
	if err != nil || out != Stopped || try.Entered || try.Why != "Arbor did not type /exit: its pane is in copy mode" {
		t.Fatalf("%v %+v %v", out, try, err)
	}
	if got := r.entered(); got != "" {
		t.Errorf("keys reached the program: %q", got)
	}
}

func TestQuitReadyReadsAntigravitysScreen(t *testing.T) {
	rule := strings.Repeat("─", 60)
	idle := "Antigravity CLI\n" + rule + "\n> Auto mode: edits & safe commands auto-approved (shift+tab to cycle)\n" + rule + "\n? for shortcuts            auto · model · high\n"
	if why := quitReady(idle, agyQuit); why != "" {
		t.Errorf("idle: %q", why)
	}
	slash := strings.Replace(idle, "> Auto mode: edits & safe commands auto-approved (shift+tab to cycle)", "> /review", 1)
	if why := quitReady(slash, agyQuit); why != "something is already typed in its input box" {
		t.Errorf("a draft that starts with /: %q", why)
	}
	scrolled := strings.Replace(idle, "Antigravity CLI\n"+rule+"\n", "", 1)
	if why := quitReady(scrolled, agyQuit); why != "its input box is not on screen" {
		t.Errorf("a box without its top: %q", why)
	}
}
