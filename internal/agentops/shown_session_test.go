package agentops

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type showingHost struct {
	*quittingHost
	id, why string
}

func (h *showingHost) ShownSession(context.Context, *tree.Node, string, []string, []string) (id, why string) {
	return h.id, h.why
}

type sameSession struct{ *quittingHost }

func (h *sameSession) ShownSession(_ context.Context, n *tree.Node, _ string, _, _ []string) (id, why string) {
	return n.ResumeID, ""
}

func namedID(t *testing.T, k programs.Kind) string {
	t.Helper()
	id, err := tmuxdesk.NewNamedSessionID(k)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func eachNamed(t *testing.T, run func(t *testing.T, r *foldRig, h *showingHost, k programs.Kind, own, other string)) {
	t.Helper()
	for _, k := range programs.All() {
		if !k.Learns(programs.ConversationNamed) {
			continue
		}
		t.Run(k.ID, func(t *testing.T) {
			r := newFoldRig(t, true)
			own, other := namedID(t, k), namedID(t, k)
			n := r.child
			n.AgentRuntime, n.ResumeID, n.ClaudeID, n.LiveKey = k.Runtime, own, "add-b", k.RowKey("add-b")
			r.h.sources = map[string]SideSource{n.LiveKey: {Folder: r.cwt, ListedPane: "%5"}}
			h := &showingHost{quittingHost: &quittingHost{fakeHost: r.h}, id: own}
			r.st.host = h
			run(t, r, h, k, own, other)
		})
	}
}

func namedRow(r *foldRig, k programs.Kind) RestartRow {
	return RestartRow{Key: k.RowKey("add-b"), Name: "add-b", Project: "Proj", Runtime: k.Runtime, State: "idle", ListID: "add-b", Cwd: r.cwt, TmuxName: "add-b", Pane: "%5"}
}

func TestWBringsBackTheSessionThatWasOnTheScreen(t *testing.T) {
	eachNamed(t, func(t *testing.T, r *foldRig, h *showingHost, k programs.Kind, own, other string) {
		h.id = other
		r.paused(t)
		if n := r.child; n.ResumeID != other || !slices.Contains(n.PrevResumeIDs, own) {
			t.Fatalf("paused in %q, before it %v", n.ResumeID, n.PrevResumeIDs)
		}
		h.id, h.why = "", "a paused agent has no screen"
		r.pause(t)
		if want := []resumeCall{{k.Runtime, other, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
			t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
		}
	})
}

func TestWLeavesTheAgentRunningWhenItCantTellWhatIsOnTheScreen(t *testing.T) {
	eachNamed(t, func(t *testing.T, r *foldRig, h *showingHost, k programs.Kind, own, other string) {
		h.id, h.why = "", "its screen shows no session"
		r.pause(t)
		if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, h.why) || !strings.Contains(r.h.notice, k.Name) {
			t.Errorf("w: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
		}
		if run := r.st.planRestart([]RestartRow{namedRow(r, k)}); len(run.Items) != 0 || len(run.Skipped) != 1 || !strings.Contains(run.Skipped[0].Why, h.why) {
			t.Errorf(":restart: items %v skipped %v", run.Items, run.Skipped)
		}
		h.id, h.why = own, ""
		r.pause(t)
		if !r.st.AgentFoldOpen() {
			t.Fatalf("no question: %q", r.h.notice)
		}
		h.id, h.why = "", "its screen shows no session"
		r.press(t, "y")
		if r.st.AgentFoldOpen() || r.child.Paused || len(h.quits) != 0 || !strings.Contains(r.h.notice, h.why) {
			t.Errorf("y: open %v paused %v quits %v notice %q", r.st.AgentFoldOpen(), r.child.Paused, h.quits, r.h.notice)
		}
		if n := r.child; n.ResumeID != own || len(n.PrevResumeIDs) != 0 {
			t.Errorf("record %q %v", n.ResumeID, n.PrevResumeIDs)
		}
	})
}

func TestASessionAnotherAgentHasIsNotTakenFromTheScreen(t *testing.T) {
	eachNamed(t, func(t *testing.T, r *foldRig, h *showingHost, _ programs.Kind, own, other string) {
		b, err := r.h.tree.AddAgentNode(tree.RootID, "b", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		b.AgentRuntime, b.ResumeID = r.child.AgentRuntime, other
		h.id = other
		r.pause(t)
		if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "another agent's record") {
			t.Errorf("w: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
		}
	})
}

func TestRestartContinuesTheSessionOnTheScreen(t *testing.T) {
	eachNamed(t, func(t *testing.T, r *foldRig, h *showingHost, k programs.Kind, own, other string) {
		h.id = other
		r.h.restartRows = []RestartRow{namedRow(r, k)}
		r.beginRestart(t)
		r.press(t, "y")
		if want := []resumeCall{{k.Runtime, other, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
			t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
		}
		if n := r.child; n.ResumeID != other || !slices.Contains(n.PrevResumeIDs, own) {
			t.Errorf("record %q %v", n.ResumeID, n.PrevResumeIDs)
		}
	})
}

func TestCloseNamesTheSessionOnTheScreenAndNeverWaitsOnIt(t *testing.T) {
	eachNamed(t, func(t *testing.T, r *foldRig, h *showingHost, k programs.Kind, own, other string) {
		r.h.polled = true
		r.h.restartRows = []RestartRow{namedRow(r, k)}
		h.id = other
		if _, id, why := r.st.RowConversation(k.RowKey("add-b")); id != other || why != "" {
			t.Errorf("moved: %q %q", id, why)
		}
		h.id, h.why = "", "its screen shows no session"
		if _, id, why := r.st.RowConversation(k.RowKey("add-b")); id != own || why != "" {
			t.Errorf("can't tell: %q %q", id, why)
		}
		if why := r.st.RestartRefusal(k.RowKey("add-b")); why != "" {
			t.Errorf(":close is refused: %q", why)
		}
	})
}

func TestWLeavesAnAntigravityAgentRunningWhenItsProcessHasAnotherConversationOpen(t *testing.T) {
	agy := agyHome(t)
	r := newFoldRig(t, true)
	agyChild(r)
	agyWrote(t, agy, r.cwt, agyConv, time.Minute)
	r.child.ResumeID = agyConv
	agyAgentHolds(agyOther)
	r.pause(t)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, agyOther) || !strings.Contains(r.h.notice, "open the old conversation again in Antigravity") {
		t.Errorf("w: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	agyRunning = nil
	agyAgentHolds(agyConv)
	r.pause(t)
	if !r.st.AgentFoldOpen() {
		t.Errorf("in its own conversation: %q", r.h.notice)
	}
}

func TestTheQuestionClosesWhenYFindsItCantBePaused(t *testing.T) {
	r := newFoldRig(t, true)
	r.pause(t)
	if !r.st.AgentFoldOpen() {
		t.Fatalf("no question: %q", r.h.notice)
	}
	r.h.sources = map[string]SideSource{agentKey(r.child): {Folder: r.cwt, ListedPane: "%5"}}
	r.press(t, "y")
	if r.st.AgentFoldOpen() || r.child.Paused || !strings.HasPrefix(r.h.notice, "Not paused") {
		t.Errorf("open %v paused %v notice %q", r.st.AgentFoldOpen(), r.child.Paused, r.h.notice)
	}
}

func TestWNamesTheWayOutAfterAnAntigravityAgentWentOnInANewConversation(t *testing.T) {
	agy := agyHome(t)
	r := newFoldRig(t, true)
	agyChild(r)
	agyRan(t, agy, r.cwt, agyConv, time.Minute)
	polled(r.h, agyListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	agyRan(t, agy, r.cwt, agyOther, 2*time.Minute)
	r.pause(t)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "open the old conversation again in Antigravity") {
		t.Errorf("w: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	agyRan(t, agy, r.cwt, agyConv, 3*time.Minute)
	r.pause(t)
	if !r.st.AgentFoldOpen() {
		t.Errorf("w after the old one was opened again: %q", r.h.notice)
	}
}
