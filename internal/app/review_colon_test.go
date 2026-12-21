package app

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/review"
)

func runningReviewEnv(t *testing.T) (*reviewEnv, int, chan []tea.Msg) {
	t.Helper()
	e := newReviewEnv(t)
	pidFile := filepath.Join(filepath.Dir(e.log), "codex.pid")
	t.Setenv("FAKE_CODEX_PIDFILE", pidFile)
	e.openPicker(t)
	e.pick(t, "Reviewer")
	cmd := pressCmd(e.m, "enter")
	done := make(chan []tea.Msg, 1)
	go func() { done <- messages(cmd) }()
	pid := waitForPID(t, pidFile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if e.m.review == nil || e.m.review.Phase != review.Running {
		t.Fatalf("the review is not running; notice %q", e.m.notice)
	}
	return e, pid, done
}

func waitGone(t *testing.T, pid int) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
	}
	t.Errorf("process %d is still running", pid)
}

func TestColonQuitTypedOnARunningReviewQuitsAndStopsTheRun(t *testing.T) {
	t.Cleanup(procgroup.ReopenForTest)
	e, pid, _ := runningReviewEnv(t)
	quit := false
	for _, msg := range messages(command(e.m, "quit")) {
		if _, ok := msg.(tea.QuitMsg); ok {
			quit = true
		}
	}
	if !quit {
		t.Errorf(":quit did not quit; notice %q", e.m.notice)
	}
	if strings.Contains(e.m.notice, "Review cancelled") || strings.Contains(e.m.notice, "Fold") {
		t.Errorf(":quit was read as single keys; notice %q", e.m.notice)
	}
	waitGone(t, pid)
}

func TestKeysAloneOnARunningReviewStillCancelIt(t *testing.T) {
	for _, k := range []string{"q", "esc", "x"} {
		e, pid, _ := runningReviewEnv(t)
		press(e.m, k)
		if e.m.review != nil || !strings.Contains(e.m.notice, "cancelled") {
			t.Errorf("%s: review %v, notice %q", k, e.m.review, e.m.notice)
		}
		waitGone(t, pid)
	}
}

func TestOtherCommandsOnARunningReviewAreRefusedAndKeepTheReview(t *testing.T) {
	e, _, _ := runningReviewEnv(t)
	for _, word := range []string{"close", "guide", "usage", "lead", "review"} {
		command(e.m, word)
		if e.m.review == nil || e.m.review.Phase != review.Running {
			t.Fatalf(":%s left the review: %v", word, e.m.review)
		}
		if e.m.oneOverlayOpen() || !strings.Contains(e.m.notice, "Esc cancels the review") {
			t.Errorf(":%s: notice %q, overlay open %v", word, e.m.notice, e.m.oneOverlayOpen())
		}
	}
}

func TestColonInTheCommandLineIsText(t *testing.T) {
	e, _, _ := runningReviewEnv(t)
	pressK(e.m, ":")
	if !e.m.line.open() {
		t.Fatal(": did not open the command line on the review screen")
	}
	typeText(e.m, "a:b")
	if e.m.line.text != "a:b" {
		t.Errorf("the line holds %q", e.m.line.text)
	}
	press(e.m, "esc")
	if e.m.line.open() || e.m.review == nil {
		t.Errorf("Esc: line open %v, review %v", e.m.line.open(), e.m.review)
	}
}

func TestColonQuitTypedAtThePostQuestionQuitsWithoutPosting(t *testing.T) {
	t.Cleanup(procgroup.ReopenForTest)
	e := newReviewEnv(t)
	t.Setenv("FAKE_GH_VIEW", `{"number":7,"state":"OPEN","url":"https://github.com/acme/widgets/pull/7"}`)
	e.openPicker(t)
	e.runReview(t, "Quick")
	feed(e.m, pressCmd(e.m, "p"))
	if e.m.review.Asking != 7 {
		t.Fatalf("the question was not asked: %d", e.m.review.Asking)
	}
	callsBefore := len(e.ghCalls(t))
	rowsBefore := e.m.agents.NextUpRows()

	pressK(e.m, ":")
	if !e.m.line.open() || e.m.review == nil || e.m.review.Asking != 7 {
		t.Fatalf("line open %v, asking %d", e.m.line.open(), e.m.review.Asking)
	}
	press(e.m, "esc")
	if e.m.line.open() || e.m.review == nil || e.m.review.Asking != 7 {
		t.Fatalf("Esc on the line: open %v, asking %d", e.m.line.open(), e.m.review.Asking)
	}

	command(e.m, "close")
	if e.m.review == nil || e.m.review.Asking != 7 || !strings.Contains(e.m.notice, "review") {
		t.Errorf(":close at the question: asking %d, notice %q", e.m.review.Asking, e.m.notice)
	}

	quit := false
	for _, msg := range messages(command(e.m, "quit")) {
		if _, ok := msg.(tea.QuitMsg); ok {
			quit = true
		}
	}
	if !quit {
		t.Errorf(":quit at the question did not quit; notice %q", e.m.notice)
	}
	if e.m.review != nil && e.m.review.Note == "Not posted" {
		t.Error(":quit was taken as no")
	}
	if len(e.ghCalls(t)) != callsBefore {
		t.Errorf("gh was called: %q", e.ghCalls(t))
	}
	if strings.Contains(e.m.notice, "Fold") || len(e.m.agents.NextUpRows()) != len(rowsBefore) {
		t.Errorf("the list was touched: notice %q", e.m.notice)
	}
}
