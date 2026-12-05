//go:build live

package app

// A live check of the quiet detection against a real tmux. It is skipped
// unless built with -tags live. It starts a PRIVATE tmux server (its own
// socket, no config file) with one pane that runs a fake agent: a script that
// prints a spinner frame and an elapsed counter on one line and nothing else.
// Arbor must see that screen as unchanged, call the agent quiet after a short
// threshold, and stop calling it quiet when the script prints a real line.
// It never touches the owner's tmux, Claude or Codex sessions. The private
// server is killed at the end.
//
//	go test ./internal/app -tags live -run QuietLive -v

import (
	"context"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const fakeSpinnerAgent = `#!/bin/sh
# A fake agent: one status line with a spinner frame and an elapsed counter,
# redrawn in place. It prints one real line when the file named by $1 exists.
i=0
printed=""
echo "starting the task"
while true; do
  i=$((i+1))
  case $((i % 4)) in
    0) f="⠋" ;; 1) f="⠙" ;; 2) f="⠹" ;; *) f="⠸" ;;
  esac
  if [ -z "$printed" ] && [ -e "$1" ]; then
    printed=1
    echo
    echo "edited main.go"
  fi
  printf '\r%s Working... %ss (esc to interrupt)' "$f" "$i"
  sleep 0.2
done
`

func TestQuietLive(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	t.Setenv("TMUX", "") // never inherit the owner's tmux
	socket := "arbor-live-t36"
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", socket, "kill-server").Run() })

	dir := t.TempDir()
	script := filepath.Join(dir, "agent.sh")
	if err := os.WriteFile(script, []byte(fakeSpinnerAgent), 0o755); err != nil {
		t.Fatal(err)
	}
	trigger := filepath.Join(dir, "print-a-line")
	start := exec.Command("tmux", "-L", socket, "-f", "/dev/null", "new-session", "-d", "-s", "fake-agent", "-x", "100", "-y", "20", script, trigger)
	if out, err := start.CombinedOutput(); err != nil {
		t.Fatalf("starting the private tmux server: %v\n%s", err, out)
	}

	desk := tmuxdesk.New()
	desk.Socket = socket
	ctx := context.Background()

	// A model that knows one working Claude session hosted by that session.
	m := &Model{}
	m.agents.RegisterListeners(agentsHost{m})
	var heard []common.AgentEvent
	m.agents.AddListener(func(ev []common.AgentEvent) { heard = append(heard, ev...) })
	m.agents.Inner().Sessions = []claudecode.Session{{ID: "s1", Kind: "interactive", PID: 4242, State: claudecode.StateWorking}}
	m.agents.Inner().TmuxNames = map[string]string{"s1": "fake-agent"}
	m.agents.Inner().TmuxPanes = map[string]string{"s1": livePaneID(t, socket, "fake-agent")}
	m.agents.Inner().QuietAfter = 700 * time.Millisecond

	check := func() agentsview.QuietResult {
		res := agentsview.AskQuiet(ctx, desk, true, agentsview.QuietTargets(m.agents.Inner().Sessions, m.agents.Inner().TmuxNames, m.agents.Inner().TmuxPanes, "", "", nil))
		m.agents.EmitAgentEvents(m.agents.ApplyQuiet(res, time.Time{}))
		return res
	}

	time.Sleep(500 * time.Millisecond) // let the script draw
	first := check()
	if first.Prints["fake-agent"] == "" {
		t.Fatalf("no agentsview.Fingerprint read: %+v", first)
	}
	// Spinner frames and the counter move every 0.2s; the agentsview.Fingerprint must not.
	for i := 0; i < 6; i++ {
		time.Sleep(300 * time.Millisecond)
		res := check()
		if res.Prints["fake-agent"] != first.Prints["fake-agent"] {
			t.Fatalf("the agentsview.Fingerprint moved with the spinner on check %d", i)
		}
	}
	track := m.agents.Inner().Quiet["fake-agent"]
	if track == nil || !track.Marked {
		t.Fatalf("the agent never went quiet: %+v", track)
	}
	if len(heard) != 1 || heard[0].Kind != common.EventQuiet {
		t.Fatalf("events = %+v, want one quiet event", heard)
	}
	t.Logf("quiet after %v, event %q", m.agents.QuietNow(time.Time{}).Sub(track.Changed), heard[0].Text)

	// Real output clears it.
	if err := os.WriteFile(trigger, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	check()
	if track := m.agents.Inner().Quiet["fake-agent"]; track == nil || track.Marked {
		t.Errorf("real output did not clear the mark: %+v", track)
	}
}

// livePaneID is the id of the pane of the named session on the private server.
func livePaneID(t *testing.T, socket, session string) string {
	t.Helper()
	out, err := exec.Command("tmux", "-L", socket, "list-panes", "-t", "="+session+":", "-F", "#{pane_id}").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}
