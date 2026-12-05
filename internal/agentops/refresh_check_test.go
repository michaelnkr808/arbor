package agentops

import (
	"strings"
	"testing"
)

// RestartRefusal is :restart's verdict on one agent: the same refusals StopLikeRestart makes, and nothing is stopped or changed.
func TestRestartRefusalSaysWhatRestartSkips(t *testing.T) {
	for name, c := range map[string]struct {
		change func(row *RestartRow)
		want   string
	}{
		"working":     {func(row *RestartRow) { row.State = "working" }, "working right now"},
		"workers":     {func(row *RestartRow) { row.LiveWorkers = 2 }, "2 workers still running"},
		"no session":  {func(row *RestartRow) { row.SessionID = "" }, "session id"},
		"own session": {func(row *RestartRow) { row.OwnHost = true }, "tmux session Arbor is in"},
		"crew worker": {func(row *RestartRow) { row.Worker = true }, "crew worker"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newFoldRigMode(t, rigProjectParent)
			row := folderRestartRow(t, r)
			c.change(&row)
			r.h.restartRows = []RestartRow{row}
			r.h.polled = true
			if why := r.st.RestartRefusal(row.Key); !strings.Contains(why, c.want) {
				t.Errorf("refusal %q, want %q", why, c.want)
			}
			if len(r.h.stopCalls) != 0 {
				t.Errorf("stopped: %v", r.h.stopCalls)
			}
			if n := r.h.tree.Get(r.parent.ID); n.Paused || n.StoppedByRestart {
				t.Errorf("the check changed the node: %+v", n)
			}
		})
	}
	// A background command, and the good case.
	r := newFoldRigMode(t, rigProjectParent)
	row := folderRestartRow(t, r)
	r.h.restartRows = []RestartRow{row}
	r.h.polled = true
	if why := r.st.RestartRefusal(row.Key); why != "" {
		t.Errorf("an idle agent is refused: %q", why)
	}
	if own, dir, ok := r.st.RestartOwn(row.Key); !ok || !own || dir == "" {
		t.Errorf("own %v dir %q ok %v", own, dir, ok)
	}
	r.h.bgCommands = map[int][]string{300: {"npm"}}
	if why := r.st.RestartRefusal(row.Key); !strings.Contains(why, "background command") {
		t.Errorf("background command: %q", why)
	}
	if why := r.st.RestartRefusal("nobody"); !strings.Contains(why, "not on the list") {
		t.Errorf("a missing row: %q", why)
	}
}
