package app

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/common"
)

var outcomeFromText = func(m *Model, it *pauseItem, refused string) agentops.Outcome {
	resume := m.pauseAll == nil || m.pauseAll.resume
	said := refused
	if said == "" {
		said = m.notice
	}
	if !resume {
		return agentops.Outcome{Kind: agentops.NotPaused, Reason: pauseNotPausedWhy(said, it.name)}
	}
	switch {
	case refused == "" && strings.HasPrefix(m.notice, "Resumed "+it.name+" ") && strings.Contains(m.notice, "started fresh"):
		return agentops.Outcome{Kind: agentops.CameBackFresh}
	case refused == "" && !strings.HasPrefix(m.notice, "Not resumed: "+it.name+": "):
		return agentops.Outcome{}
	}
	o := agentops.Outcome{Kind: agentops.NotBack, Reason: resumeNotBackWhy(said, it.name)}
	switch {
	case strings.Contains(said, agentops.BeingBroughtBackElsewhere):
		o.Refusal, o.Reason = agentops.ClaimedElsewhere, agentops.BeingBroughtBackElsewhere
	case resumeRetryable(said):
		o.Refusal = agentops.ConversationUnclear
	case strings.Contains(said, agentops.ConversationAlreadyRuns):
		o.Refusal = agentops.ConversationRuns
	}
	return o
}

func resumeRetryable(why string) bool {
	return strings.Contains(why, agentops.BeingBroughtBackElsewhere) || strings.Contains(why, conversationCantRuleOut) && strings.Contains(why, conversationAskAgain)
}

// resumeNotBackWhy is the reason a single w gave for not bringing the agent
// back, without the words the summary already says ("Not resumed: NAME: "
// and "It stays paused").
func resumeNotBackWhy(notice, name string) string {
	why, failed := strings.CutPrefix(notice, "Not resumed: ")
	if cut, ok := strings.CutPrefix(why, name+": "); ok {
		why = cut
	} else if i := strings.Index(why, ": "); failed && i > 0 && !strings.ContainsAny(why[:i], " ") {
		why = why[i+2:] // w names the agent as its record does, which may differ from the list
	}
	for _, tail := range []string{" It stays paused", " It stays stopped", agentops.ResumeMayHaveStarted} {
		if i := strings.LastIndex(why, tail); i >= 0 {
			why = why[:i]
		}
	}
	why = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(why), "."))
	if strings.Contains(why, agentops.BeingBroughtBackElsewhere) {
		return "it " + agentops.BeingBroughtBackElsewhere // "NAME is being ...": the summary names it already
	}
	if why == "" || strings.HasPrefix(why, "Resum") || strings.HasPrefix(why, "Bringing back") {
		return "it did not come back"
	}
	return common.CleanLine(why, 200)
}

// pauseNotPausedWhy is the reason a single w gave, without the words the
// summary already says ("Not paused: NAME: ").
func pauseNotPausedWhy(notice, name string) string {
	why := strings.TrimPrefix(notice, "Not paused: ")
	why = strings.TrimPrefix(why, name+": ")
	if why == "" || strings.HasPrefix(why, "Pausing ") {
		return "it was not paused"
	}
	return common.CleanLine(why, 200)
}
