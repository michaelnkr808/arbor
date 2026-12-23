package agentops

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type endedCall struct {
	session, pane, runtime string
	found                  tmuxdesk.FoundAgent
}

type foundHost struct {
	*quittingHost
	found tmuxdesk.FoundAgent
	cant  string
	ended []endedCall
	try   QuitTry
}

func (h *foundHost) FindAgent(_ context.Context, session, pane, _ string) (tmuxdesk.FoundAgent, string, error) {
	return h.found, h.cant, nil
}

func (h *foundHost) EndFoundAgent(_ context.Context, session, pane, runtime string, found tmuxdesk.FoundAgent) (QuitTry, error) {
	h.ended = append(h.ended, endedCall{session, pane, runtime, found})
	return h.try, nil
}

func foundRig(t *testing.T, k programs.Kind) (*State, *foundHost, *tree.Node) {
	t.Helper()
	st, h := newState(t, newFakeProvider("x"))
	q := &foundHost{quittingHost: &quittingHost{fakeHost: h}, found: tmuxdesk.FoundAgent{PanePID: 4242, PID: 4242}, try: QuitTry{Entered: true, Quit: true}}
	st.host = q
	n, err := h.tree.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.ClaudeName, n.AgentRuntime = "keen", "keen", k.Runtime
	h.entries = []AgentEntry{{Key: k.RowKey("keen"), Runtime: k.Runtime, ID: "keen", Name: "keen", State: "idle", TmuxName: "keen", Worktree: "/tmp/proj"}}
	h.sources = map[string]SideSource{agentKey(n): {ListedPane: "%1", Folder: "/tmp/proj"}}
	h.psNow = map[int]string{4343: "Wed Dec 16 21:58:00 2026", 4242: "Wed Dec 16 21:57:41 2026"}
	h.cursor = n.ID
	return st, q, n
}

func programsFoundByPane(t *testing.T) []programs.Kind {
	var out []programs.Kind
	for _, k := range programs.All() {
		if !k.IsClaudeCode() {
			out = append(out, k)
		}
	}
	if len(out) != 5 {
		t.Fatalf("programs other than Claude Code: %d", len(out))
	}
	return out
}

func TestDQuitsAnAgentWhoseRecordWasLostByTheProcessInItsOwnPane(t *testing.T) {
	for _, k := range programsFoundByPane(t) {
		t.Run(k.Runtime, func(t *testing.T) {
			st, h, n := foundRig(t, k)
			drain(t, st, st.BeginDeleteAgent())
			if !st.StopPending() {
				t.Fatalf("d did not ask; notice %q", h.notice)
			}
			how := "(types /exit, its own quit, and ends its pane only if it does not quit)"
			if !k.Quit().Set() {
				how = "(ends the agent)"
			}
			q := st.StopPrompt()
			if !strings.HasPrefix(q, "Arbor has no record of starting keen; it found its process in its own tmux pane. Delete it? y/n "+how) || strings.Contains(q, "didn't start") {
				t.Errorf("prompt %q", q)
			}
			drain(t, st, st.StopKey(keyOf("y")))
			if want := []endedCall{{"keen", "%1", k.Runtime, h.found}}; !reflect.DeepEqual(h.ended, want) || len(h.quits) != 0 || len(h.stopCalls) != 0 {
				t.Fatalf("ended %+v, quits %v, stops %v, notice %q", h.ended, h.quits, h.stopCalls, h.notice)
			}
			if !n.EndedByYou || n.Status != tree.StatusKilled || h.notice != "Deleted keen." {
				t.Errorf("node %+v, notice %q", n, h.notice)
			}
		})
	}
}

func TestDOnAnAgentWhoseRecordWasLostEndsNothingItCantProve(t *testing.T) {
	for _, k := range programsFoundByPane(t) {
		for name, c := range map[string]struct {
			set  func(*foundHost, *tree.Node)
			want string
		}{
			"arbor's own session": {func(h *foundHost, _ *tree.Node) { h.ownSession = "keen" }, inOwnSessionWords},
			"another folder": {func(_ *foundHost, n *tree.Node) { n.WorktreePath = "/tmp/elsewhere" },
				"Arbor can't confirm which running agent this is (its folder doesn't match what Arbor recorded), so nothing was ended"},
			"pane moved": {func(h *foundHost, _ *tree.Node) { h.cant = "its pane is not in its own tmux session now" },
				"Arbor can't confirm which running agent this is (its pane is not in its own tmux session now), so nothing was ended"},
			"no process": {func(h *foundHost, _ *tree.Node) { delete(h.psNow, 4242) },
				"Arbor can't confirm which running agent this is (the process in its pane has ended), so nothing was ended"},
		} {
			t.Run(k.Runtime+" "+name, func(t *testing.T) {
				st, h, n := foundRig(t, k)
				c.set(h, n)
				drain(t, st, st.BeginDeleteAgent())
				if st.StopPending() || h.notice != c.want || len(h.ended) != 0 || len(h.quits) != 0 || len(h.stopCalls) != 0 || n.EndedByYou {
					t.Errorf("pending %v, notice %q, quits %v, stops %v", st.StopPending(), h.notice, h.quits, h.stopCalls)
				}
			})
		}
		t.Run(k.Runtime+" another process at y", func(t *testing.T) {
			st, h, n := foundRig(t, k)
			drain(t, st, st.BeginDeleteAgent())
			if !st.StopPending() {
				t.Fatalf("d did not ask; notice %q", h.notice)
			}
			h.psNow[4242] = "Thu Dec 17 08:00:00 2026"
			drain(t, st, st.StopKey(keyOf("y")))
			if len(h.ended) != 0 || len(h.quits) != 0 || len(h.stopCalls) != 0 || n.EndedByYou || !strings.HasPrefix(h.notice, "Not deleted: keen: its pane runs another process now") {
				t.Errorf("quits %v, stops %v, notice %q", h.quits, h.stopCalls, h.notice)
			}
		})
	}
}

func TestDOnAnAgentWithNoPaneToProveKeepsTheRefusal(t *testing.T) {
	for _, k := range programsFoundByPane(t) {
		st, h, n := foundRig(t, k)
		h.sources = nil
		drain(t, st, st.BeginDeleteAgent())
		want := "Arbor has no record of starting this agent and can't tell which process it is, so it can't end it. Show it with Enter and quit it there"
		if st.StopPending() || h.notice != want || len(h.ended) != 0 || len(h.quits) != 0 || len(h.stopCalls) != 0 || n.EndedByYou || h.nowReads != 0 {
			t.Errorf("%s: pending %v, notice %q, quits %v, stops %v, reads %d", k.Runtime, st.StopPending(), h.notice, h.quits, h.stopCalls, h.nowReads)
		}
	}
}

func TestDOnAnAgentBelowAShellSaysTheTerminalStays(t *testing.T) {
	for _, k := range programsFoundByPane(t) {
		for name, c := range map[string]struct {
			try  QuitTry
			want string
		}{
			"quit":      {QuitTry{Entered: true, Quit: true}, "Deleted keen. Only its agent process ended, your terminal is as it was."},
			"stays":     {QuitTry{Entered: true}, "Deleted keen. It did not quit with its own /exit, so Arbor stopped its process. Only its agent process ended, your terminal is as it was."},
			"not typed": {QuitTry{Why: "Arbor did not type /exit: it is working"}, "Deleted keen. Arbor did not type /exit: it is working, so it stopped its process. Only its agent process ended, your terminal is as it was."},
		} {
			if !k.Quit().Set() {
				c.try, c.want = QuitTry{}, "Deleted keen. Only its agent process ended, your terminal is as it was."
			}
			st, h, n := foundRig(t, k)
			h.found, h.try = tmuxdesk.FoundAgent{PanePID: 4242, PID: 4343, Shell: true}, c.try
			drain(t, st, st.BeginDeleteAgent())
			q := st.StopPrompt()
			if !strings.HasPrefix(q, "Arbor has no record of starting keen; it found its process below a shell in its tmux pane. Delete it? y/n (") || !strings.Contains(q, "your terminal stays") || strings.Contains(q, "ends its pane") {
				t.Errorf("%s: prompt %q", k.Runtime, q)
			}
			drain(t, st, st.StopKey(keyOf("y")))
			if want := []endedCall{{"keen", "%1", k.Runtime, h.found}}; !reflect.DeepEqual(h.ended, want) || len(h.stopCalls) != 0 || !n.EndedByYou || h.notice != c.want {
				t.Errorf("%s %s: ended %+v, stops %v, notice %q", k.Runtime, name, h.ended, h.stopCalls, h.notice)
			}
		}
	}
}

func TestDEndsNothingWhenAnotherAgentRunsInTheSameShellAtTheAnswer(t *testing.T) {
	for _, k := range programsFoundByPane(t) {
		for name, change := range map[string]func(*foundHost){
			"gone":       func(h *foundHost) { h.cant = "no " + k.Name + " process runs in its pane now" },
			"another":    func(h *foundHost) { h.found.PID = 4444; h.psNow[4444] = "Wed Dec 16 22:58:00 2026" },
			"reused pid": func(h *foundHost) { h.psNow[4343] = "Wed Dec 16 22:58:00 2026" },
		} {
			st, h, n := foundRig(t, k)
			h.found = tmuxdesk.FoundAgent{PanePID: 4242, PID: 4343, Shell: true}
			drain(t, st, st.BeginDeleteAgent())
			change(h)
			drain(t, st, st.StopKey(keyOf("y")))
			if len(h.ended) != 0 || len(h.quits) != 0 || len(h.stopCalls) != 0 || n.EndedByYou || !strings.HasPrefix(h.notice, "Not deleted: keen: ") {
				t.Errorf("%s %s: ended %+v, notice %q", k.Runtime, name, h.ended, h.notice)
			}
		}
	}
}
