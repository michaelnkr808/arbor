package agentsview

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/notify"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const codexBootScreen = "• Booting MCP server: docs (2s • esc to interrupt)\n\n› Ask Codex to do anything\n\n  gpt-5 · /p\n"

type lifeRig struct {
	t       *testing.T
	s       *State
	h       *fakeHost
	k       programs.Kind
	n       *tree.Node
	at      time.Time
	created time.Time
	pid     int
	server  string
	others  []CodexPane
	alone   bool
}

func eachLife(t *testing.T, run func(t *testing.T, r *lifeRig)) {
	t.Helper()
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			s, h, alpha, _ := newState(t)
			r := &lifeRig{t: t, s: s, h: h, k: k, at: time.Now().Add(-time.Hour), pid: 100, server: "100:1"}
			s.agents.Now = func() time.Time { return r.at }
			s.notify = notifyState{Notifier: &notify.Notifier{}, Now: time.Now, StartedAt: time.Now().Add(-time.Hour), Cfg: workspace.DefaultNotifyConfig()}
			for _, name := range []string{"first", "keen", "last"} {
				n, err := h.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
				if err != nil {
					t.Fatal(err)
				}
				n.Kept, n.AgentRuntime, n.ResumeID = true, k.Runtime, "conv-"+name
				if name == "keen" {
					r.n = n
					if k.IsClaudeCode() {
						n.ClaudeID = "l1"
						h.nodes = map[string]*tree.Node{"l1": n}
					} else {
						n.LiveKey = k.RowKey("keen")
					}
				}
			}
			r.starts()
			s.agents.Projects = map[string]workspace.Project{alpha.ID: alpha}
			run(t, r)
		})
	}
}

func (r *lifeRig) starts() {
	r.pid++
	r.at = r.at.Add(time.Second)
	r.created = r.at
	tracking.WriteProcess(r.n, tracking.Written{Pane: tracking.Pane{Server: r.server, Session: "keen", ID: "%1", First: tracking.Proc{PID: r.pid, Start: "S" + r.at.String()}}, At: r.at})
	r.at = r.at.Add(time.Second)
}

func (r *lifeRig) pane(state CodexState) CodexPane {
	return CodexPane{Name: "keen", State: state, PaneID: "%1", Path: r.h.project.Path, Runtime: r.k.Runtime, Created: r.created, ProjectID: r.h.project.ID, ProjectName: "alpha", Found: true, kept: true}
}

func (r *lifeRig) poll(states ...CodexState) {
	r.t.Helper()
	for _, state := range states {
		r.polled(&state)
	}
}

func (r *lifeRig) gone(polls int) {
	r.t.Helper()
	for range polls {
		r.polled(nil)
	}
}

func (r *lifeRig) polled(state *CodexState) {
	r.t.Helper()
	r.at = r.at.Add(2 * time.Second)
	msg := ClaudePollMsg{At: r.at, Tmux: tmuxResult{Ok: true, Server: r.server, ServerRead: true, Live: map[string]bool{}, Names: map[string]string{}, Panes: map[string]string{}},
		Codex: CodexResult{Ok: true}, OpenCode: CodexResult{Ok: true}, Basic: CodexResult{Ok: true}, Groups: map[string]SessionGroup{},
		Sessions: []claudecode.Session{{ID: "far", State: claudecode.StateIdle, Cwd: "/elsewhere"}}}
	if r.alone {
		msg.Sessions = nil
	}
	if r.server != "" {
		msg.Tmux.Live["other"] = true
		msg.Codex.Panes = append(msg.Codex.Panes, r.others...)
	}
	if state != nil {
		p := r.pane(*state)
		switch {
		case r.k.IsClaudeCode():
			msg.Sessions = append(msg.Sessions, claudecode.Session{ID: "l1", Name: "keen", SessionID: "conv-keen", PID: r.pid, State: CodexAsState(*state), Cwd: r.h.project.Path, Started: r.created})
			msg.Tmux.Names["l1"], msg.Tmux.Panes["l1"] = "keen", "%1"
			msg.Groups["l1"] = SessionGroup{ProjectID: r.h.project.ID, ProjectName: "alpha", Path: r.h.project.Path, Found: true}
		case r.k.IsCodex():
			msg.Codex.Panes = append(msg.Codex.Panes, p)
		case r.k.IsOpenCode():
			msg.OpenCode.Panes = append(msg.OpenCode.Panes, p)
		default:
			msg.Basic.Panes = append(msg.Basic.Panes, p)
		}
		msg.Tmux.Live["keen"] = true
	}
	r.s.handlePoll(msg)
	r.took(r.s.FlushHistory())
}

func (r *lifeRig) took(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			r.took(c)
		}
	case HistoryDoneMsg:
		r.s.HandleHistoryDone(msg)
	}
}

func (r *lifeRig) said() string {
	var texts []string
	for _, ev := range r.s.notify.Pending {
		texts = append(texts, ev.Text)
	}
	r.s.notify.Pending = nil
	return strings.Join(texts, ", ")
}

func (r *lifeRig) recent() []string {
	r.s.history.Open = true
	var names []string
	for _, row := range r.s.AgentRows() {
		if row.ProjectID == RecentKey && !row.Head {
			names = append(names, row.Name+" "+row.State)
		}
	}
	return names
}

func (r *lifeRig) stops(why string) {
	r.t.Helper()
	if err := r.h.ws.PutStopNote(workspace.StopNote{Token: "stop", Project: r.h.project.ID, Node: r.n.ID, PID: r.pid, For: why, Session: "keen", At: r.at}); err != nil {
		r.t.Fatal(err)
	}
	r.n.Paused = true
}

func (r *lifeRig) startsAgain() {
	r.t.Helper()
	r.starts()
	r.n.Paused, r.n.StoppedByRestart = false, false
	if err := r.h.ws.DropStopNote("stop"); err != nil {
		r.t.Fatal(err)
	}
}

func (r *lifeRig) comesUp() {
	r.t.Helper()
	boot := CodexStarting
	if r.k.IsCodex() {
		boot = CodexScreenState(codexBootScreen)
	}
	r.poll(boot, boot, CodexIdle, CodexIdle, CodexIdle)
}

func (r *lifeRig) rings() bool { return r.k.IsCodex() || !r.k.IsClaudeCode() && countsScreen(r.k) }

func (r *lifeRig) turn() {
	r.t.Helper()
	r.poll(CodexWorking, CodexWorking, CodexIdle, CodexIdle, CodexIdle)
	want := "keen finished"
	if !r.rings() {
		want = ""
	}
	if got := r.said(); got != want {
		r.t.Fatalf("a turn said %q, want %q", got, want)
	}
}

func TestARestartedAgentSaysNothingAndStaysOutOfRecent(t *testing.T) {
	for _, gap := range []int{0, 1, 4} {
		eachLife(t, func(t *testing.T, r *lifeRig) {
			r.poll(CodexIdle, CodexIdle)
			r.turn()
			r.stops(workspace.StopForRestart)
			r.gone(gap)
			r.startsAgain()
			r.comesUp()
			if got := r.said(); got != "" {
				t.Errorf("%d polls without it: a restart said %q", gap, got)
			}
			if got := r.recent(); len(got) != 0 {
				t.Errorf("%d polls without it: a running agent is under Recent: %q", gap, got)
			}
			r.turn()
			r.gone(5)
			if got := r.said(); got != "keen finished" {
				t.Errorf("its own end said %q", got)
			}
		})
	}
}

func TestAnAgentThatFinishedRightBeforeARestartIsAnnouncedOnce(t *testing.T) {
	for _, gap := range []int{0, 1, 4} {
		eachLife(t, func(t *testing.T, r *lifeRig) {
			r.poll(CodexIdle, CodexWorking, CodexWorking)
			r.stops(workspace.StopForRestart)
			r.gone(gap)
			r.startsAgain()
			r.comesUp()
			want := "keen finished"
			if !r.rings() {
				want = ""
			}
			if got := r.said(); got != want {
				t.Errorf("%d polls without it: said %q, want %q", gap, got, want)
			}
		})
	}
}

func TestAPausedAgentSaysNothingWhenItIsStoppedOrBroughtBack(t *testing.T) {
	for _, before := range []CodexState{CodexIdle, CodexWorking} {
		eachLife(t, func(t *testing.T, r *lifeRig) {
			r.poll(CodexIdle, before, before)
			r.stops(workspace.StopForPause)
			r.gone(1)
			if err := r.h.ws.DropStopNote("stop"); err != nil {
				t.Fatal(err)
			}
			r.gone(5)
			if got := r.said(); got != "" {
				t.Errorf("a pause said %q", got)
			}
			if got := r.recent(); len(got) != 0 {
				t.Errorf("a paused agent is under Recent: %q", got)
			}
			r.startsAgain()
			r.comesUp()
			if got := r.said(); got != "" {
				t.Errorf("w said %q", got)
			}
			if got := r.recent(); len(got) != 0 {
				t.Errorf("a running agent is under Recent: %q", got)
			}
		})
	}
}

func TestADeadTmuxServerFinishesNoAgent(t *testing.T) {
	for _, alone := range []bool{false, true} {
		eachLife(t, func(t *testing.T, r *lifeRig) {
			r.alone = alone
			r.diesWithItsServer()
		})
	}
}

func (r *lifeRig) diesWithItsServer() {
	t := r.t
	t.Helper()
	r.others = []CodexPane{{Name: "other", State: CodexIdle, PaneID: "%7", Path: "/p", Runtime: "codex", Created: r.created}}
	r.poll(CodexIdle, CodexIdle)
	r.server = ""
	r.gone(2)
	r.n.StoppedByRestart = true
	r.gone(4)
	if got := r.said(); got != "" {
		t.Errorf("a dead tmux server said %q", got)
	}
	r.server = "200:2"
	r.startsAgain()
	r.comesUp()
	if got := r.said(); got != "" {
		t.Errorf("R said %q", got)
	}
	if got := r.recent(); strings.Contains(strings.Join(got, "\n"), "keen") {
		t.Errorf("a running agent is under Recent: %q", got)
	}
}

func TestAWrapUpAndAGreetingAreNotTheAgentsOwnTurns(t *testing.T) {
	eachLife(t, func(t *testing.T, r *lifeRig) {
		claim := func(until time.Time) {
			if err := r.h.ws.ClaimClose(workspace.CloseKey(r.h.project.ID, "keen"), workspace.CloseClaim{Token: "c", Session: "keen", Pane: "%1", Until: until}, r.at); err != nil {
				t.Fatal(err)
			}
		}
		r.poll(CodexIdle, CodexWorking, CodexWorking)
		claim(r.at.Add(time.Hour))
		r.poll(CodexWorking, CodexIdle, CodexIdle, CodexIdle)
		want := "keen finished"
		if !r.rings() {
			want = ""
		}
		if got := r.said(); got != want {
			t.Fatalf("its own turn, while :close waited, said %q, want %q", got, want)
		}
		r.poll(CodexWorking, CodexWorking, CodexIdle, CodexIdle, CodexIdle)
		if got := r.said(); got != "" {
			t.Errorf("the wrap-up said %q", got)
		}
		r.stops(workspace.StopForClose)
		r.gone(1)
		r.startsAgain()
		r.s.starts.greets("keen", time.Now())
		if err := r.h.ws.ReleaseClose(workspace.CloseKey(r.h.project.ID, "keen"), "c", r.at); err != nil {
			t.Fatal(err)
		}
		r.comesUp()
		r.poll(CodexWorking, CodexWorking, CodexIdle, CodexIdle, CodexIdle)
		if got := r.said(); got != "" {
			t.Errorf("Arbor's first message said %q", got)
		}
		r.turn()
	})
}

func TestAnAgentKeepsItsPlaceWhileItStartsAgain(t *testing.T) {
	eachLife(t, func(t *testing.T, r *lifeRig) {
		tracking.WriteProcess(r.h.tree.Get("1.1"), tracking.Written{Pane: tracking.Pane{Session: "first", ID: "%5", First: tracking.Proc{PID: 5, Start: "S5"}}})
		r.h.tree.Get("1.1").Paused, r.h.tree.Get("1.3").Paused = true, true
		order := func() string {
			var names []string
			for _, row := range r.s.AgentRows() {
				if row.ProjectID == r.h.project.ID && !row.Head && !row.Header {
					names = append(names, row.Name)
				}
			}
			return strings.Join(names, " ")
		}
		look := func(when string) {
			t.Helper()
			if got := order(); got != "first keen last" && got != "first last" {
				t.Errorf("%s: %q", when, got)
			}
		}
		r.poll(CodexIdle)
		look("before")
		r.stops(workspace.StopForRestart)
		r.gone(1)
		look("stopped")
		r.startsAgain()
		r.s.agents.Started = map[string]StartedAgent{"keen": {At: time.Now(), ProjectID: r.h.project.ID, Program: r.k.Program, Pane: "%1", PID: r.pid}}
		r.gone(1)
		look("starting")
		r.poll(CodexStarting)
		look("up")
	})
}

func TestCodexStartingItsServersIsNotWork(t *testing.T) {
	for _, c := range []struct {
		screen string
		want   CodexState
	}{
		{codexBootScreen, CodexStarting},
		{strings.Replace(codexBootScreen, "Booting MCP server: docs", "Starting MCP servers (1/3): docs", 1), CodexStarting},
		{strings.Replace(codexBootScreen, "Booting MCP server: docs", "Working", 1), CodexWorking},
		{"Booting MCP server: docs is what the log says\n" + strings.Replace(codexBootScreen, "Booting MCP server: docs", "Working", 1), CodexWorking},
	} {
		if got := CodexScreenState(c.screen); got != c.want {
			t.Errorf("%q reads %v, want %v", c.screen, got, c.want)
		}
	}
}
