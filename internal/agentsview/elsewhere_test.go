package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestASaysWhereTheQuestionIsWhileThePaneShowsTheListOfAgents(t *testing.T) {
	for _, tc := range []struct {
		state claudecode.State
		where error
		want  string
	}{
		{claudecode.StateNeedsYou, tmuxdesk.ErrAgentView, "Claude Code's list of agents; press Enter here, open the conversation there, then answer it"},
		{claudecode.StateNeedsYou, tmuxdesk.ErrOtherOnPane, "moved to the background; press Enter here, open the conversation there, then answer it"},
		{claudecode.StateNeedsYou, nil, "No numbered options to answer here"},
		{claudecode.StateIdle, tmuxdesk.ErrAgentView, "No numbered options to answer here"},
	} {
		r := newAnswerRig(t, idleClaudeScreen)
		s := &r.s.agents.Sessions[0]
		s.State, s.Parked = tc.state, claudecode.Parked{Job: parkedID, Elsewhere: tc.where}
		cmd, _ := r.key("A")
		r.run(t, cmd)
		if r.s.agents.Answer.Mode.On || !strings.HasSuffix(r.h.notice, tc.want) {
			t.Errorf("%s, %v: %q", tc.state, tc.where, r.h.notice)
		}
	}
}
