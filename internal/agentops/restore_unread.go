package agentops

func (m *State) RestoreUnread() bool {
	for _, e := range m.host.ProjectEngines() {
		if m.host.HeldWhy(e.host.Project().ID) != "" {
			continue
		}
		if e.undecided() {
			return true
		}
	}
	return false
}
