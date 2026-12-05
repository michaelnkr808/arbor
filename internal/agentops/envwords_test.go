package agentops

import (
	"testing"
)

// An agent started with its own Code Mode setting (an environment setting on
// the Command line): the headless copy of its session that writes
// the fold or ship summary uses the agent's value, not Arbor's or the owner's.
func TestTheFoldSummaryCopyUsesTheAgentsOwnCodeMode(t *testing.T) {
	for flags, want := range map[string]string{
		"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 --chrome": "0",
		"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=1":          "1",
		"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=":           "0", // empty is off, not "the owner's"
		"--chrome":                                      "",
		"":                                              "",
	} {
		r := newFoldRig(t, false)
		r.child.AgentFlags = flags
		r.open(t)
		if got := r.fake.LastRequest().CodeMode; got != want {
			t.Errorf("%q: the summary request's Code Mode = %q, want %q", flags, got, want)
		}
	}
}

func TestPlansCarryTheAgentsFlags(t *testing.T) {
	r := newFoldRig(t, true)
	r.child.AgentFlags = "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0"
	p, why := r.st.planOwn(r.child, true)
	if why != "" || p.Flags != r.child.AgentFlags {
		t.Errorf("ship plan flags = %q (%q)", p.Flags, why)
	}
}
