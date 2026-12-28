package app

import (
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/docs"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is Home and the Guide.
//
// The idea in plain words: the list and its bottom line make sense once you
// know Arbor, and not before. Home is the front door and Arbor's menu, a
// screen of its own over the whole window (page.go): the logo, one sentence
// on what Arbor is, what needs you right now, a menu of every place Arbor has
// (the list of agents first, then the inbox, the projects, the Guide,
// Settings ...), each opened with Enter as a page of its own, and the few
// keys that get a first agent going. It is the first thing Arbor shows on
// every launch, and it opens again with ~ from the list (the shell's word for
// home), :home and Esc on a list with nothing else to do. Esc, ~ or Enter
// on Agents go back to the
// list. The Guide is docs/guide.md, built into the program, as a page you
// scroll.

// homeOpenKey opens Home from the list. Why ~: it is "home" in every shell;
// no handler, vim motion or agent letter uses it, and tmux reads it only
// after its prefix.
const homeOpenKey = "~"

// homeReadKeys are the keys of Home and the Guide that only move, read or
// close: they work while another Arbor window holds the project
// (projectlock.go). Enter opens a place, and each place has its own guard.
var homeReadKeys = map[string]bool{
	"j": true, "k": true, "up": true, "down": true, "enter": true, "tab": true, "esc": true, homeOpenKey: true,
	"?": true, // the quick key list only reads (Home's Keys place used to open it)
	" ": true, "b": true, "pgdown": true, "pgup": true, "g": true, "G": true, "home": true, "end": true, "n": true, "p": true,
	nextUpKey: true, flipKey: true, // they only move to an agent, as on the list
}

// homeAuto is whether every launch opens Home by itself. It is a variable
// only so the tests of this package can switch it off (main_test.go).
var homeAuto = true

// homePlace is one place on Home: what it is called, the key or palette word
// that opens it from the list (shown on its row), what it is, and how Enter
// opens it.
type homePlace struct {
	name, key, does string
	open            func(m *Model) tea.Cmd
}

// paletteWord opens a place through the palette, so every guard a typed word
// meets (another machine's row, a project held by another window) holds here
// too.
func paletteWord(word string) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd {
		cmd, _ := m.runPalette(word, "")
		return cmd
	}
}

// homeAgents is the name of Home's first place, the list itself.
const homeAgents = "Agents"

// homePlaces is Home's menu, in order: the list first, then the places most
// used. The others (:brief, :team, :machines) are reached by
// their palette words, which the key list and the Guide name.
func homePlaces() []homePlace {
	return []homePlace{
		{homeAgents, "Esc", "all sessions by project", func(m *Model) tea.Cmd { return nil }},
		{"Inbox", "Tab", "requests, pull requests, and flags", func(m *Model) tea.Cmd { return m.inboxOpen() }},
		{"Projects", ":project", "project workspaces", paletteWord("project")},
		{"Pipeline", ":pipeline", "work in flight, step by step", paletteWord("pipeline")},
		{"Search", ":search", "find what was said, in every conversation", paletteWord("search")},
		{"Guide", ":guide", "getting started", func(m *Model) tea.Cmd { return m.openGuide(true) }},
		{"Settings", ",", "preferences", func(m *Model) tea.Cmd {
			if m.hold.elsewhere {
				m.heldRefuse("Settings")
				return nil
			}
			return m.openOverlay(ovSettings)
		}},
		{"Identities", ":identities", "agent identities", paletteWord("identities")},
		{"Usage", ":usage", "session usage", paletteWord("usage")},
	}
}

// homePanelState is Home's and the Guide's own memory. It is never saved.
type homePanelState struct {
	closeSaid closeSaid
	cursor    int // the selected place
	// top is the Guide's first line on screen; fromHome is true when the
	// Guide was opened from Home (Esc goes back there).
	top      int
	fromHome bool
	// height and total are what the last draw of the Guide had: the rows it
	// was given and the lines it holds (paging and the end need them).
	height, total int
	// width and lines are the Guide drawn for that width, kept so the draw
	// does not lay the text out again on every frame.
	width int
	lines []ui.GuideLine
	// backTo is the place Home opened (homePlaceID), "" for none: while that
	// same place is open, Esc that closes it goes back to Home (homeAfterKey).
	// It is dropped as soon as another place is open or that one closed by
	// any route, so a place opened later by its own key closes to the list.
	backTo string
	// escFree is set for the length of one Esc that, before anything handled
	// it, had nothing to close, clear, cancel or put back (escOpensHome): only
	// then, and only when no handler used it, does it open Home.
	escFree bool
	// putBack is the agent (its flip id, agents_flip.go) a page put back to
	// take the whole window; Esc back to the list shows it again (page.go).
	putBack string
	update  updateState
}

// homeView is what Home draws.
func (m *Model) homeView() ui.HomeView {
	v := ui.HomeView{Cursor: m.home.cursor, Needs: "nothing needs you"}
	// What Arbor says about itself: that Claude Code is not ready (c is off) is
	// the more important, then agents a restart stopped (R restores them).
	if r := m.keys.ReadyNotice(); strings.HasPrefix(r, "Claude Code is not ready") && !m.agents.OnlyOtherPrograms() && !m.agents.NoPrograms() {
		v.Notes = append(v.Notes, r)
	}
	status := m.agents.StatusNote()
	restore := m.agents.RestoreNote()
	names := m.needsNames()
	if status != "" && (status != restore || len(names)+len(m.inbox.Requests) > 0) {
		v.Notes = append(v.Notes, status)
	}
	if m.agents.NoPrograms() {
		v.Notes = append(v.Notes, agentsview.ProgramsLookedFor())
	}
	v.Notes = append(v.Notes, m.closeSaidHome()...)
	switch {
	case len(names)+len(m.inbox.Requests) > 0:
		v.Needs, v.NeedsYou = needsLineOf(m.needsHead(len(names)), append(names, m.requestNames()...), m.needsRoom()), true
	case restore != "" && status == restore:
		v.Needs, v.NeedsYou = restore, true
		if n := inboxview.Count(m.inboxItems()); n > 0 {
			if both := restore + " · " + inInbox(n); ansi.StringWidth(both) <= m.needsRoom() {
				v.Needs = both
			}
		}
	case m.tv.RestoreUnread():
		v.Needs = ""
		if n := inboxview.Count(m.inboxItems()); n > 0 {
			v.Needs = inInbox(n)
		}
	default:
		if waits := m.homeWaits(); waits != "" {
			v.Needs = waits
		} else if m.inbox.FirstReadRunning() || !m.pollAnswered && m.agents.Listing() {
			v.Needs = ""
		}
	}
	v.Notes = append(v.Notes, m.updateNotes(ui.HomeFootWidth(m.width)-1)...)
	for _, p := range homePlaces() {
		v.Places = append(v.Places, ui.HomePlace{Name: p.name, Key: p.key, Does: p.does})
	}
	return v
}

func (m *Model) needsRoom() int { return max(10, min(78, m.width-4)-2) }

func (m *Model) homeWaits() string {
	if n := inboxview.Count(m.inboxItems()); n > 0 {
		return "no agent needs you · " + inInbox(n)
	}
	if word := m.pullsAtWord(); word > 0 {
		return pipeline.WordWaits(word)
	}
	return ""
}

func inInbox(n int) string { return strconv.Itoa(n) + " in the inbox" }

// needsNames is the names of the agents that need you, in the order of the
// list. The same name in two projects gets its project:
// "lead (api)" and "lead (web)".
func (m *Model) needsNames() []string {
	type who struct{ name, where string }
	var all []who
	count := map[string]int{}
	rows := m.agents.InboxRows()
	where := projectLabels(rows)
	for _, r := range agentsview.NeedYou(rows) {
		all = append(all, who{r.Name, where[r.ProjectID]})
		count[r.Name]++
	}
	var out []string
	for _, w := range all {
		if count[w.name] > 1 && w.where != "" {
			out = append(out, w.name+" ("+w.where+")")
		} else {
			out = append(out, w.name)
		}
	}
	return out
}

// needsLine is "2 agents need you: lead and worker-a", in at most width columns:
// the whole names that fit, then "and N more". With no room for any name it
// is just the count.
func needsLine(names []string, width int) string {
	return needsLineOf(common.Plural(len(names), "agent")+needVerb(len(names)), names, width)
}

func needVerb(n int) string {
	if n == 1 {
		return " needs you"
	}
	return " need you"
}

func (m *Model) needsHead(agents int) string {
	switch requests := len(m.inbox.Requests); {
	case requests == 0:
		return common.Plural(agents, "agent") + needVerb(agents)
	case agents == 0:
		return common.Plural(requests, "request") + needVerb(requests)
	default:
		return strconv.Itoa(agents+requests) + needVerb(agents+requests)
	}
}

func (m *Model) requestNames() []string {
	var out []string
	for _, it := range m.inbox.Requests {
		name := it.Short
		if name == "" {
			name = it.Title
		}
		out = append(out, common.CleanLine(name, 60))
	}
	return out
}

func (m *Model) nextUp() tea.Cmd {
	ids := m.requestItems()
	at := -1
	if it, ok := m.inbox.Selected(m.inboxItems()); ok && m.inbox.Open {
		at = slices.Index(ids, it.ID)
	}
	switch agents := len(m.agents.NextUpRows()); {
	case len(ids) == 0:
	case agents == 0:
		return m.goToRequest(ids, (at+1)%len(ids))
	case at >= 0 && at+1 < len(ids), at < 0 && m.agents.OnLastNextUp():
		return m.goToRequest(ids, at+1)
	}
	m.agents.NextUp()
	if m.inbox.Open {
		m.inboxFollowAgents()
	}
	return nil
}

func (m *Model) requestItems() (ids []string) {
	for _, it := range m.inboxItems() {
		if it.Kind == inboxview.KindRequest {
			ids = append(ids, it.ID)
		}
	}
	return ids
}

func (m *Model) goToRequest(ids []string, at int) tea.Cmd {
	var cmd tea.Cmd
	if !m.inbox.Open {
		cmd = m.inboxOpen()
	}
	m.showView(common.ViewAgents)
	m.inbox.Point(ids[at])
	m.notice = strconv.Itoa(at+1) + " of " + common.Plural(len(ids), "request") + " waiting for your answer: Enter shows it, y or n answers"
	return cmd
}

func needsLineOf(head string, names []string, width int) string {
	for k := len(names); k >= 1; k-- {
		var list string
		switch {
		case k == len(names) && k == 1:
			list = names[0]
		case k == len(names):
			list = strings.Join(names[:k-1], ", ") + " and " + names[k-1]
		default:
			list = strings.Join(names[:k], ", ") + " and " + strconv.Itoa(len(names)-k) + " more"
		}
		if line := head + ": " + list; ansi.StringWidth(line) <= width {
			return line
		}
	}
	// Not even one whole name fits: the first, cut with an ellipsis.
	rest := ""
	if len(names) > 1 {
		rest = " and " + strconv.Itoa(len(names)-1) + " more"
	}
	if room := width - ansi.StringWidth(head+": "+rest); room >= 6 {
		return head + ": " + ansi.Truncate(names[0], room, "…") + rest
	}
	return head
}

// homeAtStart opens Home on every launch, with the cursor on Agents, so Enter
// or Esc goes to the list.
func (m *Model) homeAtStart() {
	if homeAuto {
		m.home.cursor = 0
		m.openOverlay(ovHome)
	}
}

// homePanelKey is every key of open Home. It takes them all except the ones
// that leave it on purpose: ":" and "?" (the palette and the key list), ","
// (Settings), q, W, the flip key and the agent labels (which close Home and
// then do what they do on the list). Esc, ~ and Enter on Agents go back to
// the list (Esc and ~ to the inbox when Home was opened from there).
func (m *Model) homePanelKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	key := msg.String()
	places := homePlaces()
	switch key {
	case "esc", homeOpenKey:
		m.closeOverlay()
	case "j", "down":
		m.home.cursor = min(m.home.cursor+1, len(places)-1)
	case "k", "up":
		m.home.cursor = max(m.home.cursor-1, 0)
	case "enter":
		p := places[min(max(m.home.cursor, 0), len(places)-1)]
		if p.name == homeAgents {
			m.closeOverlay()
			m.inboxClose()
			return nil, true
		}
		return m.homeOpen(p), true
	case "tab": // the inbox, as on the list
		return m.homeOpen(places[1]), true
	case "y", "n":
		if !m.updateAsks() || m.answerRefused(msg) || m.updateNotSeen() {
			return nil, true
		}
		return m.updateAnswer(key == "y"), true
	case ":", "?", "q", ",":
		return nil, false
	case "R": // agents a restart stopped: Home says so, and R asks on the list
		m.closeOverlay()
		return nil, false
	case nextUpKey, flipKey:
		m.closeOverlay()
		return nil, false
	default:
		return m.homeOtherKey(key)
	}
	return nil, true
}

func (m *Model) homeOtherKey(key string) (tea.Cmd, bool) {
	if key == "c" {
		m.notice = "c starts an agent on the list: Enter on agents, or Esc"
		return nil, true
	}
	return m.panelLabelKey(key)
}

// panelLabelKey is an agent label pressed in Home or the Guide: it closes the
// panel and goes on to the list, which shows that agent (O and I only when a
// two-letter label starts with them). Any other key does nothing.
func (m *Model) panelLabelKey(key string) (tea.Cmd, bool) {
	if ui.IsLabelPrefix(key) && !m.agents.LabelPrefixHeld(key) {
		return nil, true
	}
	if ui.IsLabelKey(key) {
		m.closeOverlay()
		return nil, false
	}
	return nil, true // nothing else acts on an agent or on the list behind
}

// homeOpen opens a place. Home closes first; when the place opened nothing
// (a refusal, or a place that only says something, such as :machines) Home
// comes back with the notice, so the newcomer is not dropped on the list.
func (m *Model) homeOpen(p homePlace) tea.Cmd {
	m.closeOverlay()
	cmd := p.open(m)
	if !m.oneOverlayOpen() && !m.helpOpen && !m.switcherOpen() && !m.inbox.Open && !m.line.open() {
		notice := m.notice
		m.openOverlay(ovHome)
		m.notice = notice
		return cmd
	}
	if m.one.overlay != ovHome {
		m.home.backTo = m.homePlaceID() // Esc in this place comes back here
	}
	return cmd
}

// ---- Esc and Home ----
//
// The idea in plain words: Esc is the key that always means "back". It keeps
// every job it had (close a panel, clear a search or a half-typed g or z, end
// a label's wait, cancel a question, put back the agent shown beside Arbor),
// and only when it would do nothing at all on the list does it open Home. A
// place opened from Home's menu goes back to Home on Esc, the way a page
// opened from a menu goes back to the menu; the same place opened by its own
// key closes to the list as before.

// homePlaceOpen reports whether one of the places Home opens is open: a
// panel, the key list, the project list, the inbox.
func (m *Model) homePlaceOpen() bool { return m.homePlaceID() != "" }

// homePlaceID names the place that is open, "" for the bare list. A panel
// wins over the inbox under it; the key list counts only on its own (the
// key list over Settings is still Settings, so Esc closing the key list
// leaves Settings, which still goes back to Home).
func (m *Model) homePlaceID() string {
	switch {
	case m.oneOverlayOpen():
		return "panel:" + m.one.overlay.name()
	case m.switcherOpen():
		return "projects"
	case m.inbox.Open:
		return "inbox"
	}
	return ""
}

// homeBack reports whether the place open now is the one Home opened.
func (m *Model) homeBack() bool {
	return m.home.backTo != "" && m.home.backTo == m.homePlaceID()
}

// escOpensHome reports whether Esc, pressed now, has nothing else to do: the
// list shows with nothing open over it or waiting on a key, no search or
// half-typed motion, no label wait, no close waiting on /close, and no agent
// shown beside Arbor. handleKey asks it before any handler sees the key;
// handleLeftPaneKey opens Home only when this said yes and no handler took
// the key on the way. That bottom position is what really keeps every older
// Esc job first; this check is the second guard.
func (m *Model) escOpensHome() bool {
	return m.oneLabelsReach() && !m.inbox.Open && m.agents.LabelWaiting() == "" && !m.agents.IsShown() &&
		!m.one.record && !m.agents.DiffShown() && m.motion.prefix == "" && !m.motion.searching(m.view) &&
		!m.closeEscBusy()
}

// homeBeforeKey runs before every key: it drops the mark when the place
// Home opened is no longer what is open (closed in the background, say by a
// tmux next-up jump), and says whether it still holds.
func (m *Model) homeBeforeKey() bool {
	if !m.homeBack() {
		m.home.backTo = ""
		return false
	}
	return true
}

// homeAfterKey runs after every key. While the place Home opened is still
// what is open nothing happens: an Esc that only ended an inner step (a text
// box, a confirm, a sub-page) leaves it open. Once anything else is open
// (another place by its own key, Home itself) or nothing is, the mark is
// dropped; only an Esc that closed that very place down to the bare list
// opens Home again (held tells it the place was open before the key).
func (m *Model) homeAfterKey(esc, held bool) tea.Cmd {
	if m.home.backTo == "" || m.homeBack() {
		return nil
	}
	m.home.backTo = ""
	if !esc || !held || m.homePlaceOpen() {
		return nil
	}
	notice := m.notice
	cmd := m.openOverlay(ovHome)
	m.notice = notice
	return cmd
}

// ---- the Guide ----

// openGuide opens the Guide at its top. fromHome makes Esc go back to Home.
func (m *Model) openGuide(fromHome bool) tea.Cmd {
	cmd := m.openOverlay(ovGuide)
	m.home.top, m.home.fromHome = 0, fromHome
	return cmd
}

// guideLines is the Guide laid out for a width (kept until the width
// changes).
func (m *Model) guideLines(width int) []ui.GuideLine {
	if m.home.lines == nil || m.home.width != width {
		m.home.lines, m.home.width = ui.GuideLines(docs.Guide, width), width
	}
	return m.home.lines
}

// guideDrawn is the Guide's lines as the last draw laid them out (at half
// the window before the first draw).
func (m *Model) guideDrawn() []ui.GuideLine {
	if m.home.lines != nil {
		return m.home.lines
	}
	return m.guideLines(max(20, m.width/2))
}

// guideText draws the Guide in the panel and remembers its size for the keys.
func (m *Model) guideText(width, height int) []string {
	lines := m.guideLines(width)
	m.home.height, m.home.total = height, len(lines)
	m.home.top = ui.GuideClamp(m.home.top, len(lines), height)
	return ui.RenderGuide(lines, m.home.top, width, height, m.home.fromHome)
}

// guidePage is how many lines a page key moves: the rows of the last draw
// but one, so a line of the old page stays in sight.
func (m *Model) guidePage() int {
	h := m.home.height
	if h <= 0 {
		h = max(4, m.height-4)
	}
	return max(1, h-2)
}

// guidePanelKey is every key of the open Guide; like Home it lets through
// only the keys that leave it on purpose.
func (m *Model) guidePanelKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	key := msg.String()
	scroll := func(to int) {
		total := m.home.total
		if total == 0 {
			total = len(m.guideDrawn())
		}
		m.home.top = ui.GuideClamp(to, total, max(2, m.home.height))
	}
	switch key {
	case "esc":
		if m.home.fromHome {
			return m.openOverlay(ovHome), true
		}
		m.closeOverlay()
	case homeOpenKey:
		return m.openOverlay(ovHome), true
	case "j", "down":
		scroll(m.home.top + 1)
	case "k", "up":
		scroll(m.home.top - 1)
	case " ", "pgdown":
		scroll(m.home.top + m.guidePage())
	case "b", "pgup":
		scroll(m.home.top - m.guidePage())
	case "g", "home":
		scroll(0)
	case "G", "end":
		scroll(m.home.total)
	case "n":
		scroll(ui.GuideSectionAt(m.guideDrawn(), m.home.top, 1))
	case "p":
		scroll(ui.GuideSectionAt(m.guideDrawn(), m.home.top, -1))
	case ":", "?", "q", ",":
		return nil, false
	case nextUpKey, flipKey:
		m.closeOverlay()
		return nil, false
	default:
		return m.panelLabelKey(key)
	}
	return nil, true
}
