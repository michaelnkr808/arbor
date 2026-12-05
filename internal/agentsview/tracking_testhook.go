package agentsview

// SetPollFacts sets what a poll read about the listed processes' start times
// (from their cards, by list id) and the tmux server, as a poll would
// (tests of other packages, which run no poll).
func (m *State) SetPollFacts(starts map[string]string, server string) {
	r := &m.agents.restore
	r.starts, r.server, r.serverOK = starts, server, server != ""
}
