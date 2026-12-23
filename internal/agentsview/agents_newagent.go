package agentsview

import (
	"errors"
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is "New identity..." in the Identity pop-up of the c picker
// (moved from the picker's own last line).
//
// The idea in plain words: your own agents are role files (Identities in
// Settings holds them), and the Identity pop-up is where you pick one, so it is
// also where you make one. "New identity..." asks a name, makes the role from
// the same template Identities' n uses, and opens its prompt in your editor.
// When the editor closes the picker comes back with the new identity chosen
// (Model, Effort and Permissions filled from it), and you press Enter to start
// it. Starting goes through the same name question and checks as any identity,
// so a prompt you left as the placeholder is refused with the usual
// explanation.

// newAgent is the identity being made, kept between the name question and the
// editor closing.
type newAgent struct {
	file   string // the role file, such as "reviewer.md"
	name   string // what the person called it
	target startTarget
	// prev is the picker the person came from. It is put back (with the
	// identity it had) when the new file can't be used.
	prev *agentPicker
}

// NewAgentEditedMsg arrives when the editor has closed on a new identity's file.
type NewAgentEditedMsg struct {
	Err error
}

// askNewIdentityName opens the name question for "New identity...". The picker
// is closed while the question and the editor are open; it comes back after.
func (m *State) askNewIdentityName(p *agentPicker) tea.Cmd {
	p.Menu = nil
	m.agents.NewAgent = &newAgent{target: p.Target, prev: p}
	m.closePicker()
	cmd := m.host.OpenClaudePrompt(StageNewAgentName, "")
	m.agents.Prompt.agent = &AgentChoice{Target: p.Target}
	return cmd
}

// acceptNewAgentName makes the role and opens its file in the editor. A name
// that can't be made keeps the question open.
func (m *State) acceptNewAgentName(text string) tea.Cmd {
	na := m.agents.NewAgent
	if na == nil {
		return nil
	}
	name := common.CleanLine(text, 60)
	slug := common.Slugify(name, 40)
	if name == "" || slug == "" {
		m.host.SetNotice("Type a name with some letters or digits in it")
		return nil
	}
	file := slug + ".md"
	ws := m.host.Workspace()
	// The same call Identities' n makes for an agent role.
	switch err := ws.CreateRole(file, name, workspace.RoleAgent); {
	case errors.Is(err, workspace.ErrRoleExists):
		m.host.SetNotice(file + " already exists. Pick another name")
		return nil
	case err != nil:
		m.host.SetNotice("Could not make " + file + ": " + err.Error())
		return nil
	}
	m.host.CloseClaudePrompt()
	na.file, na.name = file, name
	m.host.LogEvent("Agent identity " + common.Quoted(name) + " made")
	m.host.SetNotice("Made " + file + ". Write its prompt, save, and close the editor")
	return m.host.EditFile(ws.RolePath(file), func(err error) tea.Msg { return NewAgentEditedMsg{Err: err} })
}

// handleNewAgentEdited runs when the editor closes: reload the roles and bring
// the picker back with the new identity chosen. A file that can't be used says
// why and leaves the picker as the person left it.
func (m *State) handleNewAgentEdited(msg NewAgentEditedMsg) tea.Cmd {
	na := m.agents.NewAgent
	if na == nil {
		return nil
	}
	m.agents.NewAgent = nil
	if msg.Err != nil {
		cmd := m.restorePicker(na, nil)
		m.host.SetNotice("The editor stopped with an error: " + msg.Err.Error() + ". The identity is saved as " + na.file)
		return cmd
	}
	roles, problems, err := m.host.Workspace().LoadRoles()
	if err != nil {
		cmd := m.restorePicker(na, nil)
		m.host.SetNotice("Could not read the identities: " + err.Error())
		return cmd
	}
	// The picker is rebuilt from the files, so the new role is in its list.
	opened := m.openPickerFor(na.target)
	fresh := m.agents.Picker
	if fresh == nil {
		return nil
	}
	if i := slices.IndexFunc(fresh.Identities, func(c AgentChoice) bool { return c.Role.File == na.file }); i >= 0 {
		fresh.Choices, fresh.Full = fresh.Full, nil // the full list, the start line under the cursor
		picked := m.takeIdentity(fresh, i)
		fresh.Cursor = 0 // the start line, so Enter starts the new identity
		m.syncPicker(fresh)
		m.host.SetNotice(na.file + " is ready. Enter starts it")
		if fresh.unpicked() {
			m.host.SetNotice(na.file + " is ready. Pick its program on the Program line, then Enter starts it")
		}
		return tea.Batch(opened, picked)
	}
	fresh.stopFetches()
	restored := m.restorePicker(na, fresh)
	for _, role := range roles {
		if role.File == na.file {
			m.host.SetNotice(na.file + " is saved but is not an agent identity (kind: " + string(role.Kind) + "). Fix it in Identities (,)")
			return restored
		}
	}
	for _, p := range problems {
		if p.File == na.file {
			m.host.SetNotice(na.file + " can't be used yet: " + p.Reason + ". Fix it in Identities (,)")
			return restored
		}
	}
	m.host.SetNotice(na.file + " is saved but can't be used as an identity yet. Fix it in Identities (,)")
	return restored
}

// restorePicker puts back the picker the person came from, with the identity
// it had. A freshly built picker lends its list of identities, so the new
// file shows up in the pop-up once it is fixed.
func (m *State) restorePicker(na *newAgent, fresh *agentPicker) tea.Cmd {
	if na.prev == nil {
		return nil
	}
	if fresh != nil {
		na.prev.Identities = fresh.Identities
	}
	na.prev.Menu = nil
	na.prev.Cursor = 0
	m.agents.Picker = na.prev
	return m.fetchModels(na.prev)
}
