package agentops

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type quitCall struct {
	session, pane string
	pid           int
	quit          programs.Quit
}

type quittingHost struct {
	*fakeHost
	quits   []quitCall
	stays   bool
	gone    bool
	why     string
	quitErr error
}

func (h *quittingHost) QuitStartedAgent(_ context.Context, session, pane string, pid int, q programs.Quit) (string, QuitTry, error) {
	h.quits = append(h.quits, quitCall{session, pane, pid, q})
	switch {
	case h.quitErr != nil:
		return "", QuitTry{}, h.quitErr
	case h.why != "":
		return "was stopped", QuitTry{Why: h.why}, nil
	case h.gone:
		return "had already ended", QuitTry{Entered: true, Quit: true}, nil
	case h.stays:
		return "was stopped", QuitTry{Entered: true}, nil
	}
	return "quit with its own " + q.Typed, QuitTry{Entered: true, Quit: true}, nil
}

var quittingPrograms = []struct{ runtime, shows string }{
	{"opencode", "Exit the app"},
	{"agy", "Exit the CLI"},
	{"grok", "Quit the application"},
}

var agyQuit = programs.Quit{ID: "antigravity", Typed: "/exit", Shows: "Exit the CLI", Picked: "> "}

func quitRig(t *testing.T, runtime string) (*State, *quittingHost, *tree.Node) {
	t.Helper()
	st, h := newState(t, newFakeProvider("x"))
	q := &quittingHost{fakeHost: h}
	st.host = q
	n := ownAgent(t, h, "keen", "keen", "/tmp/proj")
	n.AgentRuntime = runtime
	h.sources = map[string]SideSource{agentKey(n): {ListedPane: "%1"}}
	h.cursor = n.ID
	return st, q, n
}

func TestDQuitsAnAntigravityAgentWithItsOwnQuitAndForgetsIt(t *testing.T) {
	st, h, n := quitRig(t, "agy")
	drain(t, st, st.BeginDeleteAgent())
	if !st.StopPending() {
		t.Fatalf("d did not ask; notice %q", h.notice)
	}
	if q := st.StopPrompt(); !strings.Contains(q, "Delete keen? y/n (types /exit, its own quit, and ends its pane only if it does not quit)") {
		t.Errorf("prompt %q", q)
	}
	drain(t, st, st.StopKey(keyOf("y")))
	want := []quitCall{{"keen", "%1", 100, agyQuit}}
	if !reflect.DeepEqual(h.quits, want) || len(h.stopCalls) != 0 {
		t.Fatalf("quits %v, stops %v", h.quits, h.stopCalls)
	}
	if !n.EndedByYou || n.Status != tree.StatusKilled || n.Process.TmuxPID != 0 || len(h.deleted) != 1 {
		t.Errorf("node %+v, deleted %v", n, h.deleted)
	}
	if h.notice != "Deleted keen." {
		t.Errorf("notice %q", h.notice)
	}
}

func TestDEndsThePaneOfAnAgentThatDidNotQuitAndSaysSo(t *testing.T) {
	st, h, n := quitRig(t, "agy")
	h.stays = true
	drain(t, st, st.BeginDeleteAgent())
	drain(t, st, st.StopKey(keyOf("y")))
	if len(h.quits) != 1 || !n.EndedByYou || n.Status != tree.StatusKilled {
		t.Fatalf("quits %v, node %+v", h.quits, n)
	}
	if want := "Deleted keen. It did not quit with its own /exit, so Arbor ended its pane."; h.notice != want {
		t.Errorf("notice %q, want %q", h.notice, want)
	}
}

func TestDForgetsAnAgentWhosePaneHadAlreadyGone(t *testing.T) {
	st, h, n := quitRig(t, "agy")
	h.gone = true
	drain(t, st, st.BeginDeleteAgent())
	drain(t, st, st.StopKey(keyOf("y")))
	if !n.EndedByYou || h.notice != "Deleted keen." {
		t.Errorf("node %+v, notice %q", n, h.notice)
	}
}

func TestARefusedQuitForgetsNothing(t *testing.T) {
	st, h, n := quitRig(t, "agy")
	h.quitErr = fmt.Errorf("that is not the agent Arbor started: pane %%1 now runs another process")
	drain(t, st, st.BeginDeleteAgent())
	drain(t, st, st.StopKey(keyOf("y")))
	if n.EndedByYou || n.Status == tree.StatusKilled || len(h.deleted) != 0 {
		t.Errorf("node %+v, deleted %v", n, h.deleted)
	}
	if !strings.HasPrefix(h.notice, "Not deleted: keen: ") || !strings.Contains(h.notice, "another process") {
		t.Errorf("notice %q", h.notice)
	}
}

func TestDOnAPausedOrRestartStoppedAgentOfThoseProgramsOnlyForgetsIt(t *testing.T) {
	for _, p := range quittingPrograms {
		for _, state := range []string{"paused", "stopped"} {
			st, h, n := quitRig(t, p.runtime)
			if state == "paused" {
				n.Paused = true
			} else {
				n.StoppedByRestart = true
			}
			drain(t, st, st.BeginDeleteAgent())
			if q := st.StopPrompt(); !strings.Contains(q, "it is not running; this only forgets it") {
				t.Errorf("%s %s: prompt %q", p.runtime, state, q)
			}
			drain(t, st, st.StopKey(keyOf("y")))
			if len(h.quits) != 0 || len(h.stopCalls) != 0 || !n.EndedByYou {
				t.Errorf("%s %s: quits %v, stops %v, node %+v", p.runtime, state, h.quits, h.stopCalls, n)
			}
		}
	}
}

func TestDOnAnAgentOfThoseProgramsArborDidNotStartIsRefused(t *testing.T) {
	for _, p := range quittingPrograms {
		st, h, n := quitRig(t, p.runtime)
		n.Process = tree.Process{}
		drain(t, st, st.BeginDeleteAgent())
		if st.StopPending() || len(h.quits) != 0 || !strings.HasPrefix(h.notice, "Arbor has no record of starting this agent") {
			t.Errorf("%s: pending %v, quits %v, notice %q", p.runtime, st.StopPending(), h.quits, h.notice)
		}
	}
}
