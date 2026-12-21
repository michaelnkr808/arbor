package settingsview

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// Search on the Settings page.
//
// The idea in plain words: you remember a setting by what it does, not by
// which tab it lives on. "/" opens a box; what you type narrows one flat list
// of the settings of every tab to the ones that mention your words; Enter
// takes you to the one you picked, on its own tab, ready to change.
//
// The box never moves the page while it is open: the tab and the cursor stay
// where they were, so Esc has nothing to put back. Only Enter changes them.
//
// The MCP tab's servers are in the list, by name. They are read from
// mcp.json when the box opens (the same LoadMCP the tab uses when it opens),
// into the box's own state: the tab itself is only loaded when Enter goes to
// it, the way [ and ] load it.

// searchTabs are the tabs the search looks through, in the order of the strip.
var searchTabs = []Tab{TabAgents, TabTheme, TabAlerts, TabAutopilot, TabMCP, TabAdvanced}

// settingsSearch is the open search box. It lives in settingsPage.
type settingsSearch struct {
	open   bool
	input  textinput.Model
	cursor int // the selected hit
	// servers are Arbor's MCP servers (names as in mcp.json), read when the box opened.
	servers []string
}

// searchHit is one row of one tab, as the search lists it.
type searchHit struct {
	tab     Tab
	section string
	index   int    // the row's place in its tab, so Enter can put the cursor on it
	name    string // an MCP server's name in mcp.json (its row is found by name once the tab is loaded)
	label   string // the row's name, without its value
	text    string // the row as its tab draws it: "label: value"
	title   string // the right pane's title
	value   string // the right pane's "Now"
	help    string // the plain-words explanation
}

// searchAll lists every row the search looks through: what each tab shows
// right now, in the order of the tab strip.
func (s *State) searchAll() []searchHit {
	var all []searchHit
	for _, tab := range searchTabs {
		if tab == TabAlerts {
			all = append(all, s.alertsHits()...)
			continue
		}
		if tab == TabMCP {
			for _, name := range s.page.search.servers {
				shown := mcpview.Visible(name)
				all = append(all, searchHit{tab: tab, name: name, label: shown, text: shown, title: shown})
			}
			continue
		}
		for i, r := range tabSettingRows(tab) {
			all = append(all, searchHit{tab: tab, section: sectionOfRow(tab, i), index: i, label: r.label(), text: r.label() + ": " + s.settingShortValue(r),
				title: r.Title(), value: s.SettingValue(r), help: r.explanation()})
		}
	}
	return all
}

func (s *State) alertsHits() []searchHit {
	var all []searchHit
	hooks := s.hookRows()
	muted := len(s.page.notif.cfg.Muted)
	for i, r := range s.alertsRows() {
		label, _, _ := strings.Cut(r.Text, ": ")
		hit := searchHit{tab: TabAlerts, section: s.alertsSection(i), index: i, label: label, text: r.Text, title: label, value: strings.TrimPrefix(r.Text, label+": ")}
		at, notify := alertsNotifyIndex(i)
		switch {
		case !notify:
			hit.title, hit.value, hit.help = RowQuiet.Title(), s.SettingValue(RowQuiet), RowQuiet.explanation()
		case at == notifyRowQuiet:
			hit.help = notifyQuietHelp
		case at < notifyFixedRows:
			hit.help = notifyEnabledHelp
		case at >= notifyFixedRows+muted:
			hit.help = hooks[at-notifyFixedRows-muted].explain
		default:
			hit.help = notifyMutedHelp
		}
		all = append(all, hit)
	}
	return all
}

// matchSearch reports whether every word of the query is in the row's label,
// its help, its section's name or its tab's name, whatever the case.
func matchSearch(query string, h searchHit) bool {
	hay := strings.ToLower(h.label + " " + h.help + " " + h.section + " " + tabNames[h.tab])
	for _, w := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// searchHits are the rows that match what is typed now.
func (s *State) searchHits() []searchHit {
	var hits []searchHit
	for _, h := range s.searchAll() {
		if matchSearch(s.page.search.input.Value(), h) {
			hits = append(hits, h)
		}
	}
	return hits
}

// CanSearch reports whether "/" would open the search now: not while a
// setting, a role or an MCP question is being typed (there "/" is text), not
// on the Identities page, and not while the box is already open.
func (s *State) CanSearch() bool {
	p := &s.page
	return !p.search.open && !p.editing && p.tab != TabRoles && !(p.tab == TabMCP && p.mcp.mode != mcpBrowse)
}

// SearchOpen reports whether the search box is open.
func (s *State) SearchOpen() bool { return s.page.search.open }

// openSearch opens an empty box. The tab and the cursor are left alone.
func (s *State) openSearch(h Host) {
	in := ui.NewInput() // its cursor is still: the page does not forward the blink timer
	in.Prompt = ""
	in.CharLimit = 80
	in.Focus()
	sr := settingsSearch{open: true, input: in}
	s.refreshRules()
	if ws := h.Workspace(); ws != nil {
		for _, sv := range ws.LoadMCP().Servers {
			sr.servers = append(sr.servers, sv.Name)
		}
	}
	s.page.search = sr
}

// handleSearchKey handles a key while the box is open. Every key is used:
// Up and Down move, Enter goes to the row, Esc closes, the rest is typed.
func (s *State) handleSearchKey(h Host, msg tea.KeyMsg) tea.Cmd {
	page := &s.page
	sr := &page.search
	hits := s.searchHits()
	switch msg.String() {
	case "esc":
		page.search = settingsSearch{}
		return nil
	case "up":
		sr.cursor = common.ClampTo(sr.cursor-1, len(hits))
		return nil
	case "down":
		sr.cursor = common.ClampTo(sr.cursor+1, len(hits))
		return nil
	case "enter":
		if len(hits) == 0 {
			return nil // nothing to go to: the box stays open
		}
		hit := hits[common.ClampTo(sr.cursor, len(hits))]
		page.search = settingsSearch{}
		page.tab = hit.tab
		page.cursors[hit.tab] = hit.index
		if hit.tab == TabAgents {
			s.refreshRules()
		}
		if hit.tab == TabMCP { // load the tab as [ and ] do, then find the server's row
			s.reloadMCPTab(h)
			for i, r := range s.mcpRowList() {
				if r.kind == mcpRowServer && r.server.Name == hit.name {
					page.cursors[TabMCP] = i
					break
				}
			}
		}
		h.ResetMotion()
		return nil
	}
	before := sr.input.Value()
	var cmd tea.Cmd
	sr.input, cmd = sr.input.Update(msg)
	if sr.input.Value() != before {
		sr.cursor = 0
	}
	return cmd
}

// searchBox is the one line at the top: a "/", what is typed and a block
// where the next letter goes. When it is wider than room, the part before the
// block shows its tail, so the block and the last letters typed stay visible.
func (sr *settingsSearch) searchBox(room int) string {
	runes := []rune(sr.input.Value())
	pos := min(sr.input.Position(), len(runes))
	left := max(0, room-3) // "/ " and the block
	before, after := runes[:pos], runes[pos:]
	start := len(before)
	for w := 0; start > 0; start-- {
		rw := ansi.StringWidth(string(before[start-1]))
		if w+rw > left {
			break
		}
		w += rw
	}
	left -= ansi.StringWidth(string(before[start:]))
	end := 0
	for ; end < len(after); end++ {
		rw := ansi.StringWidth(string(after[end]))
		if rw > left {
			break
		}
		left -= rw
	}
	return "/ " + string(before[start:]) + "█" + string(after[:end])
}

// searchList draws the left pane while the box is open.
func (s *State) searchList(width, height int) string {
	sr := &s.page.search
	hits := s.searchHits()
	list := ui.SettingsList{Heading: sr.searchBox(max(1, width-1)), Width: width, Height: height, Cursor: -1}
	for _, h := range hits {
		list.Rows = append(list.Rows, ui.SettingsRow{Text: fitHit(h, width)})
	}
	if len(hits) == 0 {
		list.Rows = []ui.SettingsRow{{Text: "No setting matches \"" + strings.TrimSpace(sr.input.Value()) + "\"", Dim: true}}
	} else {
		list.Cursor = common.ClampTo(sr.cursor, len(hits))
	}
	return ui.RenderSettingsList(list)
}

// searchDetail is the right pane while the box is open: the selected hit's
// explanation, or how the box works.
func (s *State) searchDetail() ui.SettingsDetail {
	hits := s.searchHits()
	keysLine := "↑ ↓ move, ↵ goes to the setting, Esc closes the search"
	if len(hits) == 0 {
		return ui.SettingsDetail{Title: "Search settings", Explain: "Type a few letters of what a setting is called or does. Every word you type has to appear in its name, its explanation, or its section's or tab's name.", Keys: keysLine}
	}
	hit := hits[common.ClampTo(s.page.search.cursor, len(hits))]
	return ui.SettingsDetail{Title: hit.place() + " › " + hit.title, Value: hit.value, Explain: hit.help, Keys: keysLine}
}

func (h searchHit) place() string {
	if h.section == "" {
		return tabNames[h.tab]
	}
	return tabNames[h.tab] + " › " + h.section
}

// fitHit is a hit's line in a list width columns wide. The setting's name
// comes first in what is kept: "Tab › Section › label: value" when it fits,
// then without the value, then without the section, then with the tab's name
// cut to three letters, and last the name alone (the renderer cuts its end,
// never its start).
func fitHit(h searchHit, width int) string {
	room := max(1, width-3) // the row's margin and mark
	tab := tabNames[h.tab]
	short := string([]rune(tab)[:min(3, len([]rune(tab)))])
	for _, c := range []string{h.place() + " › " + h.text, h.place() + " › " + h.label, tab + " › " + h.label, short + " › " + h.label} {
		if ansi.StringWidth(c) <= room {
			return c
		}
	}
	return h.label
}
