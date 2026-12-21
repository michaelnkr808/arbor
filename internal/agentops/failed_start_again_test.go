package agentops

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// nothingStarted is the answer of a start in tmux that provably started
// nothing (tmux was not found).
func nothingStarted() error {
	return tmuxdesk.NothingStarted(&tmuxdesk.Error{Op: "has-session", Cause: exec.ErrNotFound})
}

func savedRecord(t *testing.T, n *tree.Node) string {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func handRunQue(r *foldRig) AgentEntry {
	e := codexListed("que", r.repo)
	e.Pane, e.PanePID, e.PID = "%88", 8888, 8888
	return e
}

func TestAFailedWThatStartedNothingLeavesAHandRunCodexItsOwnRow(t *testing.T) {
	r, _, b := pausedInTheFolder(t)
	r.h.resumeErrByName = map[string]error{"que": nothingStarted()}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if !b.Paused || !tmuxdesk.StartedNothing(r.h.resumeErrByName["que"]) {
		t.Fatalf("setup: paused %v notice %q", b.Paused, r.h.notice)
	}
	polled(r.h, codexListed("par", r.repo), handRunQue(r))
	syncTimes(r.st, 3)
	if !b.Paused || b.Process.TmuxPane == "%88" {
		t.Fatalf("after a w that started nothing, the hand-run codex under que took the paused record: paused %v pane %q (log %q)", b.Paused, b.Process.TmuxPane, r.h.events)
	}
}

func TestAPollDuringPOnACodexAgentMakesNoSecondRecord(t *testing.T) {
	r, _, _, b, rows := twoInTheFolder(t)
	r.h.restartRows = rows
	r.h.polled = true
	cmd := r.st.StopLikeRestart(rows[1].Key)
	if cmd == nil || !b.Paused {
		t.Fatalf("p did not start: %q", r.h.notice)
	}
	polled(r.h, codexListed("par", r.repo), codexListed("que", r.repo))
	syncTimes(r.st, 1)
	if recs := codexRecordsNamed(r, "que"); len(recs) != 1 {
		for _, x := range recs {
			t.Logf("record %s paused=%v stopped=%v key=%q", x.ID, x.Paused, x.StoppedByRestart, x.LiveKey)
		}
		t.Errorf("%d records of que while p stops it (log %q)", len(recs), r.h.events)
	}
	began := time.Now()
	drain(t, r.st, cmd)
	if !b.StoppedByRestart {
		t.Fatalf("p did not stop que: %q", r.h.notice)
	}
	polled(r.h, codexListed("par", r.repo), codexListed("que", r.repo))
	r.st.SyncClaudeNodes(began)
	if recs := codexRecordsNamed(r, "que"); len(recs) != 1 {
		t.Errorf("%d records of que from a poll that began before p's stop answered", len(recs))
	}
	polled(r.h, codexListed("par", r.repo))
	syncTimes(r.st, 3)
	if recs := codexRecordsNamed(r, "que"); len(recs) != 1 {
		t.Errorf("%d records of que after p", len(recs))
	}
}

func TestAPlainErrorAfterAStartKeepsTheMarkOneRowAndTheNewReport(t *testing.T) {
	r, _, b := pausedInTheFolder(t)
	old, report := b.ReportAs, newReport(t, r)
	r.st.host = &reportingHost{fakeHost: r.h, next: tmuxdesk.Report{Name: report, Key: reportKeys[report]}}
	r.h.duringStart = func() { r.h.ws.DropTurnReport(old) }
	r.h.resumeErrByName = map[string]error{"que": errors.New("tmux did not confirm the restored pane %4 in session que")}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if !b.Paused || b.ReportAs != report || !r.h.ws.HasTurnReport(report) || b.ResumeID != reportedB || !b.ResumeReported {
		t.Fatalf("paused %v as %q (want %q), new kept %v, id %q", b.Paused, b.ReportAs, report, r.h.ws.HasTurnReport(report), b.ResumeID)
	}
	if !r.st.book().startedUnder[b.ID] {
		t.Fatal("a start whose error proves nothing is not noted as started again")
	}
	polled(r.h, codexListed("par", r.repo), resumedListing(r, "que", report))
	syncTimes(r.st, 3)
	if recs := codexRecordsNamed(r, "que"); len(recs) != 1 || b.Paused || b.ReportAs != report || b.ResumeID != reportedB {
		t.Fatalf("%d records; record paused %v as %q id %q (log %q)", len(recs), b.Paused, b.ReportAs, b.ResumeID, r.h.events)
	}
}

func TestALateNewSessionIsAStartThatMayHaveRun(t *testing.T) {
	tmuxBin, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux.sh")
	if err != nil {
		t.Fatal(err)
	}
	claudeBin, err := filepath.Abs("../tmuxdesk/testdata/fake-claude.sh")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_LOG", filepath.Join(t.TempDir(), "calls.log"))
	t.Setenv("FAKE_TMUX_SLOW_NEW", "5")
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin = tmuxBin, claudeBin
	d.Timeout, d.StartTimeout = 5*time.Second, 300*time.Millisecond
	d.Getenv = func(string) string { return "" }
	_, late := d.StartRecorded(context.Background(), tmuxdesk.StartOptions{Name: "slow", Dir: t.TempDir()})
	if late == nil || tmuxdesk.StartedNothing(late) {
		t.Fatalf("a late new-session answered %v, started nothing %v", late, tmuxdesk.StartedNothing(late))
	}

	r, _, b := pausedInTheFolder(t)
	r.h.resumeErrByName = map[string]error{"que": late}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if !b.Paused || !r.st.book().startedUnder[b.ID] {
		t.Fatalf("after a late start: paused %v, noted as started again %v (notice %q)", b.Paused, r.st.book().startedUnder[b.ID], r.h.notice)
	}
}

// TestEveryStartAgainThatFailsLeavesTheRecordAsItWas forces the start of
// each start again (w, p, :restart, R) to fail at its first step that can
// fail, and compares the saved record with the one before. A :restart whose
// stop went through and whose start failed differs only in being paused.
func TestEveryStartAgainThatFailsLeavesTheRecordAsItWas(t *testing.T) {
	paths := []struct {
		name   string
		paused []string
		run    func(t *testing.T) (*foldRig, *tree.Node, string, func())
	}{
		{name: "w", run: func(t *testing.T) (*foldRig, *tree.Node, string, func()) {
			r, _, b := pausedInTheFolder(t)
			before := savedRecord(t, b)
			r.h.resumeErrByName = map[string]error{"que": nothingStarted()}
			return r, b, before, func() {
				r.h.cursor = b.ID
				drain(t, r.st, r.st.PauseOrResume())
			}
		}},
		{name: "p", run: func(t *testing.T) (*foldRig, *tree.Node, string, func()) {
			r, _, _, b, rows := twoInTheFolder(t)
			before := savedRecord(t, b)
			r.h.restartRows = rows
			r.h.polled = true
			r.h.stopErr = errors.New("tmux refused the stop")
			return r, b, before, func() { drain(t, r.st, r.st.StopLikeRestart(rows[1].Key)) }
		}},
		{name: ":restart, stop", run: func(t *testing.T) (*foldRig, *tree.Node, string, func()) {
			r, _, _, b, rows := twoInTheFolder(t)
			before := savedRecord(t, b)
			r.h.restartRows = rows[1:]
			r.h.stopErr = errors.New("tmux refused the stop")
			return r, b, before, func() {
				r.beginRestart(t)
				r.press(t, "y")
			}
		}},
		{name: ":restart, start", paused: []string{"paused", "claude_state"}, run: func(t *testing.T) (*foldRig, *tree.Node, string, func()) {
			r, _, _, b, rows := twoInTheFolder(t)
			before := savedRecord(t, b)
			r.h.restartRows = rows[1:]
			r.h.resumeErrByName = map[string]error{"que": nothingStarted()}
			return r, b, before, func() {
				r.beginRestart(t)
				r.press(t, "y")
			}
		}},
		{name: "R", run: func(t *testing.T) (*foldRig, *tree.Node, string, func()) {
			r, _, _, b, rows := twoInTheFolder(t)
			r.h.restartRows = rows
			r.h.polled = true
			drain(t, r.st, r.st.StopLikeRestart(rows[1].Key))
			if !b.StoppedByRestart {
				t.Fatalf("setup: p did not stop que: %q", r.h.notice)
			}
			before := savedRecord(t, b)
			r.h.restoreErrBy = map[string]error{"que": nothingStarted()}
			return r, b, before, func() {
				r.st.beginRestoreAll()
				if !r.st.RestorePending() {
					t.Fatalf("R offers nothing: %q", r.h.notice)
				}
				drain(t, r.st, r.st.ConfirmKey(keyOf("y")))
			}
		}},
	}
	for _, p := range paths {
		t.Run(p.name, func(t *testing.T) {
			r, b, before, run := p.run(t)
			report := b.ReportAs
			run()
			after := savedRecord(t, b)
			if diff := recordDiff(t, before, after, p.paused); diff != "" {
				t.Errorf("the record changed: %s (notice %q)", diff, r.h.notice)
			}
			if !r.h.ws.HasTurnReport(report) {
				t.Errorf("the report %q its record names is gone", report)
			}
			if r.st.book().startedUnder[b.ID] {
				t.Error("noted as started again")
			}
		})
	}
}

// recordDiff names the fields of the saved records before and after that
// differ, leaving out those named in allowed.
func recordDiff(t *testing.T, before, after string, allowed []string) string {
	t.Helper()
	var a, b map[string]json.RawMessage
	if err := json.Unmarshal([]byte(before), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(after), &b); err != nil {
		t.Fatal(err)
	}
	var out []string
	for k := range merged(a, b) {
		if string(a[k]) != string(b[k]) && !contains(allowed, k) {
			out = append(out, k+": "+string(a[k])+" -> "+string(b[k]))
		}
	}
	return strings.Join(out, "; ")
}

func merged(a, b map[string]json.RawMessage) map[string]bool {
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	return keys
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestAFailedRestartThatStartedNothingLeavesAHandRunCodexItsOwnRow(t *testing.T) {
	r, _, _, b, rows := twoInTheFolder(t)
	r.h.restartRows = rows[1:]
	r.h.resumeErrByName = map[string]error{"que": nothingStarted()}
	r.beginRestart(t)
	r.press(t, "y")
	if !b.Paused {
		t.Fatalf("setup: que not left paused: %q", r.h.notice)
	}
	polled(r.h, codexListed("par", r.repo), handRunQue(r))
	syncTimes(r.st, 3)
	if !b.Paused || b.Process.TmuxPane == "%88" {
		t.Fatalf("after a :restart that started nothing, the hand-run codex under que took the paused record: paused %v pane %q (log %q)", b.Paused, b.Process.TmuxPane, r.h.events)
	}
}

// failingNewSession is the error a real Desk answers for a start whose
// tmux new-session exits 1 after printing pane (none when pane is ""), as
// tmux does when a hook in the person's tmux config fails.
func failingNewSession(t *testing.T, pane string) error {
	t.Helper()
	print := ""
	if pane != "" {
		print = "printf '%s\\t4242\\n' '" + pane + "'; "
	}
	tmuxBin := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\n[ \"$1\" = -u ] && shift\ncase \"$1\" in\n  has-session) exit 1 ;;\n  new-session) " + print + "echo 'set-option: no such session' >&2; exit 1 ;;\nesac\nexit 0\n"
	if err := os.WriteFile(tmuxBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin = tmuxBin, "/bin/sh"
	d.Timeout, d.StartTimeout = 5*time.Second, 5*time.Second
	d.Getenv = func(string) string { return "" }
	_, err := d.StartRecorded(context.Background(), tmuxdesk.StartOptions{Name: "hooked", Dir: t.TempDir()})
	if err == nil {
		t.Fatal("the start answered no error")
	}
	return err
}

func TestAWWhoseNewSessionFailedAfterPrintingItsPaneKeepsTheMarkOneRowAndTheNewReport(t *testing.T) {
	failed := failingNewSession(t, "%7")
	if tmuxdesk.StartedNothing(failed) {
		t.Fatalf("%v read as a start that started nothing", failed)
	}
	r, _, b := pausedInTheFolder(t)
	report := newReport(t, r)
	r.st.host = &reportingHost{fakeHost: r.h, next: tmuxdesk.Report{Name: report, Key: reportKeys[report]}}
	r.h.resumeErrByName = map[string]error{"que": failed}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if !b.Paused || b.ReportAs != report || !r.st.book().startedUnder[b.ID] {
		t.Fatalf("paused %v as %q (want %q), noted as started again %v", b.Paused, b.ReportAs, report, r.st.book().startedUnder[b.ID])
	}
	polled(r.h, codexListed("par", r.repo), resumedListing(r, "que", report))
	syncTimes(r.st, 3)
	if recs := codexRecordsNamed(r, "que"); len(recs) != 1 || b.Paused || b.ReportAs != report || b.ResumeID != reportedB {
		t.Fatalf("%d records; record paused %v as %q id %q (log %q)", len(recs), b.Paused, b.ReportAs, b.ResumeID, r.h.events)
	}
}

func TestAWWhoseNewSessionFailedPrintingNothingStartedNothing(t *testing.T) {
	failed := failingNewSession(t, "")
	if !tmuxdesk.StartedNothing(failed) {
		t.Fatalf("%v not read as a start that started nothing", failed)
	}
	r, _, b := pausedInTheFolder(t)
	before := savedRecord(t, b)
	r.h.resumeErrByName = map[string]error{"que": failed}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if diff := recordDiff(t, before, savedRecord(t, b), nil); diff != "" || r.st.book().startedUnder[b.ID] {
		t.Fatalf("the record changed: %s; noted as started again %v", diff, r.st.book().startedUnder[b.ID])
	}
	polled(r.h, codexListed("par", r.repo), handRunQue(r))
	syncTimes(r.st, 3)
	if !b.Paused || b.Process.TmuxPane == "%88" {
		t.Fatalf("the hand-run codex under que took the paused record: paused %v pane %q", b.Paused, b.Process.TmuxPane)
	}
}
