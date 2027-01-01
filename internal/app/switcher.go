package app

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the Projects page (:project, or Projects on Home): every listed
// project in the list's order, and the keys that go to one on the list (Enter),
// start an agent in one (c), and add, rename and remove them. No project is
// "open": the page switches nothing, and every project behaves the same.

// switcher is the state of the Projects page while it is open.
func (s *switcher) QuestionOpen() bool { return s != nil && s.mode == ui.SwitchConfirm }

type switcher struct {
	sort     func([]workspace.Project) []workspace.Project
	projects []workspace.Project // in display order
	cursor   int
	mode     ui.SwitcherMode
	input    textinput.Model  // used when adding a folder or renaming
	message  string           // a plain error or hint
	tab      common.FolderTab // Tab completion while a folder is typed
}

// switcherOpen reports whether the Projects page is covering the app.
func (m *Model) switcherOpen() bool { return m.switcher != nil }

// openSwitcher shows the Projects page, with the cursor on the project the
// list's cursor is in (the first project when it is in none).
func (m *Model) openSwitcher() {
	s := &switcher{input: ui.NewInput(), sort: m.sortProjects}
	at := ""
	if row, ok := m.agents.CursorRow(); ok {
		at = row.ProjectID
	}
	if err := s.reload(m.ws, at); err != nil {
		m.notice = "Could not read the project list: " + err.Error()
		return
	}
	m.pageMakeRoom("the project list") // the project list is a page (page.go)
	m.switcher = s
}

// reload reads the project list again and puts the cursor on the project with
// the given id (or leaves it near where it was if that project is gone).
func (s *switcher) reload(ws *workspace.Workspace, selectID string) error {
	all, err := ws.ListProjects()
	if err != nil {
		return err
	}
	s.place(all, selectID)
	return nil
}

func (s *switcher) place(all []workspace.Project, selectID string) {
	s.projects = s.sort(all)
	for i, p := range s.projects {
		if p.ID == selectID {
			s.cursor = i
		}
	}
	s.cursor = min(s.cursor, len(s.projects)-1)
}

func (s *switcher) followOrder() {
	if s != nil && len(s.projects) > 0 {
		s.place(s.projects, s.selected().ID)
	}
}

// sortProjects puts the projects in the list's one order (agentsview
// ProjectOrder), Personal among them like any other.
func (m *Model) sortProjects(all []workspace.Project) []workspace.Project {
	out := append([]workspace.Project(nil), all...)
	sort.Slice(out, func(i, j int) bool {
		return agentsview.OrdersOf(&m.agents).ProjectOrder(out[i].Name, out[i].ID, out[j].Name, out[j].ID)
	})
	return out
}

// selected is the project under the switcher's cursor.
func (s *switcher) selected() workspace.Project { return s.projects[s.cursor] }

// switcherView turns the switcher state into what ui draws.
func (m *Model) switcherView() ui.SwitcherView {
	s := m.switcher
	rows := make([]ui.SwitcherRow, len(s.projects))
	for i, p := range s.projects {
		rows[i] = ui.SwitcherRow{
			Name:   p.Name,
			Folder: common.DisplayPath(p.Path, m.userHome),
		}
	}
	return ui.SwitcherView{
		Rows:    rows,
		Cursor:  s.cursor,
		Mode:    s.mode,
		EscBack: m.homeBack() && m.homePlaceID() == "projects" || m.one.overlay == ovHome, // opened from Home, or over it (home.go)
		Input:   s.input.View(),
		Matches: s.tab.Matches,
		Message: s.message,
	}
}

// expandPath turns "~" and "~/x" into paths under the user's home folder.
func expandPath(path, userHome string) string {
	path = strings.TrimSpace(path)
	if path == "~" {
		return userHome
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(userHome, rest)
	}
	return path
}

// handleSwitcherKey handles a key press while the switcher is open.
func (m *Model) handleSwitcherKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	s := m.switcher
	switch s.mode {
	case ui.SwitchAdd, ui.SwitchRename:
		return m, m.handleSwitcherInputKey(msg)
	case ui.SwitchConfirm:
		m.handleSwitcherConfirmKey(msg)
		return m, nil
	default:
		// the list mode is handled below
	}
	s.message = ""
	if cmd, used := m.overlayMotion(msg, m.switcherMotions()); used {
		return m, cmd
	}
	switch msg.String() {
	case "esc", "o":
		m.switcher = nil
	case "j", "down":
		s.cursor = min(s.cursor+1, len(s.projects)-1)
	case "k", "up":
		s.cursor = max(s.cursor-1, 0)
	case "enter":
		m.goToProject(s.selected())
	case "c":
		p := s.selected()
		if p.IsPersonal() || p.Path == "" {
			s.message = "Personal has no folder, so an agent can't start there: pick a project with a folder"
			return m, nil
		}
		m.leaveProjectsPage()
		return m, m.agents.StartIn(p)
	case "a":
		return m, s.startInput(ui.SwitchAdd, "Folder: ", "", "type a path, for example ~/code/app")
	case "r":
		if s.selected().IsPersonal() {
			s.message = "Personal can't be renamed."
			return m, nil
		}
		return m, s.startInput(ui.SwitchRename, "New name: ", s.selected().Name, "")
	case "d":
		m.askRemove()
	case nextUpKey, flipKey: // as on every page (page.go)
		return m, m.pageJump(msg.String())
	}
	return m, nil
}

// startInput opens the text input in the given mode and returns the command
// that starts its cursor blinking.
func (s *switcher) startInput(mode ui.SwitcherMode, prompt, value, placeholder string) tea.Cmd {
	s.mode = mode
	s.input.Prompt = prompt
	s.input.Placeholder = placeholder
	s.input.SetValue(value)
	s.input.CursorEnd()
	return s.input.Focus()
}

// backToList leaves the text input or the y/n question.
func (s *switcher) backToList() {
	s.mode = ui.SwitchList
	s.input.Blur()
	s.input.Reset()
}

// handleSwitcherInputKey handles keys while a path or name is being typed.
func (m *Model) handleSwitcherInputKey(msg tea.KeyMsg) tea.Cmd {
	s := m.switcher
	if msg.String() == "tab" {
		if s.mode == ui.SwitchAdd {
			s.input.SetValue(s.tab.Press(s.input.Value(), m.userHome))
			s.input.CursorEnd()
		}
		return nil
	}
	s.tab.Clear()
	switch msg.String() {
	case "esc":
		s.message = ""
		s.backToList()
		return nil
	case "enter":
		text := strings.TrimSpace(s.input.Value())
		if s.mode == ui.SwitchAdd {
			m.addFolder(text)
		} else {
			m.renameSelected(text)
		}
		return nil
	}
	var cmd tea.Cmd
	s.input, cmd = s.input.Update(msg)
	return cmd
}

// updateSwitcherInput passes non-key messages (the cursor blink timer) to the
// text input.
func (m *Model) updateSwitcherInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.switcher.input, cmd = m.switcher.input.Update(msg)
	return cmd
}

// addFolder adds the typed folder to the project list, and to the list Arbor
// shows at once. The path must be an existing folder that is allowed to be a
// project.
func (m *Model) addFolder(typed string) {
	s := m.switcher
	r := m.addProjectFolder(typed)
	if r.refused {
		s.message = r.problem // the input stays open so the path can be fixed
		return
	}
	s.backToList()
	if !r.ok {
		s.message = r.problem
		return
	}
	if r.warning != "" {
		s.message = r.warning
	}
	if reloadErr := s.reload(m.ws, r.project.ID); reloadErr != nil {
		s.message = reloadErr.Error()
	}
}

// folderAdd is what adding a folder as a project came to.
type folderAdd struct {
	project workspace.Project
	ok      bool // the folder is a listed project now
	existed bool // it was listed already, so nothing new was added
	refused bool // the typed text was not usable; fix it and try again
	problem string
	warning string // set with ok: listed, but the old session could not be imported
}

// addProjectFolder is the add flow every "add a project" place shares (the
// switcher's a, Home's a, :project add and adopting an agent's folder): turn
// the typed path into a folder, check it, and add it to the project list. It
// does not draw anything; the caller shows problem or warning where it likes,
// and puts the project on the list it shows (NoteProject).
func (m *Model) addProjectFolder(typed string) folderAdd {
	if strings.TrimSpace(typed) == "" {
		return folderAdd{refused: true, problem: "Type a folder path first."}
	}
	dir := expandPath(typed, m.userHome)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return folderAdd{refused: true, problem: ui.ShortPaths(typed + " is not an existing folder.")}
	}
	if reason := FolderRefusal(dir, m.userHome); reason != "" {
		return folderAdd{refused: true, problem: reason}
	}
	if insideFolder(dir, m.ws.Home()) {
		return folderAdd{refused: true, problem: "That is Arbor's own data folder, not a project."}
	}
	_, existed, _ := m.ws.FindProject(dir)
	p, err := m.ws.AddProject(dir)
	if err != nil {
		// The import of an old .arbor/session.json can fail after the project
		// was added, so look it up again before giving up.
		found, ok, _ := m.ws.FindProject(dir)
		if !ok {
			return folderAdd{problem: "Could not add the folder: " + err.Error()}
		}
		m.agents.NoteProject(found)
		return folderAdd{project: found, ok: true, existed: existed, warning: err.Error()}
	}
	m.agents.NoteProject(p) // the list shows it at once, not only after the next poll reads the list
	return folderAdd{project: p, ok: true, existed: existed}
}

// renameSelected renames the project under the cursor.
func (m *Model) renameSelected(name string) {
	s := m.switcher
	p := s.selected()
	if err := m.ws.RenameProject(p.ID, name); err != nil {
		s.message = err.Error()
		return
	}
	s.backToList()
	if p.ID == m.project.ID {
		m.project.Name = strings.TrimSpace(name)
	}
	if err := s.reload(m.ws, p.ID); err != nil {
		s.message = err.Error()
	}
}

// askRemove starts the y/n question for removing a project, unless the
// project may not be removed. Only Personal can't be: the project Arbor was
// started in is removed like any other (removeProject).
func (m *Model) askRemove() {
	s := m.switcher
	p := s.selected()
	switch {
	case p.IsPersonal():
		s.message = "Personal can't be removed."
	case p.ID == m.project.ID && m.sessionOverride:
		s.message = "Arbor was started with -session for " + p.Name + ", so it can't be removed in this run."
	case m.ownBusyElsewhere(p) != "":
		s.message = m.ownBusyElsewhere(p)
	default:
		s.mode = ui.SwitchConfirm // the question says what happens to its agents (ui.RemoveQuestion)
	}
}

// handleSwitcherConfirmKey answers the "remove? y/n" question.
func (m *Model) handleSwitcherConfirmKey(msg tea.KeyMsg) {
	s := m.switcher
	s.message = "" // what the question warned about
	if msg.String() != "y" {
		s.backToList()
		return
	}
	p := s.selected()
	s.backToList()
	if err := m.removeProject(p); err != nil {
		s.message = err.Error()
		return
	}
	if err := s.reload(m.ws, ""); err != nil {
		s.message = err.Error()
	}
}

// leaveProjectsPage closes the Projects page for the list, and Home too when
// the page was opened over it: Enter and c act on the list.
func (m *Model) leaveProjectsPage() {
	m.switcher = nil
	if m.one.overlay == ovHome {
		m.closeOverlay()
	}
}

// goToProject is Enter on the Projects page: the page closes and the list's
// cursor goes to that project's heading (opened if it was folded).
func (m *Model) goToProject(p workspace.Project) {
	m.leaveProjectsPage()
	m.agents.NoteProject(p) // listed even before the next poll has read the list
	switch {
	case m.agents.GoToProject(p.ID):
	case p.IsPersonal():
		m.notice = "Personal has no agents now, so the list does not show it"
	default:
		m.notice = common.CleanLine(p.Name, 40) + " is not on the list yet; it shows after the next refresh"
	}
}
