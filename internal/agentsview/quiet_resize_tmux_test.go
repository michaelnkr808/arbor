package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const redrawingAgent = `#!/bin/sh
draw() {
  cols=$(stty size | cut -d' ' -f2)
  printf '\033[2J\033[H'
  echo "Reading the repository and every one of its many long configuration files before the edit" | cut -c1-$((cols-2))
  [ -e "$1" ] && echo "edited main.go"
  printf '%s' "$2"
}
trap 'draw "$1" "$2"' WINCH
draw "$1" "$2"
shown=""
while true; do
  if [ -z "$shown" ] && [ -e "$1" ]; then shown=1; draw "$1" "$2"; fi
  sleep 0.05
done
`

func workingLine(k programs.Kind) string {
	switch {
	case k.IsOpenCode():
		return "■⬝⬝ " + openCodeInterrupt
	case k.ID == programs.IDGrok:
		return "⠙ Running 5s " + grokStopMark
	case k.ID == programs.IDAntigravity:
		return "⣾ " + antigravitySpinner + " (5s)"
	}
	return "✻ Working (5s · " + quietStatusMark + ")"
}

func quietWorker(m *State, k programs.Kind, name, pane string) {
	p := CodexPane{Name: name, State: CodexWorking, PaneID: pane, Path: "/p", Runtime: k.Runtime}
	switch {
	case k.IsClaudeCode():
		m.agents.Sessions = []claudecode.Session{{ID: "s1", Kind: "interactive", PID: 4242, State: claudecode.StateWorking}}
		m.agents.TmuxNames, m.agents.TmuxPanes = map[string]string{"s1": name}, map[string]string{"s1": pane}
	case k.IsOpenCode():
		m.agents.OpenCodePanes = []CodexPane{p}
	case k.Limited():
		m.agents.BasicPanes = []CodexPane{p}
	default:
		m.agents.CodexPanes = []CodexPane{p}
	}
}

func TestOnlyNewOutputEndsAQuietSpellInARealTmux(t *testing.T) {
	_, socket, run := wTmux(t)
	script := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(script, []byte(redrawingAgent), 0o755); err != nil {
		t.Fatal(err)
	}
	desk := tmuxdesk.New()
	desk.Socket = socket
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			m, _, _, _ := newState(t)
			trigger := filepath.Join(t.TempDir(), "print")
			run("new-session", "-d", "-s", k.ID, "-x", "100", "-y", "20", script, trigger, workingLine(k))
			pane := run("list-panes", "-t", "="+k.ID+":", "-F", "#{pane_id}")
			quietWorker(m, k, k.ID, pane)
			start := time.Now()
			now := start
			m.agents.QuietAfter, m.agents.Now = 20*time.Minute, func() time.Time { return now }
			targets := QuietTargets(m.agents.Sessions, m.agents.TmuxNames, m.agents.TmuxPanes, "", "", append(append(m.agents.CodexPanes, m.agents.OpenCodePanes...), m.agents.BasicPanes...))
			if len(targets) != 1 {
				t.Fatalf("targets %+v", targets)
			}
			events := 0
			check := func(after time.Duration) string {
				now = now.Add(after)
				res := AskQuiet(context.Background(), desk, true, targets)
				events += len(m.ApplyQuiet(res, now))
				return res.Prints[k.ID]
			}
			shows := func(what string, ok func(string) bool) {
				t.Helper()
				for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
					if ok(run("capture-pane", "-p", "-t", pane)) {
						return
					}
				}
				t.Fatalf("the pane never showed %s:\n%s", what, run("capture-pane", "-p", "-t", pane))
			}
			end := strings.TrimSpace(workingLine(k))
			shows("the wide screen", func(s string) bool { return strings.Contains(s, "before the edit") && strings.Contains(s, end) })
			wide := check(0)
			check(23 * time.Minute)
			if tr := m.agents.Quiet[k.ID]; tr == nil || !tr.Marked || events != 1 {
				t.Fatalf("not quiet: %+v, %d events", tr, events)
			}
			still := func(when string) {
				t.Helper()
				if tr := m.agents.Quiet[k.ID]; tr == nil || !tr.Marked || !tr.Changed.Equal(start) || events != 1 {
					t.Errorf("%s: %+v, %d events; want the spell from %v and its one event", when, tr, events, start)
				}
			}
			run("resize-window", "-t", "="+k.ID+":", "-x", "50", "-y", "20")
			shows("the narrow screen", func(s string) bool { return !strings.Contains(s, "configuration") && strings.Contains(s, end) })
			if check(time.Minute) == wide {
				t.Fatal("the narrow redraw left the fingerprint as it was: this test proves nothing")
			}
			still("after the pane got narrow")
			run("resize-window", "-t", "="+k.ID+":", "-x", "100", "-y", "20")
			shows("the wide screen again", func(s string) bool { return strings.Contains(s, "before the edit") && strings.Contains(s, end) })
			check(time.Minute)
			still("after the pane got wide")
			check(time.Minute)
			still("at the next look")
			if err := os.WriteFile(trigger, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			shows("the new line", func(s string) bool { return strings.Contains(s, "edited main.go") && strings.Contains(s, end) })
			check(time.Minute)
			if tr := m.agents.Quiet[k.ID]; tr == nil || tr.Marked || !tr.Changed.Equal(now) {
				t.Errorf("new output did not end the spell: %+v", tr)
			}
		})
	}
}
