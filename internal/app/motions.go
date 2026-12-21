package app

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

// This file is vim mode's key handling for the lists (Tree, Agents,
// Settings and the switcher and pickers).
//
// The idea in plain words: some vim keys take two key presses to say ("gg" is
// "g, then g"). So Arbor keeps a little memory of the key typed so far
// (motionState). Each key press either starts that memory, finishes a command
// (and clears it), or cancels it.
//
// The memory is a tiny state machine: the state is "nothing pending" or "a g
// or z is waiting for its second key", and feed moves between them. feed knows
// nothing about lists; it only turns keys into a motion. Applying the motion
// to the list that is showing is further down. A count typed before a move
// (9j, 12G, 3 Ctrl-d) is kept in the same memory until the move comes.
//
// Everything here runs only when Model.Vim() is on and the left pane has
// focus. No text box sees any of it.

// motionKind says which command a finished key sequence means.
type motionKind int

// The commands. motionNone means "no command (yet)".
const (
	motionNone       motionKind = iota
	motionDown                  // j, down
	motionUp                    // k, up
	motionTop                   // gg
	motionBottom                // G
	motionHalfDown              // Ctrl-d
	motionHalfUp                // Ctrl-u
	motionOpenFold              // zo
	motionCloseFold             // zc
	motionToggleFold            // za
	motionSearch                // /
	motionNext                  // n while a search is active
	motionPrev                  // N while a search is active
	motionLeft                  // h
	motionRight                 // l
	motionCommand               // :
	motionPageDown
	motionPageUp
	motionNextHead
	motionPrevHead
	motionScrollMiddle
	motionScrollTop
	motionScrollBottom
)

const maxCountDigits = 4

const endedRowDigitCounts = true

// motion is one finished command.
type motion struct {
	kind  motionKind
	count int
}

// motionState is the memory of keys typed so far.
type motionState struct {
	prefix string // "g" or "z" while waiting for the second key, else ""
	count  string
	query  string // the last search; while it is set, n and N step through matches
	// queryView is the view the search was made in. A search belongs to one
	// list, so in any other view n and N keep their ordinary meanings.
	queryView common.ViewKind
	oneTop    *int
	onePlace  string
}

// feedResult is what feed decided about one key.
type feedResult struct {
	mo       motion
	consumed bool // true if the key was used here and must go no further
}

// pending is the text for the status bar: the key waiting for its partner, or
// the active search when nothing is waiting. "" when there is nothing.
func (s *motionState) pending(view common.ViewKind) string {
	if s.count != "" || s.prefix != "" {
		return s.count + s.prefix
	}
	if s.searching(view) {
		return "/" + common.Shorten(s.query, 12)
	}
	return ""
}

// searching reports whether a search is active in the given view.
func (s *motionState) searching(view common.ViewKind) bool {
	return s.query != "" && s.queryView == view
}

// clear forgets the waiting prefix and count (not the search).
func (s *motionState) clear() { s.prefix, s.count = "", "" }

func (s *motionState) chordEnd(key string) bool {
	switch s.prefix {
	case "g":
		return key == "g"
	case "z":
		return strings.Contains("ztbaoc", key) && len(key) == 1
	}
	return false
}

func (s *motionState) takeCount() int {
	n, _ := strconv.Atoi(s.count)
	s.count = ""
	return n
}

func countDigit(key string, started bool) bool {
	if len(key) != 1 || key[0] < '0' || key[0] > '9' {
		return false
	}
	return key != "0" || started
}

// feed takes one key name (as tea.KeyMsg.String() gives it) and moves the
// state machine along. searchActive says whether n and N should mean "next
// match": without an active search they keep their ordinary meanings.
func (s *motionState) feed(key string, searchActive bool) feedResult {
	if s.prefix != "" {
		return s.finishPrefix(key)
	}
	if countDigit(key, s.count != "") {
		if len(s.count) < maxCountDigits {
			s.count += key
		}
		return feedResult{consumed: true}
	}
	switch key {
	case "g", "z":
		s.prefix = key
		return feedResult{consumed: true}
	case "esc":
		return s.escape(searchActive)
	}
	mo, ok := plainMotion(key, searchActive)
	mo.count = s.takeCount()
	if !ok {
		return feedResult{} // not a vim key: it goes on to the view
	}
	return feedResult{mo: mo, consumed: true}
}

// finishPrefix handles the key after g or z. Anything that does not complete
// a command cancels the whole thing and is swallowed, like vim does, so for
// example "z" then "o" can never fall through as the project switcher key.
func (s *motionState) finishPrefix(key string) feedResult {
	prefix := s.prefix
	s.prefix = ""
	count := s.takeCount()
	kinds := map[string]motionKind{
		"gg": motionTop,
		"zo": motionOpenFold, "zc": motionCloseFold, "za": motionToggleFold,
		"zz": motionScrollMiddle, "zt": motionScrollTop, "zb": motionScrollBottom,
	}
	kind, ok := kinds[prefix+key]
	if !ok {
		return feedResult{consumed: true}
	}
	return feedResult{mo: motion{kind: kind, count: count}, consumed: true}
}

// escape clears whatever is pending. With nothing pending it clears the
// search; with neither it is not used, so Esc keeps its ordinary meaning.
func (s *motionState) escape(searchActive bool) feedResult {
	switch {
	case s.prefix != "" || s.count != "":
		s.clear()
		return feedResult{consumed: true}
	case searchActive:
		s.query = ""
		return feedResult{consumed: true}
	}
	return feedResult{}
}

// plainMotion maps the keys that need no prefix to their commands.
func plainMotion(key string, searchActive bool) (motion, bool) {
	switch key {
	case "j", "down":
		return motion{kind: motionDown}, true
	case "k", "up":
		return motion{kind: motionUp}, true
	case "G":
		return motion{kind: motionBottom}, true
	case "ctrl+d":
		return motion{kind: motionHalfDown}, true
	case "ctrl+u":
		return motion{kind: motionHalfUp}, true
	case "ctrl+f":
		return motion{kind: motionPageDown}, true
	case "ctrl+b":
		return motion{kind: motionPageUp}, true
	case "}":
		return motion{kind: motionNextHead}, true
	case "{":
		return motion{kind: motionPrevHead}, true
	case "h":
		return motion{kind: motionLeft}, true
	case "l":
		return motion{kind: motionRight}, true
	case "/":
		return motion{kind: motionSearch}, true
	case ":":
		return motion{kind: motionCommand}, true
	case "n":
		return motion{kind: motionNext}, searchActive
	case "N":
		return motion{kind: motionPrev}, searchActive
	}
	return motion{}, false
}

// ---- lists ----

// motionList is a list as the motions see it: how long it is, where the
// cursor is and how to move it. Each view and picker builds one (see
// leftList and the overlay functions), so the motions are written once.
type motionList struct {
	size   int
	cursor int                // the cursor's index, or -1 when nothing is selected
	jump   func(i int)        // put the cursor on index i (always in range)
	step   func(delta int)    // move by delta rows, the way j and k do
	label  func(i int) string // the text "/" searches
	page   int                // rows in a half page
	// enter sends the Enter key to whatever handles this list; l uses it.
	enter func() tea.Cmd
	// search, if set, is the list "/" and n/N look through instead of this
	// one (the Tree includes nodes hidden by folding).
	search *motionList
	head   func(i int) bool
	place  func(where string)
}

// halfPage is the number of rows in half of the left pane's list.
func (m *Model) halfPage() int {
	_, _, paneH := m.layout()
	return max(1, (paneH-2)/2) // 2 rows go to the title and the tabs
}

// overlayHalfPage is the same for the full-screen switcher and pickers.
func (m *Model) overlayHalfPage() int {
	return max(1, (m.height-8)/2)
}

// flatList builds a motionList for a plain list whose cursor is one int:
// the Settings page, the switcher and the pickers.
func flatList(size int, cursor *int, label func(int) string, page int) motionList {
	return motionList{
		size:   size,
		cursor: common.ClampTo(*cursor, size),
		jump:   func(i int) { *cursor = i },
		step:   func(d int) { *cursor = common.ClampTo(*cursor+d, size) },
		label:  label,
		page:   page,
	}
}

// leftList returns the list the left pane is showing, or false when the view
// has no list.
func (m *Model) leftList() (motionList, bool) {
	var l motionList
	switch m.view {
	case common.ViewAgents:
		l = m.agentsMotions()
	case common.ViewSettings:
		l = m.settingsMotions()
	default:
		return l, false
	}
	if l.enter == nil { // every view but the Tree: l is the view's own enter
		l.enter = func() tea.Cmd {
			cmd, _ := m.handleLeftViewKey(tea.KeyMsg{Type: tea.KeyEnter})
			return cmd
		}
	}
	return l, true
}

// stepRepeatedly turns a move-one-row function (+1 or -1) into a move-by-delta
// function. The function is passed as a value: m.moveHomeCursor without
// parentheses is the method itself, ready to be called later.
func (m *Model) stepRepeatedly(one func(int)) func(int) {
	return func(delta int) {
		dir := 1
		if delta < 0 {
			dir = -1
		}
		for i := 0; i < abs(delta); i++ {
			one(dir)
		}
	}
}

// ---- applying motions ----

func (l motionList) moveBy(rows int) {
	from := max(l.cursor, 0)
	l.jump(common.ClampTo(from+rows, l.size))
}

func (l motionList) headBy(dir, n int) {
	if l.head == nil {
		return
	}
	at := l.cursor
	if at < 0 {
		at = 0
		n--
	}
	for ; n > 0; n-- {
		next := at + dir
		for next >= 0 && next < l.size && !l.head(next) {
			next += dir
		}
		if next < 0 || next >= l.size {
			at = common.ClampTo(next, l.size)
			break
		}
		at = next
	}
	l.jump(at)
}

func (l motionList) countRow(n int) int { return common.ClampTo(n-1, l.size) }

// applyListMotion carries out a motion that only needs a list: moves, jumps
// and searching steps. It reports whether the motion was one of those.
func (m *Model) applyListMotion(l motionList, mo motion) bool {
	switch mo.kind {
	case motionDown, motionUp, motionTop, motionBottom, motionHalfDown, motionHalfUp, motionNext, motionPrev,
		motionPageDown, motionPageUp, motionNextHead, motionPrevHead, motionScrollMiddle, motionScrollTop, motionScrollBottom:
	default:
		return false
	}
	if l.size == 0 {
		return true // an empty list has nowhere to go
	}
	n := min(max(mo.count, 1), l.size)
	switch mo.kind {
	case motionDown:
		l.step(n)
	case motionUp:
		l.step(-n)
	case motionTop:
		l.jump(l.countRow(max(mo.count, 1)))
	case motionBottom:
		if mo.count > 0 {
			l.jump(l.countRow(mo.count))
		} else {
			l.jump(l.size - 1)
		}
	case motionHalfDown:
		l.moveBy(n * l.page)
	case motionHalfUp:
		l.moveBy(-n * l.page)
	case motionPageDown:
		l.moveBy(n * 2 * l.page)
	case motionPageUp:
		l.moveBy(-n * 2 * l.page)
	case motionNextHead:
		l.headBy(1, n)
	case motionPrevHead:
		l.headBy(-1, n)
	case motionScrollMiddle, motionScrollTop, motionScrollBottom:
		if l.place != nil {
			l.place(map[motionKind]string{motionScrollMiddle: "middle", motionScrollTop: "top", motionScrollBottom: "bottom"}[mo.kind])
		}
	case motionNext:
		m.searchStep(l, 1)
	case motionPrev:
		m.searchStep(l, -1)
	default:
		return false
	}
	return true
}

// handleVimKey is the left pane's vim handling. It runs before the view's own
// keys and returns true when it used the key. It does nothing at all when vim
// mode is off.
func (m *Model) handleVimKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if !m.Vim() || m.vimSuspended() {
		return nil, false
	}
	key := msg.String()
	if key == "ctrl+l" { // there is no right pane to go to
		return nil, true
	}
	if key == "ctrl+h" {
		return nil, true // already on the left
	}
	// On the Identities page n is "new role", even during a search (the search ends).
	if m.settingsOwnsVimKey(key) {
		return nil, false
	}
	if m.digitNotCount(key) {
		return nil, false
	}
	res := m.motion.feed(key, m.motion.searching(m.view))
	if !res.consumed {
		return nil, false
	}
	return m.runMotion(res.mo)
}

func (m *Model) digitNotCount(key string) bool {
	if m.motion.count != "" || m.motion.prefix != "" || !countDigit(key, false) || m.view != common.ViewAgents {
		return false
	}
	if m.agents.AnswerModeOn() || m.agents.AnswerWaiting() {
		return true
	}
	row, ok := m.agents.CursorRow()
	return !endedRowDigitCounts && ok && agentsview.IsEndedRow(row)
}

// runMotion carries out a finished motion on the list that is showing.
func (m *Model) runMotion(mo motion) (tea.Cmd, bool) {
	if mo.kind == motionNone {
		return nil, true // only part of a command so far
	}
	switch mo.kind {
	case motionSearch:
		m.openLine(common.LineSearch)
		return nil, true
	case motionCommand:
		m.openLine(common.LineCommand)
		return nil, true
	case motionLeft, motionRight, motionOpenFold, motionCloseFold, motionToggleFold:
		return m.runSideMotion(mo), true
	default:
		// the other motions are list motions, handled below
	}
	l, ok := m.leftList()
	if !ok {
		return nil, mo.kind != motionDown && mo.kind != motionUp // j and k keep their old effect
	}
	m.applyListMotion(l, mo)
	return nil, true
}

// runSideMotion handles h, l and the z commands. They mean something only in
// the Agents view, where headings fold; in flat lists l is enter and the rest do
// nothing. (Settings is the exception: h and l switch its tabs.)
func (m *Model) runSideMotion(mo motion) tea.Cmd {
	switch m.view {
	case common.ViewSettings:
		return m.settingsSideMotion(mo)
	case common.ViewAgents:
		m.agentsSideMotion(mo)
	default:
		// no other view has side motions of its own; l falls to the shared handling below
	}
	if mo.kind == motionRight {
		if l, ok := m.leftList(); ok {
			return l.enter()
		}
	}
	return nil
}

// vimSuspended reports whether a question or a text box in the left pane
// needs every key for itself.
func (m *Model) vimSuspended() bool {
	return m.agentsSuspendsVim() || m.settingsSuspendsVim()
}

// ---- search ----

// searchFrom runs a committed search typed with "/": it sets the query and
// jumps to the first match after the cursor.
func (m *Model) searchFrom(query string) {
	query = strings.TrimSpace(query)
	if query == "" {
		return // an empty search keeps the old one
	}
	m.motion.query, m.motion.queryView = query, m.view
	if l, ok := m.leftList(); ok {
		m.searchStep(l, 1)
	}
}

// searchStep moves to the next (dir 1) or previous (dir -1) row
// whose label contains the query, ignoring case. It wraps around the ends.
// With no match anywhere the cursor stays and a notice says so.
func (m *Model) searchStep(l motionList, dir int) {
	if l.search != nil { // the Tree searches folded nodes too
		l = *l.search
	}
	next := findMatch(l, strings.ToLower(m.motion.query), l.cursor, dir)
	if next < 0 {
		m.notice = "No match for " + common.Shorten(m.motion.query, 30)
		return
	}
	l.jump(next)
}

// findMatch looks for a row after (dir 1) or before (dir -1) from whose label
// contains query, wrapping past the end. It returns -1 for no match. The row
// "from" itself is checked last, after going all the way around.
func findMatch(l motionList, query string, from, dir int) int {
	if l.size == 0 {
		return -1
	}
	for i := 1; i <= l.size; i++ {
		// Adding l.size before % keeps the index positive when going back.
		at := ((from+dir*i)%l.size + l.size) % l.size
		if from < 0 && dir > 0 {
			at = i - 1 // nothing selected: start from the first row
		}
		if strings.Contains(strings.ToLower(l.label(at)), query) {
			return at
		}
	}
	return -1
}
