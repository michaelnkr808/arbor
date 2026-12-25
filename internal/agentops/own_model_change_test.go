package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestOnlyAModelThePersonSetIsTheirSwitch(t *testing.T) {
	later := startedAt.Add(time.Minute)
	for name, c := range map[string]struct {
		had, from, seen, live string
		set                   string
		setAt                 time.Time
		want                  string
	}{
		"a fallback from the identity's alias":     {"opus", tree.ModelOfIdentity, "", "claude-sonnet-4-5", "", time.Time{}, "opus"},
		"a fallback from a full name":              {"claude-opus-4-5", tree.ModelPicked, "", "claude-sonnet-4-5", "", time.Time{}, "claude-opus-4-5"},
		"a mode that runs both":                    {"opusplan", tree.ModelOfIdentity, "", "claude-sonnet-4-5", "", time.Time{}, "opusplan"},
		"the default's plan mode":                  {"", tree.ModelUnnamed, "claude-sonnet-4-5", "claude-opus-4-5", "", time.Time{}, ""},
		"the person set the mode, not the model":   {"", tree.ModelUnnamed, "claude-opus-4-5", "claude-sonnet-4-5", "Opus Plan Mode", later, ""},
		"the person set it":                        {"opus", tree.ModelOfIdentity, "", "claude-sonnet-4-5", "Sonnet 4.5", later, "claude-sonnet-4-5"},
		"the person set it before this start":      {"opus", tree.ModelOfIdentity, "", "claude-sonnet-4-5", "Sonnet 4.5", startedAt.Add(-time.Minute), "opus"},
		"no program goes up from Sonnet by itself": {"sonnet", tree.ModelOfIdentity, "", "claude-opus-4-5", "", time.Time{}, "claude-opus-4-5"},
		"another family is a switch":               {"opus", tree.ModelOfIdentity, "", "claude-haiku-4-5", "", time.Time{}, "claude-haiku-4-5"},
	} {
		n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: tree.RuntimeClaude, AgentModel: c.had, ModelFrom: c.from, ModelSeen: c.seen}
		n.Process.TmuxSession, n.Process.ProcAt = "lit", startedAt.UnixMilli()
		followModel(n, AgentEntry{LiveModel: c.live, LiveModelAt: later.Add(time.Minute), TellsSwitch: true, SwitchedTo: c.set, SwitchedAt: c.setAt})
		if n.AgentModel != c.want || (n.ModelFrom == tree.ModelPicked) != (c.want != c.had || c.from == tree.ModelPicked) {
			t.Errorf("%s: recorded %q from %q, want %q", name, n.AgentModel, n.ModelFrom, c.want)
		}
	}
}
