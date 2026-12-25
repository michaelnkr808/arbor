package agentsview

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is notes on lines of a diff: Tab in the diff pane (agents_diff.go)
// moves the keys into the diff, where a line cursor picks a line or a range
// and Enter writes a note about it in a box like the reply box. The notes
// collect for that agent, and Ctrl+S sends them all as one message, through
// the same path as a reply (diff_notes_send.go).
//
// The idea in plain words: the comments you leave on a pull request, but on
// an agent's work while it is still at it, and they reach the agent as a
// message it can act on (diff_notes_msg.go has its exact shape).
//
// Notes live in this window's memory, per agent (its record, so they follow
// it through a restart in place; an agent Arbor did not start that is stopped
// by w or runs in a new pane loses them, with a line saying so), until they
// are sent or Arbor quits. They survive
// leaving the diff, moving to another agent and D. A note keeps the lines
// it is about as they were; a later read of the diff that shows other code
// there marks it, and it is still sent with the lines as written.

// notesState is the notes of every agent, and the diff's keys.
type notesState struct {
	All map[string]*agentNotes // by agent (notesOwner)
	// Focus: the diff has the keys (Tab), for the diff of the agent whose
	// record is FocusOwner (notesOwner), whatever its row key is now. It
	// ends by itself when that diff is no longer shown.
	Focus      bool
	FocusOwner string
	Cursor     int  // the line cursor: an index into the diff's lines
	Anchor     int  // where v started a range, -1 for none
	Follow     bool // keep the cursor in sight at the next draw
	Box        noteBox
	// Draft is the text of a note box that closed by itself (its agent's
	// diff went away while it was open): Enter on that line brings it back.
	Draft *noteDraft
	// Hold: the diff lost the keys by itself (loseNotes). Every key is
	// ignored until Esc, never handed to the list; HoldWhy is what happened,
	// HoldN the keys ignored.
	Hold    bool
	HoldWhy string
	HoldN   int
	// HoldAlso is what another part said in the update that lost a typed
	// note, shown after the line about that note.
	HoldAlso string
	// askDrop is Ctrl+X's question: y drops all notes, n or Esc keeps them.
	askDrop bool
	// lastSaid is the last line the notes put on the bottom line (notesSay).
	lastSaid string
	// waitN is the keys ignored while the diff that has the keys takes no
	// note (still read, no lines, not read), said on the bottom line.
	waitN int
	// armMaybe and armCold are a first Ctrl+S that warned (the notes may be
	// in the agent's box already, its cache is cold): the next Ctrl+S sends.
	// Any other key ends them.
	armMaybe, armCold bool
	sending           *notesSending // a send under way (diff_notes_send.go)
	nextID            int
	firstShown        int // the first line of the diff in sight at the last draw
	// lines is the diff's lines (diffLinesOf), read for the text linesOf.
	lines   []diffLine
	linesOf string
}

// agentNotes is one agent's notes.
type agentNotes struct {
	Notes []*diffNote
	// MaybeSent: a send of these notes was pasted but not seen to go (it may
	// be sitting in the agent's box): Ctrl+S asks once before sending again.
	MaybeSent bool
}

// noteDraft is a note box's text kept when the box closed by itself.
type noteDraft struct {
	Box  noteBox
	Text string
}

// noteBox is the box a note is written in: the reply box's editor and
// drawing (ui.NewReplyArea, ui.RenderReplyBox), its own keys.
type noteBox struct {
	Open    bool
	Input   replyArea
	Width   int
	Top     int
	Edit    int // the id of the note being changed, 0 for a new one
	Owner   string
	Path    string
	Mode    diffMode
	Words   string
	Lines   []notedLine
	Program string // the agent's program, for the message's limit
}

// notesOwner is whose notes the diff of the agent with row key belongs to:
// its record (the node with the worktree), in its project. "" when it has
// none.
func (m *State) notesOwner(key string) string {
	if key == "" {
		return ""
	}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range ui.AllNodes(p.Tree) {
			if n.Type.IsAgent() && nodeKey(n) == key {
				if o := ownerOf(p.ID, n); o != "" {
					return o
				}
			}
		}
	}
	return ""
}

// ownerOf is the notes' owner for record n of project projectID: the
// project, the node id, and what makes it this agent and no other (ownerID).
// A node id is reused once its record is gone, so the id alone could hand
// one agent's notes to the next agent made in its place. "" for a node with
// no worktree of its own.
func ownerOf(projectID string, n *tree.Node) string {
	if _, ok := n.BranchInfo(); !ok && sharedDir(n) == "" {
		return ""
	}
	return projectID + "\x00" + n.ID + "\x00" + ownerID(n)
}

// ownerID is what tells an agent from another one that got its node id: its
// worktree, branch and fork point; for an agent Arbor did not start, its
// folder and its pane, which stay the same through /clear, /resume and a
// restart in place (its program's id does not). With the node id in the
// owner, and notesTidy dropping gone records at each poll, a reused id never
// meets old notes.
func ownerID(n *tree.Node) string {
	if n.WorktreePath != "" {
		return "w\x00" + n.WorktreePath + "\x00" + n.WorktreeBranch + "\x00" + n.ForkPoint
	}
	return outsidePrefix + n.ClaudeCwd + "\x00" + n.Process.TmuxPane
}

// outsidePrefix starts the ownerID of an agent Arbor did not start. Such an
// agent's record never moves: notesTidy never carries its notes to another
// record, which in its folder could only be another agent.
const outsidePrefix = "o\x00"

// notesTwin is the folder of the agent whose notes owner holds when Arbor
// cannot tell it from another agent it did not start (the same folder and
// pane, or both without one): its notes are then never sent. "" when it can.
func (m *State) notesTwin(owner string) string {
	_, agent := ownerParts(owner)
	if !strings.HasPrefix(agent, outsidePrefix) {
		return ""
	}
	seen := 0
	for _, p := range m.host.ProjectTrees() {
		for _, node := range ui.AllNodes(p.Tree) {
			if !node.Type.IsAgent() {
				continue
			}
			if o := ownerOf(p.ID, node); o != "" {
				if _, a := ownerParts(o); a == agent {
					seen++
				}
			}
		}
	}
	if seen < 2 {
		return ""
	}
	folder, _, _ := strings.Cut(strings.TrimPrefix(agent, outsidePrefix), "\x00")
	return folder
}

// ownerParts splits an owner back into its project and the agent's ownerID.
func ownerParts(owner string) (project, agent string) {
	parts := strings.SplitN(owner, "\x00", 3)
	if len(parts) < 3 {
		return parts[0], ""
	}
	return parts[0], parts[2]
}

// UnsentNotes is how many notes this window holds that no send has taken
// (a note box kept as a draft counts as one), and for how many agents.
func (m *State) UnsentNotes() (notes, agents int) {
	n := &m.agents.Notes
	counted := false
	for owner, a := range n.All {
		here := 0
		for _, note := range a.Notes {
			if !m.noteIsHeld(owner, note.ID) {
				here++
			}
		}
		if here > 0 {
			notes += here
			agents++
			counted = counted || n.Draft != nil && n.Draft.Box.Owner == owner
		}
	}
	if n.Draft != nil {
		notes++
		if !counted && n.Draft.Box.Owner != "" && agents > 0 {
			agents++
		}
	}
	return notes, agents
}

// notesTidy runs at each poll. Notes whose record is gone are dropped, with a
// line saying how many (sayNotesDropped): a new
// agent that gets the old node id never sees them. A record with a worktree
// moved to another project (the same agent: the same ownerID) takes its notes
// along; an agent Arbor did not start never does (outsidePrefix). Notes of
// a project whose tree is not read are kept; so are notes being sent, until
// the send ends.
func (m *State) notesTidy() {
	n := &m.agents.Notes
	if len(n.All) == 0 {
		return
	}
	live := map[string]bool{}
	byAgent := map[string][]string{}
	read := map[string]bool{}
	for _, p := range m.host.ProjectTrees() {
		read[p.ID] = true
		for _, node := range ui.AllNodes(p.Tree) {
			if !node.Type.IsAgent() {
				continue
			}
			if o := ownerOf(p.ID, node); o != "" {
				live[o] = true
				_, agent := ownerParts(o)
				byAgent[agent] = append(byAgent[agent], o)
			}
		}
	}
	var lost []lostNotes
	for owner, a := range n.All {
		if live[owner] || n.sending != nil && n.sending.Owner == owner {
			continue
		}
		project, agent := ownerParts(owner)
		if to := byAgent[agent]; len(to) == 1 && !strings.HasPrefix(agent, outsidePrefix) {
			delete(n.All, owner)
			if b := n.All[to[0]]; b != nil {
				b.Notes, b.MaybeSent = append(b.Notes, a.Notes...), b.MaybeSent || a.MaybeSent
			} else {
				n.All[to[0]] = a
			}
			m.renameOwner(owner, to[0])
			continue
		}
		if read[project] {
			delete(n.All, owner)
			if len(a.Notes) > 0 {
				lost = append(lost, lostNotes{agent: agent, count: len(a.Notes)})
			}
		}
	}
	m.sayNotesDropped(lost)
}

type lostNotes struct {
	agent string
	count int
}

func (m *State) sayNotesDropped(lost []lostNotes) {
	if len(lost) == 0 {
		return
	}
	total := 0
	for _, l := range lost {
		total += l.count
	}
	var words string
	if len(lost) > 1 {
		words = "Dropped " + common.Plural(total, "note") + " of " + common.Plural(len(lost), "agent") + " that went or changed their pane: Arbor can't tell them from other agents now"
	} else if strings.HasPrefix(lost[0].agent, outsidePrefix) {
		folder, _, _ := strings.Cut(strings.TrimPrefix(lost[0].agent, outsidePrefix), "\x00")
		words = "Dropped " + common.Plural(lost[0].count, "note") + " for the agent in " + common.CleanLine(folder, 60) + ": it was stopped or runs in another pane now, and Arbor can't tell it is the same agent (notes are kept only while it stays in its pane)"
	} else {
		words = "Dropped " + common.Plural(lost[0].count, "note") + " for an agent that is gone"
	}
	m.host.LogEvent(words)
	if said := m.host.Notice(); said != "" && said != m.agents.Notes.lastSaid {
		words += " · " + said
	}
	m.host.SetNotice(words)
}

// ownerLive reports whether owner's record is still in a project's tree.
func (m *State) ownerLive(owner string) bool {
	for _, p := range m.host.ProjectTrees() {
		for _, node := range ui.AllNodes(p.Tree) {
			if node.Type.IsAgent() && ownerOf(p.ID, node) == owner {
				return true
			}
		}
	}
	return false
}

// renameOwner moves every reference to owner from to (a record that moved).
func (m *State) renameOwner(from, to string) {
	n, d := &m.agents.Notes, &m.agents.Diff
	for _, s := range []*string{&d.Owner, &n.FocusOwner, &n.Box.Owner} {
		if *s == from {
			*s = to
		}
	}
	if n.Draft != nil && n.Draft.Box.Owner == from {
		n.Draft.Box.Owner = to
	}
}

// notesOf is the notes of owner, made when create is true and it has none.
func (m *State) notesOf(owner string, create bool) *agentNotes {
	n := &m.agents.Notes
	if owner == "" {
		return nil
	}
	if a := n.All[owner]; a != nil || !create {
		return a
	}
	if n.All == nil {
		n.All = map[string]*agentNotes{}
	}
	a := &agentNotes{}
	n.All[owner] = a
	return a
}

// shownNotes is the notes of the agent whose diff is shown (nil for none).
func (m *State) shownNotes() *agentNotes {
	return m.notesOf(m.agents.Diff.Owner, false)
}

// diffLines is the shown diff's lines, read once per text.
func (m *State) diffLines() []diffLine {
	n, text := &m.agents.Notes, m.agents.Diff.Text
	if n.lines == nil || n.linesOf != text {
		n.lines, n.linesOf = diffLinesOf(text), text
	}
	return n.lines
}

// The keys and the diff, in plain words: Tab on a diff that is open or
// opening for the row under the cursor, and is what the panel shows, gives
// it the keys at once, always.
// From then on only Esc and Tab give them back to the list. While no note
// can be taken (the diff is still read, has no lines, could not be read,
// or the agent has no record) every other key is ignored and the bottom
// line says why. If the diff goes away by itself (its row changed by a
// click or a poll, the agent is gone), the keys do not go to the list: they
// are held (Hold) until Esc, and the bottom line says so while it lasts.
// No timer and no Enter ends anything.

// diffIsPanel reports whether the diff is what the panel shows: no answer
// mode, offer, reply box or branch question of this view over it, and none
// of the shell's own panels (the host says, when it can: app host_agents.go).
// Only then does Tab give it the keys.
func (m *State) diffIsPanel() bool {
	if !m.diffOn() || m.AnswerModeOn() || m.AnswerAllOn() || m.ReplyOpen() || m.PromptOpen() {
		return false
	}
	if h, ok := m.host.(interface{ DiffIsPanel() bool }); ok {
		return h.DiffIsPanel()
	}
	return true
}

// notesReady reports whether the shown diff can take notes: it is read, and
// it read without an error.
func (m *State) notesReady() bool {
	d := &m.agents.Diff
	return m.diffOn() && !d.Loading && d.Err == ""
}

// notesCheckFocus ends the diff's keys when the diff they were given to is
// no longer the one shown: they are then held until Esc (loseNotes).
func (m *State) notesCheckFocus() {
	n := &m.agents.Notes
	if n.Focus && (!m.diffOn() || m.agents.Diff.Owner != n.FocusOwner) {
		m.loseNotes()
	}
}

// notesOn reports whether the diff has the keys and a note can be taken on
// it now: the line cursor is on a line. A cursor not placed yet (the keys
// came while the diff was read) is placed on the first line in sight.
func (m *State) notesOn() bool {
	m.notesCheckFocus()
	n := &m.agents.Notes
	if !n.Focus || n.FocusOwner == "" || !m.notesReady() {
		return false
	}
	lines := m.diffLines()
	if n.Cursor < 0 || n.Cursor >= len(lines) || !lines[n.Cursor].Kind.content() {
		n.Cursor, n.Anchor, n.Follow = m.firstNoteLine(), -1, true
		if n.Cursor < 0 {
			return false // no line a note can be about
		}
	}
	if a := n.Anchor; a >= 0 && (a >= len(lines) || !lines[a].Kind.content() || lines[a].Hunk != lines[n.Cursor].Hunk) {
		n.Anchor = -1 // never a range past the diff's end or over two hunks
	}
	return true
}

// firstNoteLine is the first line in sight a note can be about, else the
// first in the diff, -1 for none.
func (m *State) firstNoteLine() int {
	lines := m.diffLines()
	for i := max(0, m.agents.Notes.firstShown); i < len(lines); i++ {
		if lines[i].Kind.content() {
			return i
		}
	}
	for i := range lines {
		if lines[i].Kind.content() {
			return i
		}
	}
	return -1
}

// notesWaitWhy says why the diff that has the keys takes no note now, and
// how to give the keys back.
func (m *State) notesWaitWhy() string {
	d := &m.agents.Diff
	why := "This diff has no lines a note can be about"
	switch {
	case d.Loading:
		why = "The diff is still being read; keys are ignored until it shows"
	case d.Err != "":
		why = strings.TrimRight(d.Err, ". ")
	case m.agents.Notes.FocusOwner == "":
		why = "Arbor has no record of this agent, so it can't keep notes for it"
	}
	if n := m.agents.Notes.waitN; n > 0 {
		return why + ". " + common.Plural(n, "key") + " ignored; Esc or Tab gives the keys back to the list"
	}
	return why + ". Esc or Tab gives the keys back to the list"
}

// loseNotes ends the diff's keys because its diff went away by itself. The
// keys are held until Esc, never handed to the list. An open note box with
// text in it is kept as a draft while the agent's record is there.
func (m *State) loseNotes() {
	n := &m.agents.Notes
	b := n.Box
	text := ""
	if b.Open {
		text = b.Input.ready().Value()
	}
	m.leaveNotes()
	why := "The diff that had the keys is no longer shown"
	switch {
	case !b.Open:
	case strings.TrimSpace(text) == "":
		why = "The note box closed: the agent's diff is no longer shown"
	case !m.ownerLive(b.Owner):
		why = "The note box closed: the agent's record is gone, and the note you were writing with it"
	default:
		n.Draft = &noteDraft{Box: b, Text: text}
		why = "The note box closed: the agent's diff is no longer shown. Your text is kept: Enter on " +
			common.CleanLine(b.Path, 60) + " " + noteWhere(b.Lines) + " in its diff brings it back"
	}
	other := ""
	if said := m.host.Notice(); said != "" && said != n.lastSaid {
		other = said
	}
	typed := b.Open && strings.TrimSpace(text) != ""
	n.Hold, n.HoldWhy, n.HoldN, n.HoldAlso = true, why, 0, ""
	if typed {
		n.HoldAlso = other
	}
	if other == "" || typed {
		m.notesSay(m.notesHoldNotice())
	}
}

// notesSay puts a line on the bottom line and remembers it as the notes' own,
// so a later line another part said is told from it (loseNotes).
func (m *State) notesSay(text string) {
	m.agents.Notes.lastSaid = text
	m.host.SetNotice(text)
}

// notesHoldNotice is the bottom line while the keys are held.
func (m *State) notesHoldNotice() string {
	n := &m.agents.Notes
	line := n.HoldWhy + ". Keys are ignored; Esc to use the list"
	if n.HoldN > 0 {
		line = n.HoldWhy + ". " + common.Plural(n.HoldN, "key") + " ignored; Esc to use the list"
	}
	if n.HoldAlso != "" {
		line += " · " + n.HoldAlso
	}
	return line
}

// NotesHoldNotice is that bottom line for as long as the keys are held, ""
// otherwise: the shell keeps it there whatever else is said (app model.go).
func (m *State) NotesHoldNotice() string {
	m.notesCheckFocus()
	if !m.agents.Notes.Hold {
		return ""
	}
	return m.notesHoldNotice()
}

// NotesHoldWhy is what made the keys held ("" when they are not): every
// line the hold says starts with it.
func (m *State) NotesHoldWhy() string {
	if !m.agents.Notes.Hold {
		return ""
	}
	return m.agents.Notes.HoldWhy
}

// notesHoldKey takes a key while the keys are held: Esc ends the hold, every
// other key is ignored. It reports whether the key was taken.
func (m *State) notesHoldKey(msg tea.KeyMsg) bool {
	n := &m.agents.Notes
	if !n.Hold {
		return false
	}
	if msg.Type == tea.KeyEsc {
		n.Hold = false
		note := "The list has the keys"
		if n.HoldN > 0 {
			note += " (" + common.Plural(n.HoldN, "key") + " typed before Esc ignored)"
		}
		m.notesSay(note)
		return true
	}
	if msg.Type == tea.KeyRunes {
		n.HoldN += len(msg.Runes)
	} else {
		n.HoldN++
	}
	m.notesSay(m.notesHoldNotice())
	return true
}

// NotesTakeKeys reports whether the diff has the keys, or they are held
// after it went away: the shell then gives every key here, as it does to
// the reply box.
func (m *State) NotesTakeKeys() bool {
	m.notesCheckFocus()
	n := &m.agents.Notes
	return n.Focus || n.Hold
}

// NoteBoxOpen reports whether the note box is open: it takes typed text.
func (m *State) NoteBoxOpen() bool {
	m.notesCheckFocus()
	return m.agents.Notes.Focus && m.agents.Notes.Box.Open
}

// NotesPanelState names what the diff pane asks of the keys, for the rule
// that a panel is drawn before it takes a key: "" for the plain diff,
// "notes" while notes can be taken, "note" while the note box is open, the
// drop question, and the states where the diff has the keys and takes no
// note.
func (m *State) NotesPanelState() string {
	n := &m.agents.Notes
	switch {
	case m.NoteBoxOpen():
		return "note"
	case !n.Focus:
		return ""
	case n.askDrop:
		return "notes · drop all?"
	case m.notesOn():
		return "notes"
	case m.agents.Diff.Loading:
		return "notes (reading)"
	}
	return "notes (no note here)"
}

// leaveNotes gives the keys back to the list. The notes stay.
func (m *State) leaveNotes() {
	n := &m.agents.Notes
	n.Focus, n.FocusOwner, n.Anchor, n.armMaybe, n.armCold, n.askDrop = false, "", -1, false, false, false
	m.closeNoteBox()
}

// enterNotes is Tab on a diff that is open or opening: the keys go into it
// at once. The line cursor is placed on the first line in sight a note can
// be about, now or once the diff shows (notesOn).
func (m *State) enterNotes() {
	n := &m.agents.Notes
	n.Focus, n.FocusOwner, n.Cursor, n.Anchor, n.Follow, n.askDrop, n.Hold, n.waitN = true, m.agents.Diff.Owner, -1, -1, true, false, false, 0
	if m.notesOn() {
		m.notesSay("Notes are on: " + notesKeyHelp)
		return
	}
	m.notesSay(m.notesWaitWhy())
}

// notesShows says once that the notes are on, when the diff that has the
// keys has just been read (handleDiff): only when a note can really be
// taken; else why not.
func (m *State) notesShows() {
	n := &m.agents.Notes
	if !n.Focus {
		return
	}
	if m.notesOn() {
		n.waitN = 0
		m.notesSay("The diff shows; notes are on: " + notesKeyHelp)
		return
	}
	if n.Focus {
		m.notesSay(m.notesWaitWhy())
	}
}

// notesProgram is the program of the agent whose diff is shown: Codex or
// Claude.
func (m *State) notesProgram() string {
	row, _ := m.CursorRow()
	return programOf(row.Runtime)
}

// notesKeyHelp is the footer's line of keys while the diff has them.
const notesKeyHelp = "j/k line · v range · ↵ note · n/N next note · D other view · Ctrl+S send · Esc list"

const notesLeftSay = "Back on the list: Tab goes back to the diff's lines, Esc closes the diff"

// notesKey takes a key for the notes: Tab on a shown diff, and every key while
// the diff has them or they are held. The bool is false for a key that is
// not theirs.
func (m *State) notesKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	n := &m.agents.Notes
	key := msg.String()
	m.notesCheckFocus()
	if m.notesHoldKey(msg) {
		return nil, true
	}
	if cmd, used := m.turnUndoAnswer(msg); used {
		return cmd, true
	}
	switch key {
	case "[", "]":
		if !m.FoldPrefixPending() && !n.Box.Open && !n.askDrop && !m.AnswerModeOn() && !m.AnswerAllOn() && !m.ReplyOpen() && !m.PromptOpen() {
			step := -1
			if key == "]" {
				step = 1
			}
			return m.stepTurn(step)
		}
	case "u", "b":
		if cmd, used := m.turnUndoKey(key == "b"); used {
			return cmd, true
		}
	case "D":
		if n.Focus && !n.Box.Open && !n.askDrop && m.agents.Diff.Mode == diffTurns && !m.notesOn() {
			return m.notesOtherView(), true
		}
	}
	if !n.Focus {
		if key == "tab" && m.diffIsPanel() {
			m.enterNotes()
			return nil, true
		}
		return nil, false // Tab under something else is what it is without notes
	}
	if n.Box.Open {
		return m.noteBoxKey(msg), true
	}
	if n.askDrop {
		m.dropAskKey(msg)
		return nil, true
	}
	if key != "ctrl+s" {
		n.armMaybe, n.armCold = false, false
	}
	switch key {
	case "esc":
		if n.Anchor >= 0 {
			n.Anchor = -1 // Esc drops the range first
			return nil, true
		}
		m.leaveNotes()
		m.notesSay(notesLeftSay)
		return nil, true
	case "tab":
		m.leaveNotes()
		m.notesSay(notesLeftSay)
		return nil, true
	}
	if !m.notesOn() { // still read, no lines, not read: every other key is ignored
		if msg.Type == tea.KeyRunes {
			n.waitN += len(msg.Runes)
		} else {
			n.waitN++
		}
		m.notesSay(m.notesWaitWhy())
		return nil, true
	}
	switch key {
	case "j", "down":
		m.notesMove(1, 1)
	case "k", "up":
		m.notesMove(-1, 1)
	case "ctrl+d", "pgdown":
		m.notesMove(1, 10)
	case "ctrl+u", "pgup":
		m.notesMove(-1, 10)
	case "g", "home":
		m.notesMove(-1, len(m.diffLines()))
	case "G", "end":
		m.notesMove(1, len(m.diffLines()))
	case "v":
		if n.Anchor >= 0 {
			n.Anchor = -1
		} else {
			n.Anchor = n.Cursor
		}
	case "n":
		m.notesJump(1)
	case "N":
		m.notesJump(-1)
	case "enter":
		m.openNoteBox()
	case "ctrl+s":
		return m.sendNotes(), true
	case "ctrl+x":
		m.dropAllNotes()
	case "D": // the other view of the diff; the keys stay with the notes
		return m.notesOtherView(), true
	default:
		m.notesSay("In the diff: " + notesKeyHelp)
	}
	return nil, true
}

// notesMove moves the line cursor steps lines that a note can be about, in
// direction dir, as far as it can. With a range started it stays in the
// range's hunk.
func (m *State) notesMove(dir, steps int) {
	n := &m.agents.Notes
	lines := m.diffLines()
	at := n.Cursor
	for i := n.Cursor + dir; i >= 0 && i < len(lines) && steps > 0; i += dir {
		if !lines[i].Kind.content() {
			continue
		}
		if n.Anchor >= 0 && lines[i].Hunk != lines[n.Anchor].Hunk {
			m.notesSay("A note's lines stay in one hunk: Enter writes the note, Esc drops the range")
			break
		}
		at, steps = i, steps-1
	}
	n.Cursor, n.Follow = at, true
}

// notesJump moves the line cursor to the next (dir 1) or the previous note.
func (m *State) notesJump(dir int) {
	n := &m.agents.Notes
	lines := m.diffLines()
	cur := m.noteAt(n.Cursor)
	for i := n.Cursor + dir; i >= 0 && i < len(lines); i += dir {
		if at := m.noteAt(i); at != nil && at != cur {
			n.Cursor, n.Follow = i, true
			if n.Anchor >= 0 && lines[i].Hunk != lines[n.Anchor].Hunk {
				n.Anchor = -1
			}
			return
		}
	}
	if dir > 0 {
		m.notesSay("No note further down")
	} else {
		m.notesSay("No note further up")
	}
}

// sameLine reports whether diff line l is the noted line nl of a note on
// path written in mode, in a diff shown in mode now: the same file, and the
// same number on the same side. A removed line has only its old number, which
// depends on what the diff compares with, so it is matched in its own view
// only.
func sameLine(l diffLine, path string, nl notedLine, mode, now diffMode) bool {
	if l.Path != path || !l.Kind.content() {
		return false
	}
	if nl.Kind == lineDel {
		return l.Kind == lineDel && mode == now && l.Old == nl.Old
	}
	return l.Kind != lineDel && l.New == nl.New
}

// noteAt is the note about line i of the shown diff, nil when none is.
func (m *State) noteAt(i int) *diffNote {
	a := m.shownNotes()
	lines := m.diffLines()
	if a == nil || i < 0 || i >= len(lines) {
		return nil
	}
	for _, note := range a.Notes {
		for _, nl := range note.Lines {
			if sameLine(lines[i], note.Path, nl, note.Mode, m.agents.Diff.Mode) {
				return note
			}
		}
	}
	return nil
}

// notesCheck marks every note of the shown diff's agent whose lines show
// other code in the diff just read: a line at its number with other text, or,
// in the view the note was written in, a line that is no longer in the diff
// at all. A note once marked stays marked.
func (m *State) notesCheck() {
	a := m.shownNotes()
	d := &m.agents.Diff
	if a == nil || !m.notesReady() {
		return
	}
	lines := m.diffLines()
	whole := wholeFiles(lines, d.Cut)
	for _, note := range a.Notes {
		for _, nl := range note.Lines {
			found := false
			for _, l := range lines {
				if sameLine(l, note.Path, nl, note.Mode, d.Mode) {
					found = true
					if l.Text != nl.Text {
						note.Changed = true
					}
					break
				}
			}
			// Not in the diff at all: changed, but only where the diff was
			// read whole. Past the point where Arbor cuts a long diff
			// nothing can be told.
			if !found && note.Mode == d.Mode && (!d.Cut || whole[note.Path]) {
				note.Changed = true
			}
		}
	}
}

// wholeFiles is the files whose whole diff is in lines: all of them when
// the diff was not cut; when it was, every file but the last one shown (the
// cut may have ended it early), and none that is not shown.
func wholeFiles(lines []diffLine, cut bool) map[string]bool {
	out := map[string]bool{}
	last := ""
	for _, l := range lines {
		if l.Path != "" {
			out[l.Path], last = true, l.Path
		}
	}
	if cut {
		delete(out, last)
	}
	return out
}

// notesNewText puts a diff read again in place of the shown one. While the
// diff has the keys, the line cursor and the start of a range are found
// again in it by file and line number: a cursor whose line is gone goes to
// the nearest line a note can be about, and a range whose start is gone, or
// would now cover two hunks, is dropped and that is said. Then the notes
// whose code changed are marked.
func (m *State) notesNewText(text string, cut bool) {
	d := &m.agents.Diff
	n := &m.agents.Notes
	old := m.diffLines()
	at := func(i int) *diffLine {
		if i >= 0 && i < len(old) {
			l := old[i]
			return &l
		}
		return nil
	}
	cur, anc := at(n.Cursor), at(n.Anchor)
	d.Text, d.Cut = text, cut
	if n.Focus && n.Cursor >= 0 { // a cursor not placed yet is placed once a note can be taken (notesOn)
		lines := m.diffLines()
		if i := findDiffLine(lines, cur); i >= 0 {
			n.Cursor = i
		} else {
			n.Cursor = nearestContent(lines, min(n.Cursor, len(lines)-1))
		}
		if n.Anchor >= 0 {
			i := findDiffLine(lines, anc)
			if i < 0 || n.Cursor < 0 || lines[i].Hunk != lines[n.Cursor].Hunk {
				n.Anchor = -1
				m.notesSay("The diff was read again and the range's lines are not where they were, so the range was dropped")
			} else {
				n.Anchor = i
			}
		}
		n.Follow = true
	}
	m.notesCheck()
}

// findDiffLine is the index in lines of the line l was (the same file, kind
// and number; the same text first), -1 when it is not there.
func findDiffLine(lines []diffLine, l *diffLine) int {
	if l == nil || !l.Kind.content() {
		return -1
	}
	found := -1
	for i, x := range lines {
		if x.Path != l.Path || x.Kind != l.Kind || x.Old != l.Old || x.New != l.New {
			continue
		}
		if x.Text == l.Text {
			return i
		}
		if found < 0 {
			found = i
		}
	}
	return found
}

// nearestContent is the line a note can be about nearest to i (below it
// first), -1 when the diff has none.
func nearestContent(lines []diffLine, i int) int {
	i = max(0, i)
	for d := 0; d < len(lines); d++ {
		for _, j := range []int{i + d, i - d} {
			if j >= 0 && j < len(lines) && lines[j].Kind.content() {
				return j
			}
		}
	}
	return -1
}

// dropAllNotes is Ctrl+X in the diff: the first press asks, the second
// drops every note of the agent (say, after the text was sent by hand from
// the agent's box).
func (m *State) dropAllNotes() {
	n := &m.agents.Notes
	a := m.notesOf(m.agents.Diff.Owner, false)
	if a == nil || len(a.Notes) == 0 {
		m.notesSay("No notes to drop")
		return
	}
	if n.sending != nil && n.sending.Owner == m.agents.Diff.Owner {
		m.notesSay("The notes are being sent; drop them once that is done")
		return
	}
	n.askDrop = true
	m.notesSay(dropQuestion(len(a.Notes)))
}

// dropQuestion is Ctrl+X's question. It is a panel state of its own
// (NotesPanelState), so its y counts only once it is drawn.
func dropQuestion(count int) string {
	return "Drop all " + notesCount(count) + " of this agent? y drops them, n or Esc keeps them"
}

// dropAskKey answers Ctrl+X's question: y drops all of the agent's notes,
// n or Esc keeps them, any other key (Ctrl+X held down too) only asks again.
func (m *State) dropAskKey(msg tea.KeyMsg) {
	n := &m.agents.Notes
	owner := m.agents.Diff.Owner
	a := m.notesOf(owner, false)
	switch msg.String() {
	case "y":
		n.askDrop = false
		if a == nil || len(a.Notes) == 0 {
			m.notesSay("No notes to drop")
			return
		}
		if n.sending != nil && n.sending.Owner == owner {
			m.notesSay("The notes are being sent; drop them once that is done")
			return
		}
		count := len(a.Notes)
		delete(n.All, owner)
		m.notesSay("Dropped " + notesCount(count))
	case "n", "esc":
		n.askDrop = false
		m.notesSay("The notes are kept")
	default:
		count := 0
		if a != nil {
			count = len(a.Notes)
		}
		m.notesSay(dropQuestion(count))
	}
}

// ---- the note box ----

// openNoteBox is Enter on the diff: the box to change the note on the line
// under the cursor, or to write one about that line or the range picked.
func (m *State) openNoteBox() {
	n := &m.agents.Notes
	d := &m.agents.Diff
	lines := m.diffLines()
	owner := d.Owner
	program := m.notesProgram()
	if dr := n.Draft; dr != nil && n.Anchor < 0 && dr.Box.Owner == owner && len(dr.Box.Lines) > 0 &&
		sameLine(lines[n.Cursor], dr.Box.Path, dr.Box.Lines[0], dr.Box.Mode, d.Mode) &&
		(dr.Box.Edit == 0 || m.noteByID(owner, dr.Box.Edit) != nil) {
		// the box that closed by itself here: its text comes back
		n.Draft = nil
		n.Box = dr.Box
		n.Box.Open, n.Box.Program, n.Box.Top = true, program, 0
		n.Box.Input = replyArea{}
		n.Box.Input.ready()
		text := dr.Text
		if t := strings.TrimRight(text, " "); t != "" && !strings.HasSuffix(t, "\n") {
			text = t + " " // what is typed next starts a new word, never glued to the last one
		}
		n.Box.Input.SetValue(text)
		m.notesSay("The note you were writing is back in the box; type on after it")
		return
	}
	if note := m.noteAt(n.Cursor); note != nil && n.Anchor < 0 {
		n.Box = noteBox{Open: true, Edit: note.ID, Owner: owner, Path: note.Path, Mode: note.Mode, Words: note.Words, Lines: note.Lines, Program: program}
		n.Box.Input.ready()
		n.Box.Input.SetValue(note.Text)
		return
	}
	lo, hi := n.Cursor, n.Cursor
	if n.Anchor >= 0 {
		lo, hi = min(n.Anchor, n.Cursor), max(n.Anchor, n.Cursor)
	}
	var picked []notedLine
	for i := lo; i <= hi; i++ {
		l := lines[i]
		if !l.Kind.content() {
			continue
		}
		if m.noteAt(i) != nil {
			m.notesSay("A line of that range already has a note; Enter on it changes it")
			return
		}
		picked = append(picked, notedLine{Kind: l.Kind, Old: l.Old, New: l.New, Text: l.Text})
	}
	if len(picked) == 0 {
		return
	}
	words := m.diffWords(d.Mode, m.diffInfo())
	box := noteBox{Open: true, Owner: owner, Path: lines[lo].Path, Mode: d.Mode, Words: words, Lines: picked, Program: program}
	if size, fits := notesSize(composeNotes(m.notesWith(box, "…"), program), program); !fits {
		m.notesSay("The notes already make one message as long as it can be (" + groupDigits(size) + " characters): send them first (Ctrl+S)")
		return
	}
	n.Box = box
	n.Box.Input.ready()
}

// diffInfo is the branch of the agent whose diff is shown.
func (m *State) diffInfo() tree.BranchInfo {
	_, info := m.diffNodeFor(m.agents.Diff.Key)
	return info
}

// notesWith is the notes of the box's agent with the box's note as text: in
// place of the note it changes, or added.
func (m *State) notesWith(box noteBox, text string) []*diffNote {
	var out []*diffNote
	if a := m.notesOf(box.Owner, false); a != nil {
		for _, note := range a.Notes {
			if note.ID != box.Edit {
				out = append(out, note)
			}
		}
	}
	note := &diffNote{ID: box.Edit, Path: box.Path, Mode: box.Mode, Words: box.Words, Lines: box.Lines, Text: text}
	if box.Edit != 0 {
		if old := m.noteByID(box.Owner, box.Edit); old != nil {
			note.Changed = old.Changed
		}
	}
	return append(out, note)
}

// noteByID is the note with this id among owner's, nil when it is gone.
func (m *State) noteByID(owner string, id int) *diffNote {
	if a := m.notesOf(owner, false); a != nil {
		for _, note := range a.Notes {
			if note.ID == id {
				return note
			}
		}
	}
	return nil
}

// closeNoteBox puts the note box away.
func (m *State) closeNoteBox() {
	b := &m.agents.Notes.Box
	if b.Open {
		b.Input.ready().Blur()
	}
	*b = noteBox{}
}

// noteBoxKey takes a key while the note box is open: Enter keeps the note,
// Esc leaves it as it was, Ctrl+X drops the note being changed, Ctrl+J or
// Alt+Enter starts a new line; every other key edits.
func (m *State) noteBoxKey(msg tea.KeyMsg) tea.Cmd {
	n := &m.agents.Notes
	b := &n.Box
	switch msg.String() {
	case "esc":
		typed := strings.TrimSpace(b.Input.Value()) != ""
		edit := b.Edit != 0
		m.closeNoteBox()
		switch {
		case edit:
			m.notesSay("The note is unchanged")
		case typed:
			m.notesSay("No note kept")
		}
		return nil
	case "ctrl+s":
		m.notesSay("Enter keeps the note first (Esc drops it); then Ctrl+S sends the notes")
		return nil
	case "ctrl+x":
		if b.Edit == 0 {
			m.notesSay("Ctrl+X drops a note being changed; Esc drops this new one")
			return nil
		}
		m.dropNote(b.Owner, b.Edit)
		m.closeNoteBox()
		return nil
	case "enter":
		text := strings.TrimSpace(b.Input.Value())
		if text == "" {
			if b.Edit != 0 {
				m.dropNote(b.Owner, b.Edit)
			} else {
				m.notesSay("No note kept: the box was empty")
			}
			m.closeNoteBox()
			return nil
		}
		if size, fits := notesSize(composeNotes(m.notesWith(*b, text), b.Program), b.Program); !fits {
			m.notesSay("That note would make the message longer than " + groupDigits(noteLimit(b.Program)) +
				" characters (" + groupDigits(size) + " now); shorten it, or send the notes first (Ctrl+S)")
			return nil // the box stays open
		}
		m.keepNote(*b, text)
		m.closeNoteBox()
		n.Anchor = -1
		return nil
	}
	if msg.Type == tea.KeyRunes {
		msg.Runes = cleanBoxInput(msg.Runes)
		if len(msg.Runes) == 0 {
			return nil
		}
	}
	return m.updateNoteArea(msg)
}

// UpdateNoteInput gives the note box the messages that are not keys (a
// paste, Shift+Enter sent as a key of its own), as UpdateReplyInput does for
// the reply box.
func (m *State) UpdateNoteInput(msg tea.Msg) tea.Cmd {
	if !m.NoteBoxOpen() {
		return nil
	}
	if ui.IsShiftEnter(msg) {
		return m.noteBoxKey(tea.KeyMsg{Type: tea.KeyCtrlJ})
	}
	return m.updateNoteArea(msg)
}

// updateNoteArea gives msg to the box's editor, at the width it was drawn at.
func (m *State) updateNoteArea(msg tea.Msg) tea.Cmd {
	b := &m.agents.Notes.Box
	in := b.Input.ready()
	w := b.Width
	if w <= 0 {
		w = replyWidth
	}
	in.SetWidth(ui.ReplyAreaWidth(w))
	var cmd tea.Cmd
	*in, cmd = in.Update(msg)
	return cmd
}

// keepNote saves the box's note with text.
func (m *State) keepNote(b noteBox, text string) {
	n := &m.agents.Notes
	a := m.notesOf(b.Owner, true)
	if a == nil {
		return
	}
	where := b.Path + " " + noteWhere(b.Lines)
	if note := m.noteByID(b.Owner, b.Edit); note != nil {
		note.Text = text
		m.notesSay("Note changed on " + common.CleanLine(where, 80))
		return
	}
	n.nextID++
	a.Notes = append(a.Notes, &diffNote{ID: n.nextID, Path: b.Path, Mode: b.Mode, Words: b.Words, Lines: b.Lines, Text: text})
	m.notesSay("Note kept on " + common.CleanLine(where, 80) + " (" + notesCount(len(a.Notes)) + "; Ctrl+S sends them)")
}

// dropNote removes a note.
func (m *State) dropNote(owner string, id int) {
	a := m.notesOf(owner, false)
	if a == nil {
		return
	}
	for i, note := range a.Notes {
		if note.ID == id {
			a.Notes = append(a.Notes[:i], a.Notes[i+1:]...)
			m.notesSay("Note dropped (" + notesCount(len(a.Notes)) + " left)")
			break
		}
	}
	if len(a.Notes) == 0 {
		delete(m.agents.Notes.All, owner)
	}
}

// notesCount is "1 note" or "N notes".
func notesCount(n int) string {
	if n == 1 {
		return "1 note"
	}
	return strconv.Itoa(n) + " notes"
}

// ---- drawing ----

// notesDraw adds the notes to the diff pane: the gutter's marks (and the line
// cursor, the range and the numbers while the diff has the keys), the box,
// the footer and the keys line.
func (m *State) notesDraw(p *ui.DiffPane) {
	n := &m.agents.Notes
	p.Cursor, p.SelFrom, p.SelTo = -1, -1, -1
	if p.Note != "" {
		if n.Focus { // the diff has the keys and takes no note yet
			p.Note += " The diff has the keys: they are ignored until it shows. Esc or Tab gives them back to the list."
			p.Keys = "Esc or Tab: back to the list"
		}
		return
	}
	on := m.notesOn()
	a := m.shownNotes()
	lines := m.diffLines()
	if on || (a != nil && len(a.Notes) > 0) {
		p.Gutter = make([]ui.DiffGutter, len(lines))
		for i, l := range lines {
			if note := m.noteAt(i); note != nil {
				p.Gutter[i].Mark = "•"
				if note.Changed {
					p.Gutter[i].Mark = "!"
				}
			}
			if on {
				switch l.Kind {
				case lineCtx, lineAdd:
					p.Gutter[i].Num = strconv.Itoa(l.New)
				case lineDel:
					p.Gutter[i].Num = strconv.Itoa(l.Old)
				case lineOther, lineHunk:
				}
			}
		}
	}
	count := 0
	changed, away := 0, 0
	if a != nil {
		count = len(a.Notes)
		for _, note := range a.Notes {
			if note.Changed {
				changed++
			}
			seen := false
			for i := range lines {
				if m.noteAt(i) == note {
					seen = true
					break
				}
			}
			if !seen {
				away++
			}
		}
	}
	summary := ""
	if count > 0 {
		summary = notesCount(count)
		var more []string
		if changed > 0 {
			more = append(more, strconv.Itoa(changed)+" changed")
		}
		if away > 0 {
			more = append(more, strconv.Itoa(away)+" not in this view")
		}
		if len(more) > 0 {
			summary += " (" + strings.Join(more, ", ") + ")"
		}
	}
	if !on && n.Focus { // the diff has the keys and takes no note here
		p.Keys = "Esc or Tab: back to the list"
		p.Footer = m.notesWaitWhy()
		return
	}
	if !on {
		p.Keys = "Tab: notes   D: next view   Shift+Up/Down or wheel: scroll"
		if summary != "" {
			p.Footer = summary + " · Tab: notes"
		}
		return
	}
	p.Keys = "Tab or Esc: back to the list   D: the other view"
	p.Cursor, p.Follow = n.Cursor, n.Follow
	n.Follow = false
	if n.Anchor >= 0 {
		p.SelFrom, p.SelTo = n.Anchor, n.Cursor
	}
	p.Footer = notesKeyHelp
	if summary != "" {
		p.Footer = summary + " · " + notesKeyHelp
	}
	if n.askDrop {
		p.Footer = dropQuestion(count)
	}
	if n.Box.Open {
		p.Box = m.noteBoxLines(p.Width)
	}
}

// noteBoxLines draws the note box at width columns: what it is about and its
// keys, then the editor's rows (as the reply box draws them), then, from 80%
// of the limit, how long the whole message would be.
func (m *State) noteBoxLines(width int) []string {
	b := &m.agents.Notes.Box
	b.Width = max(1, width)
	where := common.CleanLine(b.Path, max(8, b.Width/2)) + " " + noteWhere(b.Lines)
	head := "Note on " + where + " (Enter keeps it, Esc cancels):"
	more := "Ctrl+J or Alt+Enter: new line"
	if b.Edit != 0 {
		head = "Note on " + where + " (Enter keeps it, Esc leaves it):"
		more = "Ctrl+X drops it   " + more
	}
	if k := programs.ByProgram(b.Program); k.Program != "" && !keepsLines(b.Program) {
		more += " (" + k.Name + " gets one line)"
	}
	lines := []string{head, more}
	in := b.Input.ready()
	li := in.LineInfo()
	rows, top, _ := ui.RenderReplyBox(ui.ReplyBox{Text: in.Value(), Row: in.Line(), Col: li.StartColumn + li.ColumnOffset, Top: b.Top}, b.Width)
	b.Top = top
	lines = append(lines, rows...)
	limit := noteLimit(b.Program)
	if size, _ := notesSize(composeNotes(m.notesWith(*b, in.Value()), b.Program), b.Program); size*5 >= limit*4 {
		lines = append(lines, "message: "+groupDigits(size)+" of "+groupDigits(limit)+" characters")
	}
	return lines
}
