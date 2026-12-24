package agentops

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var errLateTmux = errors.New("tmux did not answer in time")

func TestAResumeTmuxAnswersLateNeverSaysNotResumed(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	h.restoreErr = tmuxdesk.LateStart(errLateTmux, "keen")
	h.cursor = n.ID
	drain(t, st, st.PauseOrResume())
	if !strings.Contains(h.notice, "it runs, in tmux session keen, though tmux did not say so in time") || strings.Contains(h.notice, "Not re") || strings.Contains(h.notice, "It stays stopped") {
		t.Errorf("notice %q", h.notice)
	}
	if log := strings.Join(h.events, "\n"); strings.Contains(log, "restore failed") || !strings.Contains(log, "it runs, in tmux session keen") {
		t.Errorf("log %q", log)
	}
}

func TestRTakingBackARunningAgentIsLoggedAsThat(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	h.restoreRes = &RestoreResult{Pane: tracking.Pane{Session: "keen", ID: "%9", First: tracking.Proc{PID: 9}}, Running: true}
	h.cursor = n.ID
	drain(t, st, st.PauseOrResume())
	if want := "was running already, in tmux session keen (%9 9): its record follows it, and nothing new was started"; !strings.Contains(strings.Join(h.events, "\n"), want) {
		t.Errorf("log %q", h.events)
	}
	if !strings.Contains(h.notice, "it was running already, so its row follows it and nothing new was started") {
		t.Errorf("notice %q", h.notice)
	}
	if n.StoppedByRestart || n.Process.TmuxPane != "%9" {
		t.Errorf("record %+v", n.Process)
	}
}

func brokenJournal(t *testing.T, h *fakeHost) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(h.ws.Home(), workspace.StartJournalFile), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestRestartStopsNothingWhenItsNewStartCantBeNoted(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	r.h.restartRows = []RestartRow{folderRestartRow(t, r)}
	r.beginRestart(t)
	brokenJournal(t, r.h)
	r.press(t, "y")
	if len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 {
		t.Errorf("stops %v, resumes %v", r.h.stopCalls, r.h.resumes)
	}
	if said := r.h.notice + strings.Join(r.h.events, "\n"); !strings.Contains(said, workspace.StartJournalFile+" can't be written") {
		t.Errorf("notice %q, log %q", r.h.notice, r.h.events)
	}
	if n := r.h.tree.Get(r.parent.ID); n.Paused || n.StoppedByRestart {
		t.Errorf("record %+v", n)
	}
}

func TestAStopThatWillStartAgainChecksItsNotesFirstAndAPlainStopDoesNot(t *testing.T) {
	for _, again := range []bool{true, false} {
		r := newFoldRigMode(t, rigProjectParent)
		row := folderRestartRow(t, r)
		r.h.restartRows, r.h.polled = []RestartRow{row}, true
		brokenJournal(t, r.h)
		if again {
			drain(t, r.st, r.st.StopToStartAgain(row.Key))
			if len(r.h.stopCalls) != 0 || !strings.Contains(r.h.notice, "so nothing was stopped") {
				t.Errorf("stops %v, notice %q", r.h.stopCalls, r.h.notice)
			}
			continue
		}
		drain(t, r.st, r.st.StopLikeRestart(row.Key))
		if want := []string{"par %3 300"}; !reflect.DeepEqual(r.h.stopCalls, want) {
			t.Errorf("a plain stop: %v, notice %q", r.h.stopCalls, r.h.notice)
		}
	}
}

func TestRestartSaysALateStartRuns(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	r.h.restartRows = []RestartRow{folderRestartRow(t, r)}
	r.h.resumeErr = tmuxdesk.LateStart(errLateTmux, "par")
	r.beginRestart(t)
	r.press(t, "y")
	said := r.h.notice + "\n" + strings.Join(r.h.events, "\n")
	if strings.Contains(said, "not started again") || strings.Contains(said, "did not start") || !strings.Contains(said, "it runs, in tmux session par") {
		t.Errorf("notice %q, log %q", r.h.notice, r.h.events)
	}
}
