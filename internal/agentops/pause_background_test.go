package agentops

import (
	"strings"
	"testing"
)

func TestWRefusesAnAgentWithABackgroundCommandRunning(t *testing.T) {
	cases := map[string]struct {
		cmds []string
		why  string
		want string
	}{
		"one":   {cmds: []string{"sleep"}, want: "a background command is still running (sleep)"},
		"two":   {cmds: []string{"npm", "sleep"}, want: "2 background commands are still running (npm, sleep)"},
		"blind": {why: "can't check", want: "Arbor can't check its background commands"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newFoldRig(t, true)
			r.h.bgCommands = map[int][]string{4242: c.cmds}
			r.h.bgWhy = map[int]string{4242: c.why}
			r.pause(t)
			if r.st.AgentFoldOpen() || len(r.h.stopCalls) != 0 || r.h.tree.Get(r.child.ID).Paused {
				t.Fatalf("w went on: open %v stops %v", r.st.AgentFoldOpen(), r.h.stopCalls)
			}
			if !strings.HasPrefix(r.h.notice, "Not paused: ") || !strings.HasSuffix(r.h.notice, ": "+c.want) {
				t.Errorf("notice = %q", r.h.notice)
			}
		})
	}
}

func TestWRefusesAtYWhenACommandStartedAfterTheQuestion(t *testing.T) {
	r := newFoldRig(t, true)
	r.pause(t)
	if !r.st.AgentFoldOpen() {
		t.Fatalf("no question: %q", r.h.notice)
	}
	r.h.bgCommands = map[int][]string{4242: {"npm"}}
	r.press(t, "y")
	if len(r.h.stopCalls) != 0 || r.h.tree.Get(r.child.ID).Paused || r.st.AgentFoldOpen() {
		t.Errorf("the stop went on: %v", r.h.stopCalls)
	}
	if !strings.Contains(r.h.notice, "Not paused: ") || !strings.Contains(r.h.notice, "a background command is still running (npm)") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestAProjectsPauseOfAnAgentWithABackgroundCommandStopsNothing(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.bgCommands = map[int][]string{4242: {"sleep"}}
	r.h.cursor = r.child.ID
	cmd, started := r.st.PauseRunning()
	if cmd != nil || started || len(r.h.stopCalls) != 0 {
		t.Fatalf("started %v stops %v", started, r.h.stopCalls)
	}
	if !strings.Contains(r.h.notice, "Not paused: ") || !strings.Contains(r.h.notice, "a background command is still running (sleep)") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestWOnAnAdoptedAgentWithABackgroundCommandAsksNothing(t *testing.T) {
	st, h, _ := adopted(t)
	h.bgCommands = map[int][]string{4242: {"sleep"}}
	drain(t, st, st.PauseOrResume())
	if st.StopPending() || len(h.outsideStops) != 0 {
		t.Fatalf("asked or stopped: %v", h.outsideStops)
	}
	if !strings.Contains(h.notice, "Not paused: ") || !strings.Contains(h.notice, "a background command is still running (sleep)") {
		t.Errorf("notice = %q", h.notice)
	}
}

func TestYOnAnAdoptedAgentRefusesWhenACommandStartedAfterTheQuestion(t *testing.T) {
	st, h, _ := adopted(t)
	drain(t, st, st.PauseOrResume())
	if !st.StopPending() {
		t.Fatalf("no question: %q", h.notice)
	}
	h.bgCommands = map[int][]string{4242: {"npm"}}
	drain(t, st, st.StopKey(keyOf("y")))
	if len(h.outsideStops) != 0 {
		t.Fatalf("stopped: %v", h.outsideStops)
	}
	if !strings.Contains(h.notice, "a background command is still running (npm)") {
		t.Errorf("notice = %q", h.notice)
	}
}

func TestWReadsTheAgentsOwnProcessWhenAWrapperHoldsThePane(t *testing.T) {
	r := newFoldRig(t, true)
	r.child.Process.AgentPID = 5555
	r.h.bgCommands = map[int][]string{5555: {"sleep"}}
	r.pause(t)
	if r.st.AgentFoldOpen() || len(r.h.stopCalls) != 0 {
		t.Fatalf("w went on: open %v stops %v", r.st.AgentFoldOpen(), r.h.stopCalls)
	}
	if !strings.Contains(r.h.notice, "Not paused: ") || !strings.Contains(r.h.notice, "a background command is still running (sleep)") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestWAtYReadsTheAgentsOwnProcessWhenAWrapperHoldsThePane(t *testing.T) {
	r := newFoldRig(t, true)
	r.child.Process.AgentPID = 5555
	r.pause(t)
	if !r.st.AgentFoldOpen() {
		t.Fatalf("no question: %q", r.h.notice)
	}
	r.h.bgCommands = map[int][]string{5555: {"npm"}}
	r.press(t, "y")
	if len(r.h.stopCalls) != 0 || r.h.tree.Get(r.child.ID).Paused {
		t.Errorf("the stop went on: %v", r.h.stopCalls)
	}
	if !strings.Contains(r.h.notice, "a background command is still running (npm)") {
		t.Errorf("notice = %q", r.h.notice)
	}
}
