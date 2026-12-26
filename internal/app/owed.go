package app

import "github.com/michaelnkr808/arbor/internal/common"

func (m *Model) owedNow() string {
	if name := m.ownRunnerOf().oneRunning(); name != "" {
		return "your command " + name + " is still running"
	}
	for _, r := range m.closeRuns() {
		if r.phase == closeGreeting {
			return common.CleanLine(r.shown(), common.MaxTitleRunes) + "'s first message after its close is not typed in yet"
		}
	}
	if m.closesUnderWay() > 0 {
		return "a close is under way"
	}
	if m.pauseAllRunning() {
		return "a project's pause or bring-back is under way"
	}
	if m.spinning() {
		return "a review is running"
	}
	for _, s := range m.usableStores() {
		starts := false
		m.keysLook(s.proj.ID, func() { starts = m.tv.StartsUnderWay() })
		if starts || m.storeBusy(s.proj.ID) {
			return "an agent is being started, restored or stopped"
		}
	}
	if m.tv.RestoreWaiting() {
		return "a restore you asked for has not started yet"
	}
	if m.home.closeSaid.leftOut != "" || len(m.home.closeSaid.bare) > 0 {
		return "what a close left out is still to be read (y takes it away)"
	}
	if why := m.owedElsewhere(); why != "" {
		return why
	}
	if why := m.agents.Owes(); why != "" {
		return why
	}
	if m.autopilot.busy || m.leadKeep.busy || m.sweep.busy {
		return "Arbor is looking after your agents, which takes a moment"
	}
	return ""
}

func (m *Model) owedElsewhere() string {
	s := &m.remote
	where := common.CleanLine(s.machine, 30)
	texts, going := m.unsentTexts()
	for _, t := range texts {
		if going[t] {
			return m.quitTextWhat(t, true)
		}
	}
	switch why := m.askedElsewhere(); {
	case why != "":
		return why
	case s.busy:
		return where + " has not answered yet"
	case s.QuestionOpen():
		return "a box for " + s.name + " on " + where + " is still open"
	}
	return ""
}
