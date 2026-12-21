package scenario

import (
	"strings"
	"syscall"
	"testing"
)

func endAgentKeepingPane(t *testing.T) (*Desk, string, string, Agent, string) {
	d, pane := open(t)
	name := startAgent(d, pane)
	d.Tmux("set-option", "-w", "-t", "="+name+":", "remain-on-exit", "on")
	a, p, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("no agent runs in %s\n%s", name, d.Dump())
	}
	if err := syscall.Kill(a.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	d.Wait("its pane to stay with its program ended", Timeout, func() bool {
		return strings.Contains(d.Tmux("list-panes", "-t", "="+name+":", "-F", "#{pane_dead}"), "1")
	})
	waitRow(d, pane, name, "done")
	return d, pane, name, a, p.ID
}

func bottomLines(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n "), "\n")
	var out []string
	for _, l := range lines[max(0, len(lines)-3):] {
		out = append(out, strings.TrimSpace(l))
	}
	return strings.Join(out, " ")
}

func paneListed(d *Desk, id string) bool {
	for _, p := range d.Panes() {
		if p.ID == id {
			return true
		}
	}
	return false
}

func TestREndedAgentWithItsPaneOpenStartsItAgain(t *testing.T) {
	d, pane, name, old, deadPane := endAgentKeepingPane(t)
	act(d, pane, name, "R", "R to start "+name+" again", func(s string) bool {
		return strings.Contains(bottomLine(s), "Restored "+name)
	})
	d.Wait(name+" to run again in a new process", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		return ok && a.PID != old.PID
	})
	if paneListed(d, deadPane) {
		t.Fatalf("the ended pane %s is still open\n%s", deadPane, d.Dump())
	}
	waitRow(d, pane, name, "idle")
}

func TestREndedAgentWithoutProofTouchesNothing(t *testing.T) {
	d, pane, name, _, deadPane := endAgentKeepingPane(t)
	d.Tmux("set-option", "-p", "-t", deadPane, "@arbor-pid", "1|/nowhere|not-the-agent")
	s := act(d, pane, name, "R", "R's refusal", func(s string) bool {
		return strings.Contains(bottomLines(s), "Not started again: "+name)
	})
	if b := bottomLines(s); !strings.Contains(b, "left as it is") {
		t.Fatalf("R's refusal does not say the pane was left: %q", b)
	}
	if !strings.Contains(d.Tmux("list-panes", "-t", "="+name+":", "-F", "#{pane_id} #{pane_dead}"), deadPane+" 1") {
		t.Fatalf("the ended pane %s was touched\n%s", deadPane, d.Dump())
	}
	if _, _, ok := agentIn(d, name); ok {
		t.Fatalf("an agent runs in %s after a refused R\n%s", name, d.Dump())
	}
}

func TestCloseOnAnEndedAgentNamesR(t *testing.T) {
	d, pane, name, _, deadPane := endAgentKeepingPane(t)
	selectRow(d, pane, name)
	command(d, pane, "close")
	d.WaitScreen(pane, ":close's refusal naming R", func(s string) bool {
		return strings.Contains(bottomLine(s), "nothing to /close; R starts it again")
	})
	if !strings.Contains(d.Tmux("list-panes", "-t", "="+name+":", "-F", "#{pane_id} #{pane_dead}"), deadPane+" 1") {
		t.Fatalf("the ended pane %s was touched\n%s", deadPane, d.Dump())
	}
}
