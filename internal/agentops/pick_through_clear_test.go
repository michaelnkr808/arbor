package agentops

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAPickSeenOnceOutlivesANewConversation(t *testing.T) {
	for _, k := range programs.All() {
		before, after := "make/one", "make/two"
		if k.IsClaudeCode() {
			before, after = "claude-opus-4-5", "claude-sonnet-4-5"
		}
		for _, c := range []struct{ model, from string }{
			{before, tree.ModelOfIdentity}, {before, tree.ModelPicked}, {"", tree.ModelUnnamed}, {"", tree.ModelDefault},
		} {
			n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: k.Runtime, AgentRole: "Lit", AgentModel: c.model, ModelFrom: c.from}
			n.Process.TmuxSession, n.Process.ProcAt = "lit", startedAt.UnixMilli()
			at := startedAt
			poll := func(live, set string, setAt time.Time) {
				at = at.Add(time.Minute)
				e := AgentEntry{StartedRole: "Lit", StartedModel: c.model, StartedFrom: c.from, LiveModel: live, TellsSwitch: k.IsClaudeCode(), SwitchedTo: set, SwitchedAt: setAt}
				if live != "" {
					e.LiveModelAt = at
				}
				recordStartedWith(n, e)
				followModel(n, e)
			}
			poll(before, "", time.Time{})
			set, setAt := "", time.Time{}
			if k.IsClaudeCode() {
				set, setAt = "Sonnet 4.5", at.Add(time.Second)
			}
			poll(after, set, setAt)
			for _, live := range []string{"", after, after} {
				poll(live, "", time.Time{})
				if n.AgentModel != after || n.ModelFrom != tree.ModelPicked || n.ModelRan != "" {
					t.Errorf("%s from %q, a new conversation answering on %q: recorded %q from %q, unexplained %q", k.Name, c.from, live, n.AgentModel, n.ModelFrom, n.ModelRan)
				}
			}
		}
	}
}

func TestAModelPickedOnTheScreenOutlivesANewConversation(t *testing.T) {
	for _, id := range []string{programs.IDGrok, programs.IDAntigravity, programs.IDMuse} {
		k := programs.ByID(id)
		n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: k.Runtime, AgentModel: "first", ModelFrom: tree.ModelOfIdentity}
		n.Process.TmuxPID = 70
		for _, shown := range []string{"First", "Second", "", "Second"} {
			e := AgentEntry{StartedModel: "first", StartedFrom: tree.ModelOfIdentity, ShownModel: shown, ShownPID: 70}
			recordStartedWith(n, e)
			followModel(n, e)
		}
		if n.ModelSeen != "First" || n.ModelShown != "Second" {
			t.Errorf("%s: seen %q, shown %q", k.Name, n.ModelSeen, n.ModelShown)
		}
	}
}

func TestAPickIsRecordedBeforeItsFirstAnswer(t *testing.T) {
	for _, had := range []struct{ model, from string }{{"opus", tree.ModelOfIdentity}, {"opusplan", tree.ModelPicked}, {"", tree.ModelUnnamed}} {
		n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: tree.RuntimeClaude, AgentModel: had.model, ModelFrom: had.from}
		n.Process.TmuxSession, n.Process.ProcAt = "lit", startedAt.UnixMilli()
		followModel(n, AgentEntry{TellsSwitch: true, SwitchedTo: "Sonnet 4.5", SwitchedAt: startedAt.Add(time.Minute)})
		if n.AgentModel != "sonnet" || n.ModelFrom != tree.ModelPicked {
			t.Errorf("on %q: recorded %q from %q", had.model, n.AgentModel, n.ModelFrom)
		}
		recordStartedWith(n, AgentEntry{StartedModel: had.model, StartedFrom: had.from})
		followModel(n, AgentEntry{TellsSwitch: true, LiveModel: "claude-sonnet-4-5", LiveModelAt: startedAt.Add(time.Hour)})
		if n.AgentModel != "claude-sonnet-4-5" || n.ModelRan != "" {
			t.Errorf("on %q, after /clear: recorded %q, unexplained %q", had.model, n.AgentModel, n.ModelRan)
		}
	}
}

func TestAChangeNobodyExplainsIsRememberedAsWhatItRuns(t *testing.T) {
	for name, c := range map[string]struct {
		had, from, seen string
		lives           []string
		want            string
	}{
		"the identity's Opus went to Sonnet": {"opus", tree.ModelOfIdentity, "", []string{"claude-opus-4-5", "claude-sonnet-4-5"}, "claude-sonnet-4-5"},
		"and came back":                      {"opus", tree.ModelOfIdentity, "", []string{"claude-sonnet-4-5", "claude-opus-4-5"}, ""},
		"a picked one":                       {"claude-opus-4-5", tree.ModelPicked, "", []string{"claude-sonnet-4-5", "claude-sonnet-4-5"}, "claude-sonnet-4-5"},
		"another family":                     {"opus", tree.ModelPicked, "", []string{"claude-haiku-4-5", "claude-haiku-4-5"}, "claude-haiku-4-5"},
		"the plan mode covers both":          {"opusplan", tree.ModelOfIdentity, "", []string{"claude-sonnet-4-5", "claude-opus-4-5"}, ""},
		"the default covers both":            {"", tree.ModelDefault, "", []string{"claude-opus-4-5", "claude-sonnet-4-5"}, ""},
		"no record of where it came from":    {"opus", "", "", []string{"claude-haiku-4-5"}, ""},
	} {
		n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: tree.RuntimeClaude, AgentModel: c.had, ModelFrom: c.from}
		n.Process.TmuxSession, n.Process.ProcAt = "lit", startedAt.UnixMilli()
		for i, live := range c.lives {
			followModel(n, AgentEntry{TellsSwitch: true, LiveModel: live, LiveModelAt: startedAt.Add(time.Duration(i+1) * time.Minute)})
		}
		if n.ModelRan != c.want {
			t.Errorf("%s: %q, want %q", name, n.ModelRan, c.want)
		}
	}
}

func TestAPickSeenOnceIsInTheSavedRecord(t *testing.T) {
	m := tree.NewManager("root")
	n, err := m.AddAgentNode(tree.RootID, "lit", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.ModelRan, n.ModelSet, n.ModelSetAt, n.ModelSwitched = "c1", true, "claude-sonnet-4-5", "sonnet", 7, true
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, m.State()); err != nil {
		t.Fatal(err)
	}
	loaded, err := tree.Load(path)
	if err != nil || loaded.Nodes[n.ID] == nil {
		t.Fatalf("%v", err)
	}
	if g := loaded.Nodes[n.ID]; g.ModelRan != n.ModelRan || g.ModelSet != n.ModelSet || g.ModelSetAt != 7 || !g.ModelSwitched {
		t.Errorf("saved %+v", g)
	}
}
