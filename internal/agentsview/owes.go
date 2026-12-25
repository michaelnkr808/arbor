package agentsview

import (
	"maps"
	"slices"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (m *State) Owes() string {
	a := &m.agents
	short := func(name string) string { return common.CleanLine(name, noticeNameRunes) }
	switch {
	case a.StartingAgent || m.starts.underWay():
		return "an agent is being started"
	case len(a.typingFirst) > 0:
		return short(slices.Min(slices.Collect(maps.Keys(a.typingFirst)))) + "'s first message is not typed in yet"
	case len(a.pendingNodes) > 0:
		return "a new agent is not written down yet"
	case a.Answer.Busy || a.Answer.All.Running || a.Answer.Project.scanning || a.Answer.Project.run != nil:
		return "a message is being typed into an agent"
	}
	held := &a.Answer.Held
	for _, key := range slices.Sorted(maps.Keys(held.All)) {
		if e := held.All[key]; !m.heldDraft(e) {
			return "the message held for " + short(firstText(e.Shown, e.Agent)) + " is not sent yet"
		}
	}
	for _, e := range held.Mail {
		if _, _, gone, missing, live := m.heldAgent(workspace.HeldMessage{Project: e.Project, Agent: e.To}); live && !missing && gone == "" {
			return "a message from " + short(e.From) + " to " + short(e.To) + " is not sent yet"
		}
	}
	if held.sending != "" {
		return "a held message is being sent"
	}
	return ""
}

func (b *startBook) underWay() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, a := range b.answers {
		if a.may {
			return true
		}
	}
	return len(b.open) > 0
}
