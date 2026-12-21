package agentsview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func deletedElsewhereRig(t *testing.T, startedHere, alone bool) *pollRig {
	t.Helper()
	r := newPollRig(t)
	r.s.desk.ReadJob = func(context.Context, int) (tmuxdesk.Job, error) {
		return tmuxdesk.Job{PGID: 700, TPGID: 700, TTY: "ttys009"}, nil
	}
	t.Setenv("FAKE_TMUX_OWN", "/dev/ttys009")
	r.add(t, pollAgent{id: "s-d1", sid: "conv-d1", session: "d1", pane: "%2", pid: 4100, cwd: r.web.Path, wrappers: []int{700}})
	if !alone {
		r.add(t, pollAgent{id: "s-other", sid: "conv-other", session: "other", pane: "%5", pid: 4500, cwd: r.api.Path})
	}
	r.procs.starts[700] = "Fri Nov 13 04:00:00 2026"
	if startedHere {
		r.s.agents.Started = map[string]StartedAgent{"d1": {At: time.Now().Add(-time.Hour), ProjectID: r.web.ID, Pane: "%2", PID: 700}}
	}
	r.poll(t)
	if got := r.s.agents.TmuxNames["s-d1"]; got != "d1" {
		t.Fatalf("d1 was not found in its tmux session: %q", got)
	}
	return r
}

func (r *pollRig) heard(t *testing.T) *[]common.AgentEvent {
	t.Helper()
	var got []common.AgentEvent
	r.s.AddListener(func(evs []common.AgentEvent) { got = append(got, evs...) })
	return &got
}

func (r *pollRig) deleteInAnotherWindow(t *testing.T, id string) pollAgent {
	t.Helper()
	for i, a := range r.agents {
		if a.id == id {
			r.agents = append(r.agents[:i:i], r.agents[i+1:]...)
			delete(r.procs.starts, a.pid)
			for _, w := range a.wrappers {
				delete(r.procs.starts, w)
			}
			return a
		}
	}
	t.Fatalf("no agent %s", id)
	return pollAgent{}
}

func (r *pollRig) pollStillListing(t *testing.T, gone pollAgent) ClaudePollMsg {
	t.Helper()
	r.write(t)
	listed, err := os.ReadFile(r.list)
	if err != nil {
		t.Fatal(err)
	}
	entry := `{"id":"` + gone.id + `","sessionId":"` + gone.sid + `","cwd":"` + gone.cwd + `","kind":"interactive","state":"idle","name":"` + gone.session + `","pid":` + strconv.Itoa(gone.pid) + `}`
	list := strings.TrimSuffix(strings.TrimSpace(string(listed)), "]")
	if list != "[" {
		list += ","
	}
	if err := os.WriteFile(r.list, []byte(list+entry+"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := r.s.pollNow()
	if cmd == nil {
		t.Fatal("no poll started")
	}
	msg, ok := cmd().(ClaudePollMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("poll: %+v", msg.Err)
	}
	r.s.handlePoll(msg)
	return msg
}

func (r *pollRig) noRowOf(t *testing.T, poll int, id, name string) {
	t.Helper()
	for _, row := range r.s.AgentRows() {
		if row.Session != nil && row.Session.ID == id || row.TmuxName == name || row.Name == name {
			t.Errorf("poll %d: %s was deleted, yet its row reads %q (dim %v)", poll, name, row.State, row.Dim)
		}
	}
}

func (r *pollRig) dSaysGone(t *testing.T, poll int) {
	t.Helper()
	r.h.notice = ""
	if aim, _ := r.s.DeleteTarget(); aim != DeleteNothing {
		t.Fatalf("poll %d: d acted on the row where the deleted agent was (aim %v)", poll, aim)
	}
	if r.h.notice != "The session under the cursor is gone" {
		t.Errorf("poll %d: d where the deleted agent's row was says %q", poll, r.h.notice)
	}
}

func noEventsOf(t *testing.T, got []common.AgentEvent, key string) {
	t.Helper()
	for _, ev := range got {
		if ev.Key == key {
			t.Errorf("a notification came from a row this window dropped: %+v", ev)
		}
	}
}

func TestAnAgentDeletedInAnotherWindowStaysGoneWhileTheListNamesIt(t *testing.T) {
	for _, startedHere := range []bool{false, true} {
		name := "started in the other window"
		if startedHere {
			name = "started in this window"
		}
		t.Run(name, func(t *testing.T) {
			r := deletedElsewhereRig(t, startedHere, false)
			got := r.heard(t)
			key := r.rowOf(t, "s-d1").Key
			r.s.PointAgentsAt(key)
			gone := r.deleteInAnotherWindow(t, "s-d1")
			for poll := 1; poll <= 5; poll++ {
				r.pollStillListing(t, gone)
				r.noRowOf(t, poll, "s-d1", "d1")
				r.dSaysGone(t, poll)
			}
			noEventsOf(t, *got, key)
			if r.s.agents.PollErr != "" {
				t.Errorf("the window says the list could not be refreshed: %q", r.s.agents.PollErr)
			}
		})
	}
}

func TestTheLastAgentDeletedInAnotherWindowStaysGone(t *testing.T) {
	r := deletedElsewhereRig(t, false, true)
	got := r.heard(t)
	key := r.rowOf(t, "s-d1").Key
	r.s.PointAgentsAt(key)
	gone := r.deleteInAnotherWindow(t, "s-d1")
	for poll := 1; poll <= 5; poll++ {
		r.pollStillListing(t, gone)
		r.noRowOf(t, poll, "s-d1", "d1")
		r.dSaysGone(t, poll)
		if r.s.agents.PollErr != "" {
			t.Errorf("poll %d: the window says %q although Claude listed the agent", poll, r.s.agents.PollErr)
		}
	}
	noEventsOf(t, *got, key)
}

func TestTheListDroppingTheDeletedAgentForgetsIt(t *testing.T) {
	r := deletedElsewhereRig(t, false, false)
	gone := r.deleteInAnotherWindow(t, "s-d1")
	r.pollStillListing(t, gone)
	if _, kept := r.s.agents.leftPanes["s-d1"]; !kept {
		t.Fatal("the dropped agent was not remembered")
	}
	r.poll(t)
	if _, kept := r.s.agents.leftPanes["s-d1"]; kept {
		t.Fatal("still remembered after the list stopped naming it")
	}
}

func TestATmuxWithNoServerDropsNothingAndSaysNothing(t *testing.T) {
	r := deletedElsewhereRig(t, false, false)
	r.terminalSession(t)
	r.poll(t)
	got := r.heard(t)
	key := r.rowOf(t, "s-d1").Key
	real := r.s.desk.TmuxBin
	wrapper := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\nif [ -n \"$NO_TMUX_SERVER\" ]; then\n  case \"$*\" in\n    *list-sessions*|*list-panes*) echo \"no server running on /tmp/tmux-1/default\" >&2; exit 1 ;;\n  esac\nfi\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r.s.desk.TmuxBin = wrapper
	t.Setenv("NO_TMUX_SERVER", "1")
	msg := r.poll(t)
	if !msg.Tmux.Ok || !msg.Tmux.ServerRead || msg.Tmux.Server != "" {
		t.Fatalf("the stand-in did not answer as a tmux with no server: %+v", msg.Tmux)
	}
	r.rowOf(t, "s-d1")
	r.rowOf(t, "s-other")
	noEventsOf(t, *got, key)
	t.Setenv("NO_TMUX_SERVER", "")
	r.poll(t)
	if row := r.rowOf(t, "s-d1"); row.TmuxName != "d1" {
		t.Fatalf("d1 after the server answered again: %+v", row)
	}
}

func TestAListedClaudeStillRunningKeepsItsRow(t *testing.T) {
	r := deletedElsewhereRig(t, false, false)
	r.poll(t)
	if row := r.rowOf(t, "s-d1"); row.State == "terminal" || row.TmuxName != "d1" {
		t.Fatalf("d1's row: %+v", row)
	}
}

func TestAFailedPSKeepsTheRowOfAnAgentDeletedElsewhere(t *testing.T) {
	r := deletedElsewhereRig(t, false, false)
	delete(r.procs.starts, 4100)
	r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) { return nil, errors.New("ps timed out") }
	r.poll(t)
	if row := r.rowOf(t, "s-d1"); row.State == "terminal" || row.Dim || row.TmuxName != "d1" {
		t.Fatalf("a ps that failed changed d1's row: %+v", row)
	}
}

func TestATerminalSessionNeverPlacedStaysATerminal(t *testing.T) {
	r := deletedElsewhereRig(t, false, false)
	r.terminalSession(t)
	r.poll(t)
	r.poll(t)
	if row := r.rowOf(t, "s-term"); row.State != "terminal" || !row.Dim {
		t.Fatalf("a session never placed in tmux: %+v", row)
	}
}

func (r *pollRig) terminalSession(t *testing.T) {
	t.Helper()
	r.add(t, pollAgent{id: "s-term", sid: "conv-term", session: "term", pane: "%9", pid: 4900, cwd: r.web.Path, wrappers: []int{4800}})
	all := r.s.desk.ReadProcessTable
	r.s.desk.ReadProcessTable = func(ctx context.Context) (map[int]int, error) {
		parents, err := all(ctx)
		delete(parents, 4900)
		return parents, err
	}
}

func TestAnAgentThatMovedPanesKeepsItsRow(t *testing.T) {
	r := deletedElsewhereRig(t, false, false)
	r.agents[0].pane, r.agents[0].session = "%7", "d1-moved"
	r.poll(t)
	if row := r.rowOf(t, "s-d1"); row.TmuxName != "d1-moved" || row.State == "terminal" {
		t.Fatalf("d1 after a move: %+v", row)
	}
}
