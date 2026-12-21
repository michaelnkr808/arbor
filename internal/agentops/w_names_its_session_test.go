package agentops

import (
	"strings"
	"testing"
)

func TestWResumeThatLandsUnderAnotherNameSaysItsName(t *testing.T) {
	for _, fresh := range []bool{false, true} {
		r := newFoldRig(t, true)
		r.paused(t)
		r.h.resumeSessionByName = map[string]string{"add-b": "add-b-2"}
		r.h.resumeFresh = fresh
		r.pause(t)
		if !strings.Contains(r.h.notice, "as add-b-2 (the name add-b is taken)") {
			t.Errorf("fresh %v: notice %q does not name add-b-2", fresh, r.h.notice)
		}
	}
}

func TestWResumeUnderItsOwnNameAddsNoName(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.pause(t)
	if strings.Contains(r.h.notice, " as ") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestWResumeSaysTheReasonTheViewGives(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.resumeSessionByName = map[string]string{"add-b": "add-b-2"}
	r.h.startNotes = map[string]string{"add-b-2": "a tmux session named add-b is already there"}
	r.pause(t)
	if !strings.Contains(r.h.notice, "in its worktree as add-b-2 (a tmux session named add-b is already there), continuing its own conversation") {
		t.Errorf("notice %q", r.h.notice)
	}
}
