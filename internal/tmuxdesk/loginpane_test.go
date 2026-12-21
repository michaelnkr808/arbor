package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenLoginPaneRunsTheScriptBesideArborAndClosesWhenItEnds(t *testing.T) {
	d, run := privateDesk(t)
	run("new-session", "-d", "-s", "arbor-main", "sleep", "600")
	own := strings.TrimSpace(run("list-panes", "-t", "=arbor-main:", "-F", "#{pane_id}"))
	dir := t.TempDir()
	stop, saw := filepath.Join(dir, "stop"), filepath.Join(dir, "saw")
	script := "echo \"$PWD\" > " + saw + "; while [ ! -e " + stop + " ]; do sleep 0.1; done"
	pane, err := d.OpenLoginPane(context.Background(), own, script)
	if err != nil {
		t.Fatal(err)
	}
	panes := func() []string {
		return strings.Fields(run("list-panes", "-s", "-t", "=arbor-main:", "-F", "#{pane_id}"))
	}
	if got := panes(); len(got) != 2 {
		t.Fatalf("panes while the script runs: %v", got)
	}
	if active := strings.TrimSpace(run("display-message", "-p", "-t", "=arbor-main:", "#{pane_id}")); active != pane {
		t.Errorf("the keyboard is in %s, not the sign-in pane %s", active, pane)
	}
	if err := os.WriteFile(stop, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); len(panes()) != 1; time.Sleep(50 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			t.Fatalf("the sign-in pane is still there: %v", panes())
		}
	}
	if got := panes(); got[0] != own {
		t.Errorf("what is left is %v, want Arbor's pane %s", got, own)
	}
	if _, err := os.Stat(saw); err != nil {
		t.Errorf("the script did not run: %v", err)
	}
}

func TestOpenLoginPaneNeedsArborsOwnPane(t *testing.T) {
	d, _ := privateDesk(t)
	for _, own := range []string{"", "main", "%x", "%1; kill-server"} {
		if _, err := d.OpenLoginPane(context.Background(), own, "true"); err == nil {
			t.Errorf("own pane %q was taken", own)
		}
	}
}
