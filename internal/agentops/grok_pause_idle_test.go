package agentops

import (
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type grokIdleHost struct {
	*quittingHost
	answers []string
	checks  int
}

func (h *grokIdleHost) QuitBlocked(_ context.Context, session, pane string, pid int, q programs.Quit) string {
	h.checks++
	if !q.OnlyIdle {
		return "not asked as a quit that waits for idle"
	}
	if h.checks > len(h.answers) {
		return h.answers[len(h.answers)-1]
	}
	return h.answers[h.checks-1]
}

func grokPauseRig(t *testing.T, answers ...string) (*foldRig, *grokIdleHost) {
	t.Helper()
	r := newFoldRig(t, true)
	r.child.AgentRuntime, r.child.ResumeID = "grok", "6f1e2d3c-1111-4abc-8def-0123456789ab"
	r.child.ClaudeID, r.child.LiveKey = "add-b", "grok:add-b"
	r.h.sources = map[string]SideSource{"grok:add-b": {Folder: r.cwt, ListedPane: "%5"}}
	h := &grokIdleHost{quittingHost: &quittingHost{fakeHost: r.h}, answers: answers}
	r.st.host = h
	return r, h
}

func TestWLeavesAGrokBuildAgentAsItWasWhenItIsNotSeenIdleAtTheQuestion(t *testing.T) {
	for _, why := range []string{"it is working", "Arbor can't read Grok Build's screen as idle", "Grok Build's box is not focused"} {
		r, h := grokPauseRig(t, why)
		r.pause(t)
		if r.st.AgentFoldOpen() || h.checks != 1 || len(h.quits) != 0 || len(r.h.stopCalls) != 0 || r.h.tree.Get(r.child.ID).Paused {
			t.Fatalf("%s: open %v checks %d quits %v stops %v", why, r.st.AgentFoldOpen(), h.checks, h.quits, r.h.stopCalls)
		}
		if want := "Not paused: add-b: " + why + "; Arbor left it as it was"; !strings.Contains(r.h.notice, why+"; Arbor left it as it was") || !strings.HasPrefix(r.h.notice, "Not paused: ") {
			t.Errorf("%s: notice %q, want %q", why, r.h.notice, want)
		}
	}
}

func TestWLeavesAGrokBuildAgentAsItWasWhenItStartedWorkingAfterTheQuestion(t *testing.T) {
	r, h := grokPauseRig(t, "", "it is working")
	r.pause(t)
	if !r.st.AgentFoldOpen() {
		t.Fatalf("no question: %q", r.h.notice)
	}
	r.press(t, "y")
	if h.checks != 2 || len(h.quits) != 0 || len(r.h.stopCalls) != 0 || r.h.tree.Get(r.child.ID).Paused || r.st.AgentFoldOpen() {
		t.Fatalf("checks %d quits %v stops %v", h.checks, h.quits, r.h.stopCalls)
	}
	if !strings.HasPrefix(r.h.notice, "Not paused: ") || !strings.Contains(r.h.notice, "it is working; Arbor left it as it was") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestWLeavesAGrokBuildAgentAsItWasWhenItIsNotIdleAtTheStop(t *testing.T) {
	r, h := grokPauseRig(t, "", "", "it has a draft in its box")
	r.pause(t)
	r.press(t, "y")
	if h.checks != 3 || len(h.quits) != 0 || len(r.h.stopCalls) != 0 || r.h.tree.Get(r.child.ID).Paused {
		t.Fatalf("checks %d quits %v stops %v notice %q", h.checks, h.quits, r.h.stopCalls, r.h.notice)
	}
	if !strings.Contains(r.h.notice, "Not paused: ") || !strings.Contains(r.h.notice, "it has a draft in its box; Arbor left it as it was") || !strings.Contains(r.h.notice, "nothing was stopped") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestWPausesAGrokBuildAgentSeenIdleWithItsOwnExit(t *testing.T) {
	r, h := grokPauseRig(t, "")
	r.paused(t)
	if h.checks != 3 || len(h.quits) != 1 || h.quits[0].quit.Typed != "/exit" || len(r.h.stopCalls) != 0 {
		t.Errorf("checks %d quits %v stops %v", h.checks, h.quits, r.h.stopCalls)
	}
}

func TestOnlyAQuitThatWaitsForIdleIsCheckedByW(t *testing.T) {
	for _, k := range programs.All() {
		if k.Quit().OnlyIdle != (k.IsGrok() || k.IsMuse()) {
			t.Errorf("%s: OnlyIdle %v", k.Name, k.Quit().OnlyIdle)
		}
	}
	r := newFoldRig(t, true)
	c := ocChecking(r, "it is working")
	r.paused(t)
	if c.checks != 0 {
		t.Errorf("an OpenCode pause was checked for idle %d times", c.checks)
	}
}
