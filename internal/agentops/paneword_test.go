package agentops

import (
	"testing"
)

func TestDWhileAResumeRunsSaysItIsResuming(t *testing.T) {
	r := newFoldRig(t, true)
	r.pause(t)
	r.press(t, "y")
	r.h.cursor = r.child.ID
	if cmd := r.st.PauseOrResume(); cmd == nil || !r.st.AgentFoldOpen() {
		t.Fatalf("no resume under way: %q", r.h.notice)
	}
	if cmd := r.st.BeginDeleteAgent(); cmd != nil || r.st.StopPending() {
		t.Fatalf("d went on during a resume: %q", r.h.notice)
	}
	if want := "branch: add b is still resuming; try again in a moment"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
}

func TestDWhileAPaneIsOpenStillSaysSo(t *testing.T) {
	r := newFoldRig(t, true)
	r.pause(t)
	r.h.cursor = r.child.ID
	r.st.BeginDeleteAgent()
	if want := "A pane is already open"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
}

func TestEveryKeyNamesTheStepThatIsStillRunning(t *testing.T) {
	const pane = "A pane is already open"
	states := []struct {
		name string
		fold agentFold
		want string
		keys string
	}{
		{"resuming", agentFold{Phase: foldWorking, Mode: modeResume}, "kid is still resuming; try again in a moment", ""},
		{"pausing", agentFold{Phase: foldWorking, Mode: modePause}, "kid is still pausing; try again in a moment", ""},
		{"shipping", agentFold{Phase: foldWorking, Mode: modeShip}, "kid is still shipping; try again in a moment", ""},
		{"folding", agentFold{Phase: foldWorking, Mode: modeFold}, "kid is still folding; try again in a moment", ""},
		{"a question is open", agentFold{Phase: foldReady, Mode: modeShip}, pane, " (Esc closes it)"},
		{"restart's pane", agentFold{Phase: foldWorking, Mode: modeRestartAll}, pane, " (Esc closes it)"},
	}
	for _, s := range states {
		t.Run(s.name, func(t *testing.T) {
			r, row, _ := keysRig(t)
			open := func() {
				f := s.fold
				f.Plan.ChildName = "kid"
				r.st.fold = &f
				r.h.notice = ""
			}
			open()
			r.st.PauseOrResume()
			if r.h.notice != s.want {
				t.Errorf("w: %q, want %q", r.h.notice, s.want)
			}
			open()
			r.st.BeginShip()
			if r.h.notice != s.want {
				t.Errorf("P: %q, want %q", r.h.notice, s.want)
			}
			open()
			if cmd, started := r.st.PauseRunning(); cmd != nil || started || r.h.notice != s.want {
				t.Errorf("pause: cmd %v started %v notice %q", cmd, started, r.h.notice)
			}
			open()
			r.st.BeginRestartOne(row.Key)
			if r.h.notice != s.want {
				t.Errorf(":restart NAME: %q, want %q", r.h.notice, s.want)
			}
			open()
			_, _, refuse := r.st.PlanRestartKeys([]string{row.Key})
			if want := s.want + s.keys + "; nothing was asked"; refuse != want {
				t.Errorf("restart keys: %q, want %q", refuse, want)
			}
		})
	}
}
