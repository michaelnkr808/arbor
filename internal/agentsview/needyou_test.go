package agentsview

// NeedYou counts the agents (not their workers) that wait for the user, the
// way the one screen counts them: by their rows. The crew tests read the
// blocked-worker rules through it.
func (m *State) NeedYou() int {
	count := 0
	for _, r := range m.AgentRows() {
		if !r.Head && !r.Header && !r.Dim && !r.Worker && r.Key != "" && r.Warn && r.Rank == RankNeedsYou {
			count++
		}
	}
	return count
}
