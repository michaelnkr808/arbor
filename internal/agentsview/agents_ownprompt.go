package agentsview

func (m *State) OwnPromptRole(projectID, session, file string) (role string, ok bool) {
	ws := m.host.Workspace()
	if ws == nil || !promptInProject(ws.Home(), projectID, file) || ownPrompt(ws, projectID, session, "", file) == "" {
		return "", false
	}
	return roleOfPrompt(ws, projectID, session, "", file)
}
