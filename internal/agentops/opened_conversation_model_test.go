package agentops

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAnOlderConversationIsNotJudgedOnWhatWasReadBeforeTheStart(t *testing.T) {
	for name, c := range map[string]struct {
		read time.Duration
		conv string
		want string
	}{
		"read before the start":   {-time.Second, "b", "opus"},
		"a file not yet read":     {time.Second, "", "opus"},
		"the one it started in":   {time.Second, "a", "opus"},
		"another one, read since": {time.Second, "b", "claude-haiku-4-5"},
	} {
		n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: tree.RuntimeClaude, AgentModel: "opus", ModelFrom: tree.ModelOfIdentity, ResumeID: "a"}
		n.Process.TmuxSession, n.Process.ProcAt = "lit", startedAt.UnixMilli()
		followModel(n, AgentEntry{TellsSwitch: true, LiveModel: "claude-haiku-4-5", LiveModelAt: startedAt.Add(-time.Hour),
			LiveConv: c.conv, LiveConvBegan: startedAt.Add(-2 * time.Hour), LiveReadAt: startedAt.Add(c.read)})
		if n.AgentModel != c.want {
			t.Errorf("%s: recorded %q, want %q", name, n.AgentModel, c.want)
		}
	}
}

func TestCodexIsRecordedOnTheModelItsScreenShowsInAnOlderConversation(t *testing.T) {
	n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: programs.ByID(programs.IDCodex).Runtime, AgentModel: "gpt-6-luna", ModelFrom: tree.ModelPicked}
	n.Process.TmuxSession, n.Process.ProcAt = "lit", startedAt.UnixMilli()
	for i, live := range []string{"gpt-6-sol", "gpt-6-terra"} {
		if followModel(n, AgentEntry{LiveModel: live, LiveModelAt: startedAt.Add(time.Duration(i+1) * time.Minute)}); n.AgentModel != live {
			t.Errorf("recorded %q, want %q", n.AgentModel, live)
		}
	}
}

func TestTheConversationAModelBelongsToIsInTheSavedRecord(t *testing.T) {
	m := tree.NewManager("root")
	n, err := m.AddAgentNode(tree.RootID, "lit", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.ModelConv, n.ModelConvAt = "c1", true, "a", 7
	n.KeepModelPick(9)
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, m.State()); err != nil {
		t.Fatal(err)
	}
	loaded, err := tree.Load(path)
	if err != nil || loaded.Nodes[n.ID] == nil {
		t.Fatalf("%v", err)
	}
	if g := loaded.Nodes[n.ID]; g.ModelConv != "a" || g.ModelConvAt != 7 || len(g.ModelPicks) != 1 || g.ModelPicks[0] != n.ModelPicks[0] {
		t.Errorf("saved %+v", g)
	}
}

func TestAConversationOpenedAgainGivesBackWhatWasPickedInIt(t *testing.T) {
	opencode := programs.ByID(programs.IDOpenCode).Runtime
	for name, c := range map[string]struct {
		runtime, model, from, set string
		answers                   []string
		want, wantFrom            string
	}{
		"plan mode, answered":            {tree.RuntimeClaude, "opus", tree.ModelOfIdentity, "Opus Plan Mode", []string{"claude-sonnet-4-5"}, "opusplan", tree.ModelPicked},
		"plan mode, not answered":        {tree.RuntimeClaude, "opus", tree.ModelOfIdentity, "Opus Plan Mode", nil, "opusplan", tree.ModelPicked},
		"the default picked, answered":   {tree.RuntimeClaude, "haiku", tree.ModelOfIdentity, "Default (recommended)", []string{"claude-opus-4-5"}, "", tree.ModelDefault},
		"the default from the start":     {tree.RuntimeClaude, "", tree.ModelUnnamed, "", []string{"claude-opus-4-5"}, "", tree.ModelUnnamed},
		"an identity's 1M context":       {tree.RuntimeClaude, "opus[1m]", tree.ModelOfIdentity, "", []string{"claude-opus-4-5"}, "opus[1m]", tree.ModelOfIdentity},
		"an identity's plan mode":        {tree.RuntimeClaude, "opusplan", tree.ModelOfIdentity, "", []string{"claude-opus-4-5", "claude-sonnet-4-5"}, "opusplan", tree.ModelOfIdentity},
		"OpenCode, an identity's effort": {opencode, "opencode/pear#high", tree.ModelOfIdentity, "", []string{"opencode/pear"}, "opencode/pear#high", tree.ModelOfIdentity},
	} {
		for _, restarted := range []bool{false, true} {
			n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: c.runtime, AgentModel: c.model, ModelFrom: c.from, ResumeID: "a"}
			n.Process.TmuxSession, n.Process.ProcAt = "lit", startedAt.UnixMilli()
			now := startedAt
			started := AgentEntry{StartedHere: true, StartedModel: c.model, StartedFrom: c.from, TellsSwitch: c.runtime == tree.RuntimeClaude}
			look := func(e AgentEntry) {
				for range 2 {
					now = now.Add(time.Second)
					e.StartedHere, e.StartedModel, e.StartedFrom, e.TellsSwitch, e.LiveReadAt = true, started.StartedModel, started.StartedFrom, started.TellsSwitch, now
					recordStartedWith(n, e)
					followModel(n, e)
				}
			}
			own := AgentEntry{LiveConv: "a", LiveConvBegan: startedAt.Add(time.Millisecond)}
			look(own)
			if c.set != "" {
				now = now.Add(time.Second)
				own.SwitchedTo, own.SwitchedAt = c.set, now
				look(own)
			}
			for _, live := range c.answers {
				now = now.Add(time.Second)
				own.LiveModel, own.LiveModelAt = live, now
				look(own)
			}
			other := "claude-haiku-4-5"
			if c.runtime == opencode {
				other = "opencode/quince"
			}
			look(AgentEntry{LiveConv: "b", LiveConvBegan: startedAt.Add(-time.Hour), LiveModel: other, LiveModelAt: startedAt.Add(-time.Minute)})
			if n.AgentModel != other {
				t.Errorf("%s: the older conversation is recorded on %q", name, n.AgentModel)
			}
			if restarted {
				now = now.Add(time.Second)
				n.ResumeID = "b"
				tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Session: "lit"}, At: now})
				started.StartedModel, started.StartedFrom = n.AgentModel, n.ModelFrom
				look(AgentEntry{LiveConv: "b", LiveConvBegan: startedAt.Add(-time.Hour), LiveModel: other, LiveModelAt: startedAt.Add(-time.Minute)})
			}
			look(own)
			if n.AgentModel != c.want || n.ModelFrom != c.wantFrom {
				t.Errorf("%s, started again meanwhile %v: recorded %q from %q, want %q from %q", name, restarted, n.AgentModel, n.ModelFrom, c.want, c.wantFrom)
			}
		}
	}
}

func TestWhatWasSaidInAConversationSinceItWasLeftIsHeard(t *testing.T) {
	left, began := startedAt.Add(time.Minute), startedAt.Add(time.Hour)
	for name, c := range map[string]struct {
		live, set     string
		liveAt, setAt time.Time
		want          string
	}{
		"nothing":                         {"claude-sonnet-4-5", "", startedAt, time.Time{}, "opusplan"},
		"an answer elsewhere, on another": {"claude-haiku-4-5", "", left.Add(time.Minute), time.Time{}, "claude-haiku-4-5"},
		"a switch since it is open again": {"claude-sonnet-4-5", "Haiku 4.5", startedAt, began.Add(time.Minute), "haiku"},
	} {
		n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: tree.RuntimeClaude, AgentModel: "claude-fable-5-2", ModelFrom: tree.ModelPicked, ModelConv: "b",
			ModelPicks: []tree.ModelPick{{Conv: "a", Model: "opusplan", From: tree.ModelPicked, Switched: true, SetAt: startedAt.UnixMilli(), LeftAt: left.UnixMilli()}}}
		n.Process.TmuxSession, n.Process.ProcAt = "lit", began.UnixMilli()
		followModel(n, AgentEntry{TellsSwitch: true, LiveConv: "a", LiveConvBegan: startedAt, LiveReadAt: began.Add(2 * time.Minute),
			LiveModel: c.live, LiveModelAt: c.liveAt, SwitchedTo: c.set, SwitchedAt: c.setAt})
		if n.AgentModel != c.want {
			t.Errorf("%s: recorded %q, want %q", name, n.AgentModel, c.want)
		}
	}
}
