package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func eachRecordBelowAShell(t *testing.T, run func(t *testing.T, r *mailRig, front *int)) {
	t.Helper()
	eachMailBelowAShell(t, func(t *testing.T, r *mailRig, _ map[int]int) {
		if r.k.IsClaudeCode() {
			t.Skip("tracked by its process, not by its name")
		}
		r.node.ClaudeID, r.node.LiveKey = "ag", r.k.RowKey("ag")
		bin := filepath.Join(t.TempDir(), "tmux")
		script := "#!/bin/sh\ncase \"$*\" in\n*pane_tty*) printf '%%7\\t/dev/ttys001\\n'; exit 0 ;;\nesac\nexec '" + r.s.desk.TmuxBin + "' \"$@\"\n"
		if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		r.s.desk.TmuxBin = bin
		front := 888
		r.s.desk.ReadJob = func(_ context.Context, pid int) (tmuxdesk.Job, error) {
			return tmuxdesk.Job{PGID: pid, TPGID: front, TTY: "ttys001"}, nil
		}
		run(t, r, &front)
	})
}

func (r *mailRig) agRow(t *testing.T) Row {
	t.Helper()
	for _, row := range r.s.AgentRows() {
		if row.TmuxName == "ag" {
			return row
		}
	}
	t.Fatal("no row")
	return Row{}
}

func (r *mailRig) pollsAnew(t *testing.T, n int) {
	t.Helper()
	for range n {
		if err := os.Remove(filepath.Join(os.Getenv("FAKE_TMUX_CAPDIR"), "_7.count")); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		r.polls(t, 1, time.Minute)
	}
}

func TestMailWaitsWhileAnotherProgramIsInFrontOfTheOneOnRecord(t *testing.T) {
	eachRecordBelowAShell(t, func(t *testing.T, r *mailRig, front *int) {
		r.mail(t, "lead", "run the tests", "%7", 100, r.now.Add(-time.Minute))
		r.pollsAnew(t, 5)
		if r.pasted() != 0 || len(r.mailFile(t))+len(r.heldFile(t)) != 1 {
			t.Fatalf("pasted %d times, mail %+v, held %+v", r.pasted(), r.mailFile(t), r.heldFile(t))
		}
		if line := r.s.HeldLine(r.agRow(t)); !strings.Contains(line, "not the agent Arbor has on record") {
			t.Errorf("its row says %q", line)
		}
		*front = belowShellPID
		r.pollsAnew(t, 3)
		r.arrivedOnce(t)
	})
}

func TestEveryWayToTypeCarriesTheProcessOnRecord(t *testing.T) {
	eachRecordBelowAShell(t, func(t *testing.T, r *mailRig, _ *int) {
		r.node.Process.PaneStart = "Tue Dec  1 10:00:00 2020"
		row := r.agRow(t)
		bare := Row{Runtime: row.Runtime, TmuxName: row.TmuxName}
		for name, row := range map[string]Row{"its row": row, "its name alone": bare} {
			got, why := r.s.answerTargetFor(row)
			if why != "" || got.Pane.RecordPID != belowShellPID || got.Pane.RecordStart != r.node.Process.PaneStart {
				t.Errorf("%s: %+v, %q", name, got.Pane, why)
			}
		}
		r.node.Paused = true
		if got, _ := r.s.answerTargetFor(row); got.Pane.RecordPID != 0 {
			t.Errorf("a paused record holds no process: %+v", got.Pane)
		}
	})
}
