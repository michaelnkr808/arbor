package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestOneSmallSetOfStateWordsForEveryProgram(t *testing.T) {
	row := func(state, runtime string, edit func(*agentsview.Row)) agentsview.Row {
		r := agentsview.Row{Key: "k"}
		r.AgentRow = ui.AgentRow{Name: "a", State: state, Runtime: runtime}
		if edit != nil {
			edit(&r)
		}
		return r
	}
	unread := map[string]agentsview.Row{
		"grok":     row(agentsview.OpenCodeRunning, "grok", nil),
		"opencode": row(agentsview.OpenCodeUnknown, "opencode", nil),
		"muse":     row(agentsview.OpenCodeUnknown, "muse", nil),
	}
	type look struct {
		word  string
		class ui.OneClass
	}
	looks := map[look]bool{}
	for name, r := range unread {
		w, c := oneStateOf(r)
		looks[look{w, c}] = true
		if w == "" {
			t.Errorf("%s: no word", name)
		}
	}
	if len(looks) != 1 {
		t.Errorf("a program whose screen says nothing gets %d different looks: %v", len(looks), looks)
	}
	session := &claudecode.Session{ID: "s", State: claudecode.StateWorking}
	all := map[string]agentsview.Row{
		"terminal":   row("terminal", "claude", func(r *agentsview.Row) { r.Dim, r.Session = true, session }),
		"recent":     row(workspace.EndedVanished, "", func(r *agentsview.Row) { r.Dim, r.ProjectID = true, agentsview.RecentKey }),
		"unseen":     row(agentsview.UnseenWords, "claude", func(r *agentsview.Row) { r.Dim, r.NodeID = true, "1.1" }),
		"restart":    row(agentsview.StoppedByRestartWords, "claude", func(r *agentsview.Row) { r.Dim, r.NodeID = true, "1.1" }),
		"looking":    row(agentsview.LookingWords, "claude", func(r *agentsview.Row) { r.Dim, r.NodeID = true, "1.1" }),
		"claude":     row("working", "claude", nil),
		"codex idle": row("idle", "codex", nil),
	}
	for name, r := range unread {
		all[name] = r
	}
	allowed := map[string]bool{"asks": true, "work": true, "idle": true, "live": true, "paused": true, "stopped": true, "checking": true, "unseen": true, "done": true, "ended": true, "failed": true}
	for name, r := range all {
		if w, _ := oneStateOf(r); !allowed[w] {
			t.Errorf("%s says %q", name, w)
		}
	}
	for how, want := range map[string]string{workspace.EndedVanished: "ended", workspace.EndedStopped: "ended", workspace.EndedFinished: "ended", workspace.EndedFailed: "failed"} {
		r := row(how, "", func(r *agentsview.Row) { r.Dim, r.ProjectID = true, agentsview.RecentKey })
		if w, _ := oneStateOf(r); w != want {
			t.Errorf("a Recent record that %s says %q, want %q", how, w, want)
		}
	}
}

func TestARecentRowSaysWhichProjectItEndedInAndHow(t *testing.T) {
	e := newDeskEnv(t)
	seedHistory(t, e, 1)
	goView(e.m, common.ViewAgents)
	e.m.agents.History().Open = true
	e.m.agents.PointAgentsAt(recentRows(e.m)[0].Key)
	found := false
	for _, l := range e.m.oneLines() {
		if l.key != "" && l.row.Kind == ui.OneAgent && l.row.Name == "agent-01" {
			found = true
			if l.row.Where != "Arbor" || l.row.State != "ended" || l.row.Under != "it finished its work" {
				t.Errorf("the record's line: where %q, state %q, under %q", l.row.Where, l.row.State, l.row.Under)
			}
		}
	}
	if !found {
		t.Fatal("the record has no line")
	}
}

func TestAStoppedRowSaysARestartStoppedIt(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	stoppedAgent(t, e.m)
	e.m.showViewRaw(common.ViewAgents)
	for _, r := range e.m.agents.AgentRows() {
		if r.Name == "bright-moss" {
			e.m.agents.PointAgentsAt(r.Key)
		}
	}
	for _, l := range e.m.oneLines() {
		if l.row.Name == "bright-moss" {
			if l.row.State != "stopped" || !strings.Contains(l.row.Under, "a restart stopped it") {
				t.Errorf("the stopped row: state %q, under %q", l.row.State, l.row.Under)
			}
			return
		}
	}
	t.Fatal("no row for bright-moss")
}

func TestALiveRowSaysWhatLiveMeans(t *testing.T) {
	e := openCodeStateEnv(t, "")
	e.m.showViewRaw(common.ViewAgents)
	e.m.agents.PointAgentsAt("opencode:oc")
	for _, l := range e.m.oneLines() {
		if l.row.State == "live" {
			if !strings.Contains(l.row.Under, "running; Arbor can't tell whether it is busy") {
				t.Errorf("the live row's selected line: %q", l.row.Under)
			}
			return
		}
	}
	t.Fatal("no row for the OpenCode agent")
}
