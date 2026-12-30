package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAStoppedResumeSeenToEndIsNotSaidToHaveMaybeStarted(t *testing.T) {
	st, h, n := adopted(t)
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	h.ws = newWorkspace(t)
	h.endsAtOnce = true
	if h.running == nil {
		h.running = map[int]string{}
	}
	h.running[7777] = "S7777"
	h.duringStart = func() { giveNumberAway(t, h, n.ID, tree.RuntimeClaude) }
	drain(t, st, st.PauseOrResume())
	if !strings.Contains(h.notice, "ended right after it started") || strings.Contains(h.notice, "may have started") {
		t.Errorf("notice %q", h.notice)
	}
}

func TestAResumeWithNoRecordPromisesNoRow(t *testing.T) {
	st, h, n := adopted(t)
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	h.ws = newWorkspace(t)
	h.duringStart = func() { giveNumberAway(t, h, n.ID, tree.RuntimeClaude) }
	drain(t, st, st.PauseOrResume())
	if all := said(h); !strings.Contains(all, "record was removed") || strings.Contains(all, "row of its own") {
		t.Errorf("said %q", all)
	}
}
