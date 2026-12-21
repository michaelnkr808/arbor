package agentops

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func museQuitting(r *foldRig, blocked string) *checkingHost {
	museChild(r)
	c := &checkingHost{quittingHost: &quittingHost{fakeHost: r.h}, blocked: blocked}
	r.st.host = c
	return c
}

func TestWStopsAMuseCodeAgentWithItsOwnExit(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	c := museQuitting(r, "")
	museRan(t, data, r.cwt, museSession, 4242, time.Minute)
	polled(r.h, museListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	r.paused(t)
	if c.checks != 3 || len(c.quits) != 1 || c.quits[0].quit.Typed != "/exit" || len(r.h.stopCalls) != 0 {
		t.Errorf("checks %d quits %v stops %v", c.checks, c.quits, r.h.stopCalls)
	}
	r.pause(t)
	if want := []resumeCall{{museRuntime, museSession, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
}

func TestWLeavesAMuseCodeAgentAsItWasWhenItsScreenIsNotIdle(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	c := museQuitting(r, "Arbor can't read its screen as idle at its input box")
	museRan(t, data, r.cwt, museSession, 4242, time.Minute)
	polled(r.h, museListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	r.pause(t)
	r.press(t, "y")
	if c.checks != 1 || len(c.quits) != 0 || len(r.h.stopCalls) != 0 {
		t.Errorf("checks %d quits %v stops %v", c.checks, c.quits, r.h.stopCalls)
	}
	if !strings.Contains(r.h.notice, "Arbor can't read its screen as idle at its input box; Arbor left it as it was") {
		t.Errorf("notice %q", r.h.notice)
	}
	if n := r.h.tree.Get(r.child.ID); n.Paused {
		t.Errorf("record %+v", n)
	}
}

func TestRestartStopsAMuseCodeAgentWithItsOwnExit(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	c := museQuitting(r, "")
	r.child.ResumeID = museSession
	museRan(t, data, r.cwt, museSession, 4242, time.Minute)
	r.h.restartRows = []RestartRow{museRestartRow(r)}
	r.beginRestart(t)
	r.press(t, "y")
	if len(c.quits) != 1 || c.quits[0].quit.Typed != "/exit" || len(r.h.stopCalls) != 0 {
		t.Errorf("quits %v stops %v", c.quits, r.h.stopCalls)
	}
	if want := []resumeCall{{museRuntime, museSession, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
}
