package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAStartAgainThatStartedNothingKeepsTheReportItsLastStartGave(t *testing.T) {
	d, _, _ := reportDesk(t, false)
	ws := workspace.Open(d.ReportHome)
	old, oldKey, err := workspace.NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.OpenTurnReport(old, oldKey); err != nil {
		t.Fatal(err)
	}
	d.TmuxBin = filepath.Join(t.TempDir(), "no-tmux")
	told := Report{Name: "before"}
	ctx := WithReportSink(WithOldReport(WithReported(context.Background(), "t-1"), old), &told)
	_, _, err = d.RestoreRecorded(ctx, StartOptions{Program: ProgramCodex, Name: "cn", Dir: t.TempDir(), Resume: "t-1", ProjectID: "p1"}, 0)
	if err == nil || !StartedNothing(err) {
		t.Fatalf("the start answered %v, started nothing %v", err, StartedNothing(err))
	}
	if !ws.HasTurnReport(old) {
		t.Error("a start that started nothing removed the report its last start gave")
	}
	if told != (Report{}) {
		t.Errorf("the start's answer told %+v for a start that started nothing", told)
	}
	entries, err := os.ReadDir(filepath.Join(d.ReportHome, workspace.TurnReportDir))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("%d report files, want only the last start's", len(entries))
	}
}

// oldAndNewReport makes the report a start's last start gave, in the Desk's
// home, and a context that names it for the next start, whose answer goes
// in told.
func oldAndNewReport(t *testing.T, d *Desk, told *Report) (string, context.Context) {
	t.Helper()
	old, oldKey, err := workspace.NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.Open(d.ReportHome).OpenTurnReport(old, oldKey); err != nil {
		t.Fatal(err)
	}
	return old, WithReportSink(WithOldReport(WithReported(context.Background(), "t-1"), old), told)
}

func TestAStartAgainWhosePaneTmuxDidNotConfirmKeepsBothReports(t *testing.T) {
	d, run, _ := reportDesk(t, false)
	dir := t.TempDir()
	bareShellSession(t, run, "cq", dir)
	restoreAfterRespawn = func() { run("rename-session", "-t", "=cq", "cq-moved") }
	t.Cleanup(func() { restoreAfterRespawn = nil })
	var told Report
	old, ctx := oldAndNewReport(t, d, &told)
	_, _, err := d.RestoreRecorded(ctx, StartOptions{Program: ProgramCodex, Name: "cq", Dir: dir, Resume: "t-1", ProjectID: "p1"}, 0)
	if err == nil || StartedNothing(err) {
		t.Fatalf("the start answered %v, started nothing %v", err, StartedNothing(err))
	}
	ws := workspace.Open(d.ReportHome)
	if told.Name == "" || !ws.HasTurnReport(told.Name) {
		t.Errorf("the report of a start that ran is gone: told %+v", told)
	}
	if !ws.HasTurnReport(old) {
		t.Error("the last start's report is gone before the answer chose")
	}
}

func TestALateNewSessionKeepsBothReports(t *testing.T) {
	d, _, _ := reportDesk(t, false)
	tmuxBin, err := filepath.Abs("testdata/fake-tmux.sh")
	if err != nil {
		t.Fatal(err)
	}
	d.TmuxBin, d.Socket, d.StartTimeout = tmuxBin, "", 300*time.Millisecond
	t.Setenv("FAKE_TMUX_LOG", filepath.Join(t.TempDir(), "calls.log"))
	t.Setenv("FAKE_TMUX_SLOW_NEW", "5")
	var told Report
	old, ctx := oldAndNewReport(t, d, &told)
	_, err = d.StartRecorded(ctx, StartOptions{Program: ProgramCodex, Name: "cl", Dir: t.TempDir(), ProjectID: "p1"})
	if err == nil || StartedNothing(err) || !StartMayHaveRun(err) {
		t.Fatalf("a late new-session answered %v, started nothing %v", err, StartedNothing(err))
	}
	ws := workspace.Open(d.ReportHome)
	if told.Name == "" || !ws.HasTurnReport(told.Name) || !ws.HasTurnReport(old) {
		t.Errorf("told %+v, new kept %v, old kept %v", told, told.Name != "" && ws.HasTurnReport(told.Name), ws.HasTurnReport(old))
	}
}

// hookFailingTmux is a stand-in tmux whose new-session exits 1, as tmux does
// when a hook in the person's tmux config fails, after printing pane (none
// when pane is ""); every session name is free.
func hookFailingTmux(t *testing.T, pane string) string {
	t.Helper()
	print := ""
	if pane != "" {
		print = "printf '%s\\t4242\\n' '" + pane + "'; "
	}
	path := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\n[ \"$1\" = -u ] && shift\ncase \"$1\" in\n  has-session) exit 1 ;;\n  new-session) " + print + "echo 'set-option: no such session' >&2; exit 1 ;;\nesac\nexit 0\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestANewSessionThatFailedAfterPrintingItsPaneMayHaveRun(t *testing.T) {
	for _, pane := range []string{"%7", ""} {
		d, _, _ := reportDesk(t, false)
		d.TmuxBin, d.Socket = hookFailingTmux(t, pane), ""
		var told Report
		old, ctx := oldAndNewReport(t, d, &told)
		_, err := d.StartRecorded(ctx, StartOptions{Program: ProgramCodex, Name: "ch", Dir: t.TempDir(), ProjectID: "p1"})
		ws := workspace.Open(d.ReportHome)
		entries, _ := os.ReadDir(filepath.Join(d.ReportHome, workspace.TurnReportDir))
		if !ws.HasTurnReport(old) {
			t.Errorf("pane %q: the last start's report is gone", pane)
		}
		if pane != "" {
			if err == nil || StartedNothing(err) {
				t.Errorf("a new-session that printed %s and failed answered %v, started nothing %v", pane, err, StartedNothing(err))
			}
			if told.Name == "" || !ws.HasTurnReport(told.Name) || len(entries) != 2 {
				t.Errorf("pane %s: told %+v, %d report files", pane, told, len(entries))
			}
			continue
		}
		if err == nil || !StartedNothing(err) {
			t.Errorf("a new-session that printed nothing and failed answered %v, started nothing %v", err, StartedNothing(err))
		}
		if told != (Report{}) || len(entries) != 1 {
			t.Errorf("no pane: told %+v, %d report files", told, len(entries))
		}
	}
}
