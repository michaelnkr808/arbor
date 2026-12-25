package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestPinAutopilotRefusesEveryProgramButClaudeCodexAndOpenCode(t *testing.T) {
	good := agentsview.RestartRow{Key: "k", Name: "the lead", ProjectID: "p1", Runtime: "claude", State: "idle",
		ListID: "abc", SessionID: "conv", Cwd: "/w/p", TmuxName: "lead", Pane: "%4", PID: 77}
	for word, want := range map[string]string{"claude": "", "codex": "", "opencode": "", "grok": `"the lead" can't be handed to autopilot: Arbor hasn't built autopilot's done check and usage limit for Grok Build yet`, "zzz": `"the lead" can't be handed to autopilot: Arbor doesn't know this program, so it does nothing with it`} {
		r := good
		r.Runtime = word
		if _, why := autopilotUsable(r, ""); why != want {
			t.Errorf("%q: %q, want %q", word, why, want)
		}
		r.Worker = true
		if _, why := autopilotUsable(r, ""); want != "" && why != want {
			t.Errorf("%q worker: %q, want %q", word, why, want)
		}
		if _, why := autopilotUsable(r, ""); want == "" && word != "claude" && why != `"the lead" is a lead's worker` {
			t.Errorf("%q worker: %q, want it refused as a lead's worker", word, why)
		}
	}
}
