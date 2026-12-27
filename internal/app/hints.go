package app

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the keys the node view's bottom line names and the "?" key
// list.
//
// The idea in plain words: you should never have to remember a key. The bottom
// line names the three to five keys that work on the row you are standing on,
// and it changes when you move. "?" opens the full list for the view you are
// in, only that view's keys, so nothing on it is a key that does nothing here.

// viewName is the name of the view that is showing, as the status bar's tag
// and the key list's title say it.
func (m *Model) viewName() string {
	switch m.view {
	case common.ViewAgents:
		return "Agents"
	case common.ViewSettings:
		return "Settings"
	default:
		// no other view is ever shown with a key list
	}
	return ""
}

// helpFor is the full key list of the view that is showing: its own keys and
// the few that work everywhere, built from the one key table. It never lists
// another view's keys. The ":" row names the palette words of this view.
func (m *Model) helpFor() ui.HelpView {
	v := ui.HelpView{Scroll: m.helpScroll, Title: m.viewName(), EscBack: m.homeBack() && m.homePlaceID() == "keys" || m.one.overlay == ovHome} // opened from Home, or over it (home.go)
	if m.view == common.ViewSettings {
		// the Settings page takes ? as text in its own screens, so it has no list
		return v
	}
	v.Keys = ui.HelpKeysFor(viewKeyName(m.view), true)
	if m.oneOverlayView() { // a panel of the one screen: its own keys, Esc, and the keys that work everywhere
		v.Title = m.one.overlay.name()
		v.Keys = ui.HelpKeysForOverlay(viewKeyName(m.view), true)
	}
	if m.oneShowing() { // the one screen: the Agents keys and the ones it adds (onescreen.go)
		v.Title = "the one screen"
		v.Keys = ui.HelpKeysForOne(true)
		if i := slices.IndexFunc(v.Keys, func(k ui.HelpKey) bool { return strings.Contains(k.Keys, "OF") }); i >= 0 {
			back := ui.HelpKey{Keys: m.agents.FocusBackKey(), Does: "from an agent shown beside Arbor, back to the list (your tmux pane key)", Group: v.Keys[i].Group}
			v.Keys = slices.Insert(v.Keys, i+1, back)
		}
		if m.one.overlay == ovNone && !m.inboxShowing() {
			v.Legend = programLegend() + "\n" + ui.PositionLegend()
		}
		if m.one.overlay != ovNone { // the overlay panels: Esc, and the keys that work everywhere
			v.Title = m.one.overlay.name()
			v.Keys = ui.HelpKeysForOverlay(ui.KeyAll, true)
		}
		if m.one.overlay == ovHome { // Home and the Guide: their own keys too (home.go)
			v.Keys = ui.HelpKeysForOverlay(ui.KeyHome, true)
			if m.agents.RestoreNote() == "" { // R is listed only when something needs restoring
				v.Keys = slices.DeleteFunc(v.Keys, func(k ui.HelpKey) bool { return k.Keys == "R" })
			}
		}
		if m.one.overlay == ovGuide {
			v.Keys = ui.HelpKeysForOverlay(ui.KeyGuide, true)
		}
		if m.one.overlay == ovPipeline {
			v.Keys = ui.HelpKeysForOverlay(ui.KeyPipeline, true)
		}
		if m.one.overlay == ovSearch {
			v.Keys = ui.HelpKeysForOverlay(ui.KeySearch, true)
		}
		if m.one.overlay == ovUsage {
			v.Keys = ui.HelpKeysForOverlay(ui.KeyUsage, true)
		}
		if m.inboxShowing() { // the inbox: its keys, and the ones that work everywhere (inbox.go)
			v.Title = "the inbox"
			v.Keys = ui.HelpKeysFor(ui.KeyInbox, true)
		}
	}
	// The palette words that do something in this view, each on its own row.
	skip := map[string]bool{"quit": true}
	seen := map[string]bool{}
	for _, c := range paletteCmds {
		if !c.applies(m.view) || skip[c.name] || seen[c.name] || !c.listedIn(m.view) {
			continue
		}
		seen[c.name] = true
		name := ":" + c.name
		if c.args != "" {
			name += " " + c.args
		}
		v.Keys = append(v.Keys, ui.HelpKey{Keys: name, Does: c.help, Group: ui.HelpGroupPalette})
	}
	if m.oneShowing() && (m.one.overlay == ovNone || m.one.overlay == ovHome) { // the places Home's menu leaves out open from :, so they are listed here (identities is on the menu too; its word stays listed)
		for _, word := range []string{"identities", "usage", "brief", "team", "machines", "pipeline"} {
			for _, c := range paletteCmds {
				if c.name == word && !seen[word] {
					v.Keys = append(v.Keys, ui.HelpKey{Keys: ":" + word, Does: c.help, Group: ui.HelpGroupPalette})
					seen[word] = true
					break
				}
			}
		}
	}
	return v
}

// scrollHelp moves a key list that is longer than the window; it stops at both ends.
func (m *Model) scrollHelp(by int) {
	_, h := m.pageNote() // the notice under the page takes rows from it (pageDraw)
	m.helpScroll = min(max(m.helpScroll+by, 0), ui.HelpMaxScroll(m.helpFor(), m.width, h-1))
}

// handleHelpKey takes the keys while the key list is open: Esc, ? or q close it.
func (m *Model) handleHelpKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "?", "q", "enter":
		m.helpOpen = false
	case "j", "down":
		m.scrollHelp(1)
	case "k", "up":
		m.scrollHelp(-1)
	case "pgdown", " ":
		m.scrollHelp(max(1, m.height-8))
	case "pgup":
		m.scrollHelp(-max(1, m.height-8))
	case nextUpKey, flipKey: // as on every page (page.go)
		return m, m.pageJump(msg.String())
	}
	return m, nil
}
