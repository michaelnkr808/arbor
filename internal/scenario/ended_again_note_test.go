package scenario

import (
	"strings"
	"testing"
)

func TestREndedAgentWithItsNoteRemovedTouchesNothing(t *testing.T) {
	d, pane, name, _, deadPane := endAgentKeepingPane(t)
	d.Tmux("set-option", "-p", "-u", "-t", deadPane, "@arbor-pid")
	if note := strings.TrimSpace(d.Tmux("show-options", "-p", "-t", deadPane, "-qv", "@arbor-pid")); note != "" {
		t.Fatalf("the note is still on the pane: %q", note)
	}
	s := act(d, pane, name, "R", "R's refusal", func(s string) bool {
		return strings.Contains(bottomLines(s), "Not started again: "+name) || strings.Contains(bottomLines(s), "Restored "+name)
	})
	if b := bottomLines(s); !strings.Contains(b, "no record of Arbor's from the start") {
		t.Fatalf("R on a pane without its note says %q", b)
	}
	if !strings.Contains(d.Tmux("list-panes", "-t", "="+name+":", "-F", "#{pane_id} #{pane_dead}"), deadPane+" 1") {
		t.Fatalf("the ended pane %s was touched\n%s", deadPane, d.Dump())
	}
	if _, _, ok := agentIn(d, name); ok {
		t.Fatalf("an agent runs in %s after a refused R\n%s", name, d.Dump())
	}
}
