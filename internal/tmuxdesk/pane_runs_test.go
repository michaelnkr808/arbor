package tmuxdesk

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

func TestPaneRunsTellsAnEndedRunFromATmuxThatCantAnswer(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	id, number, _ := strings.Cut(strings.TrimSpace(run("new-session", "-d", "-s", "ag", "-P", "-F", "#{pane_id} #{pane_pid}", "sleep", "600")), " ")
	pid, err := strconv.Atoi(number)
	if err != nil {
		t.Fatal(err)
	}
	if runs, err := d.PaneRuns(ctx, id, pid); !runs || err != nil {
		t.Errorf("running: %v %v", runs, err)
	}
	if session, err := d.PaneSession(ctx, id); session != "ag" || err != nil {
		t.Errorf("session %q %v", session, err)
	}
	if runs, err := d.PaneRuns(ctx, id, pid+1); runs || err != nil {
		t.Errorf("another process: %v %v", runs, err)
	}
	run("kill-session", "-t", "=ag")
	if runs, err := d.PaneRuns(ctx, id, pid); runs || err != nil {
		t.Errorf("gone: %v %v", runs, err)
	}
	if _, err := d.PaneSession(ctx, id); !PaneGone(err) {
		t.Errorf("session of a gone pane: %v", err)
	}
	d.TmuxBin = "/usr/bin/false"
	if runs, err := d.PaneRuns(ctx, id, pid); runs || err == nil {
		t.Errorf("a tmux that fails: %v %v", runs, err)
	}
}
