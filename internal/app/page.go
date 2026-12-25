package app

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the pages: Home and every place it opens, each drawn over the
// whole window.
//
// The idea in plain words: Home is Arbor's menu, and a place picked from a
// menu should take the screen, the way a settings page does in any program.
// So Home, Settings, the Guide, the key list, the usage details, Identities,
// the project list, the brief, the team, the machines are
// each a page of their own: a title line ("arbor ›
// Settings"), the page, and the bottom line. The Pipeline page is one too. The list is not drawn behind
// them. The same place opened by its own key from the list is the same page;
// Esc goes back to where it was opened from (Home or the list, home.go). The
// inbox stays the Tab main view it was, and the small panels that answer
// something on the list (a reply, a fold's y/n, a diff, a lead's request)
// stay panels beside it.
//
// An agent shown beside Arbor sits in a tmux pane next to Arbor's own, and
// Arbor cannot draw over another pane: going to a page puts that agent back
// first (pageMakeRoom) and says so.

// pageOverlay reports whether an overlay is drawn as a page.
func pageOverlay(ov oneOverlayKind) bool {
	switch ov {
	case ovHome, ovGuide, ovSettings, ovIdentities, ovUsage, ovBrief, ovTeam, ovMachines, ovPipeline, ovSearch:
		return true
	case ovSweep, ovAutopilot, ovRequest, ovCloseAll, ovPauseAll, ovNone:
		// panels beside the list
	}
	return false
}

// pageOpen reports whether a page is what shows: an overlay drawn as a page,
// the key list or the project list.
func (m *Model) pageOpen() bool {
	return m.helpOpen || m.switcherOpen() || pageOverlay(m.one.overlay) && !m.pipelineYields()
}

// pageName is the open page's name for its title line.
func (m *Model) pageName() string {
	switch m.one.overlay {
	case ovHome:
		return "Home"
	case ovGuide:
		return "Guide"
	case ovSettings:
		return "Settings"
	case ovIdentities:
		return "Identities"
	case ovUsage:
		return "Usage"
	case ovBrief:
		return "Brief"
	case ovTeam:
		return "Team"
	case ovMachines:
		return "Machines"
	case ovPipeline:
		return "Pipeline"
	case ovSearch:
		return "Search"
	case ovSweep, ovAutopilot, ovRequest, ovCloseAll, ovPauseAll, ovNone:
		// not pages
	}
	return ""
}

// pageMakeRoom puts the agent shown beside Arbor back before a page opens,
// so the page has the whole window, and says so. It does nothing when no
// agent is shown.
func (m *Model) pageMakeRoom(name string) tea.Cmd {
	if !m.agents.IsShown() {
		return nil
	}
	shown := m.agents.Inner().Flip.Cur // the agent shown last: this one (agents_flip.go)
	cmd, _ := m.agents.HideShown()     // it says what it did ("Put X back ...", "Closed X" for another computer's agent)
	if !m.agents.IsShown() {
		m.home.putBack = shown // Esc back to the list shows it again (pageReshow)
		said := m.notice
		if said == "" {
			said = "Put the agent shown beside Arbor back where it came from"
		}
		m.notice = said + ", so " + name + " can take the whole window"
	}
	return cmd
}

// pageNote is the notice under a page (wrapped and with long paths written
// short, like the one on the list) and the height that is left for the page.
func (m *Model) pageNote() (note string, h int) {
	if m.notice == "" {
		return "", m.height
	}
	rows := m.noteLines(m.notice, 2)
	return "\n" + rows, max(2, m.height-1-strings.Count(rows, "\n"))
}

// pageDraw draws the page that is open over the whole window, and records it
// as drawn for the keys that answer it (onescreen_panel.go).
func (m *Model) pageDraw() string {
	// The key list and the project list draw their own hints; a
	// notice (an agent put back to make room, say) gets the last row.
	note, h := m.pageNote()
	if m.helpOpen {
		return ui.PageTitle("Keys", "", m.width) + "\n" + ui.RenderHelp(m.helpFor(), m.width, h-1) + note
	}
	if m.switcherOpen() {
		if m.line.open() {
			note, h = "\n"+m.line.view(), max(2, m.height-1)
		}
		m.oneMarkDrawn()
		return ui.PageTitle("Projects", "", m.width) + "\n" + ui.RenderSwitcher(m.switcherView(), m.width, h-1) + note
	}
	if m.one.overlay == ovHome {
		v, keys := m.homePage()
		m.oneMarkDrawn()
		lines, spots := ui.RenderHomeSpots(v, m.width, m.height)
		m.updateDrawn(lines)
		m.homeSpots, m.homeKeysRow = spots, -1
		if keys {
			m.homeKeysRow = len(v.Foot) - 1
		}
		return strings.Join(lines, "\n")
	}
	bottom := m.oneBottom(m.oneNeedsCount())
	h = max(1, m.height-strings.Count(bottom, "\n")-1)
	extra := ""
	if t := m.onePanelTitle(); !strings.EqualFold(t, m.pageName()) {
		extra = t
	}
	body := ui.RenderPage(m.pageName(), extra, m.oneOverlayText(max(1, m.width-2), max(1, h-3)), m.width, h)
	m.oneMarkDrawn()
	return body + "\n" + bottom
}

// homeHintOnly reports whether Home's last line has nothing else to say: no
// notice, question, typed line or pending key (the not-ready reminder is
// Home's note line instead).
func (m *Model) homeHintOnly() bool {
	if m.statusPrompt() != "" || m.agentsPromptView() != "" || m.pendingKeys() != "" {
		return false
	}
	msg := m.statusMessage()
	return msg == "" || msg == m.keys.ReadyNotice()
}

// machinesText is the Machines page: each saved computer and how it is
// doing, or how to add one when none is saved.
func (m *Model) machinesText(width int) string {
	dim, text := ui.PanelDim, ui.PanelText
	out := []string{dim(" The other computers whose agents the list shows."), ""}
	var all []machines.Status
	if m.fleet != nil {
		all = m.fleet.Statuses()
	}
	if len(all) == 0 {
		out = append(out, text(" No machines saved."))
	}
	for _, s := range all {
		detail := s.Detail()
		if s.Phase == machines.Connected && s.Snap != nil {
			detail = "connected to " + s.Machine.Dest
		}
		out = append(out, text(" "+s.Machine.Name)+dim("  "+common.CleanLine(detail, max(10, width-len(s.Machine.Name)-4))))
	}
	out = append(out, "", dim(" :machine add NAME DEST adds one (DEST is what you would type after ssh);"), dim(" :machine remove NAME removes one."))
	return strings.Join(out, "\n")
}

// pageJump is W or the flip key on a page: the page closes and the key does
// what it does on the list (the next agent that needs you, or the agent shown
// before).
func (m *Model) pageJump(key string) tea.Cmd {
	m.helpOpen = false
	m.switcher = nil
	m.closeOverlay()
	if key == flipKey {
		return m.agents.FlipBack()
	}
	return m.nextUp()
}

// pageReshow runs after every key while an agent put back for a page is
// remembered (pageMakeRoom): Esc or ~ that leaves the last page for the list
// (or the inbox) shows that agent beside Arbor again, so looking something up
// mid-conversation costs no Enter. Anything else that leaves the pages, or
// shows an agent, forgets it.
func (m *Model) pageReshow(key string, pageBefore bool) tea.Cmd {
	was := m.home.putBack
	if was == "" || m.pageOpen() && !m.agents.IsShown() {
		return nil // nothing remembered, or still on a page
	}
	m.home.putBack = ""
	if m.agents.IsShown() || !pageBefore || key != "esc" && key != homeOpenKey || m.agents.Inner().Flip.Cur != was {
		return nil
	}
	return m.agents.ShowPutBackAgain() // with nothing shown, the flip shows the agent shown last: the one put back
}

// oneNeedsCount is how many need you: the rows pinned at the top of the list,
// and the requests that wait for an answer.
func (m *Model) oneNeedsCount() int {
	n := len(m.inbox.Requests)
	for _, l := range m.oneLines() {
		if l.pinned {
			n++
		}
	}
	return n
}

func (m *Model) homePage() (ui.HomeView, bool) {
	v := m.homeView()
	// The notice wraps inside Home's block and starts at its left edge,
	// like the menu above it (not at the window's edge).
	full := m.width
	m.width = ui.HomeFootWidth(full)
	foot := ui.HomeFoot(strings.Split(m.oneBottom(m.oneNeedsCount()), "\n"), full)
	m.width = full
	asking := m.statusPrompt() != "" || m.agentsPromptView() != "" || m.pendingKeys() != ""
	hint := m.homeHintOnly() || !asking
	if hint { // a question or a pending key takes the keys' row; a notice sits above it
		esc := "the list"
		if m.inbox.Open {
			esc = "the inbox"
		}
		keys := ui.HomeHint(full, esc, v.NeedsYou)
		if m.homeHintOnly() {
			foot = []string{keys}
		} else {
			foot = append(foot, keys)
		}
	}
	v.Foot = foot
	return v, hint
}
