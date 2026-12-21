package agentsview

import (
	"context"
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is Ctrl+S in the diff: all of an agent's notes go to it as one
// message (diff_notes_msg.go), through the same path as a reply.
//
// The idea in plain words: Arbor does what r and Enter would do with that
// text. It looks at the agent's screen first; an agent at rest at its input
// line gets the message at once (answer.go sendResolved, with every check a
// reply gets), a working one gets it held and sent when it rests (held.go
// saveHeld, with every check a held message gets). Before that it reads the
// diff again, so a note whose code changed meanwhile is marked in what is
// sent. The notes are dropped only once the message was sent or held; on any
// refusal they stay.
//
// An agent shown beside Arbor is put back first (the step Esc and the pages
// take), so it is never typed into while it sits beside Arbor; when that
// fails, nothing is sent and the notice says how to put it back.

// notesSending is a send of notes under way.
type notesSending struct {
	Owner   string
	IDs     map[int]bool // the notes being sent
	Who     answerTarget
	Project string // the agent's project, for a held message
	Conv    string // its conversation, for a held message
	Mode    diffMode
	// PutBack says the agent was put back from beside Arbor for this send,
	// so a refusal says it too (the agent left the owner's side for it).
	PutBack string
	// Text is what was sent or held; Held: it went to held.go (HeldKey is
	// its key there); Typing: a reply's typing is under way (answer.go).
	Text    string
	Held    bool
	HeldKey string
	Typing  bool
}

// notesReadMsg is the look before a send: the diff read again, and the
// agent's screen.
type notesReadMsg struct {
	Diff   *DiffMsg // nil when it could not be read again
	Screen tmuxdesk.NotReady
	Why    string
	Err    error
}

// notesKept ends a notice that refuses a send.
const notesKept = ". Your notes are kept"

// sendNotes is Ctrl+S.
func (m *State) sendNotes() tea.Cmd {
	n := &m.agents.Notes
	d := &m.agents.Diff
	owner := d.Owner
	a := m.notesOf(owner, false)
	if a == nil || len(a.Notes) == 0 {
		m.notesSay("No notes to send yet: Enter on a line writes one")
		return nil
	}
	if n.sending != nil {
		m.notesSay("Still sending the notes" + notesKept)
		return nil
	}
	if why := m.replyUnderWay(); why != "" {
		m.notesSay(why + notesKept)
		return nil
	}
	if folder := m.notesTwin(owner); folder != "" { // two agents Arbor did not start, told apart by nothing it knows
		m.notesSay("Nothing sent: two agents work in " + common.CleanLine(folder, 60) +
			" and Arbor can't tell which one these notes are for" + notesKept)
		return nil
	}
	row, ok := m.CursorRow()
	if !ok {
		m.notesSay("Select the agent first" + notesKept)
		return nil
	}
	t, why := m.answerTargetFor(row)
	if why != "" {
		m.notesSay(why + notesKept)
		return nil
	}
	name := common.CleanLine(t.shownName(), common.MaxTitleRunes)
	if _, _, held := m.heldFor(row.ProjectID, t.Name); held {
		m.notesSay(name + " already has a held message; r on " + name + " to see it" + notesKept)
		return nil
	}
	text := composeNotes(a.Notes, t.Program)
	if size, fits := notesSize(text, t.Program); !fits {
		m.notesSay("The notes are longer than one message to " + name + " can be (" + groupDigits(size) + " of " +
			groupDigits(noteLimit(t.Program)) + " characters): shorten or drop one (Enter on it)")
		return nil
	}
	if a.MaybeSent && !n.armMaybe {
		n.armMaybe = true
		m.notesSay("These notes may already be in " + name + "'s input box: look at " + name + " first. Ctrl+S again sends them anyway")
		return nil
	}
	if fig, ok := m.agents.Tokens[row.Key]; !n.armCold && ok && fig.Tokens > 0 && fig.Cold(m.QuietNow(time.Time{})) {
		n.armCold = true
		m.notesSay("Its cache is cold, so these notes re-read about " + tokens.Count(fig.Tokens) + " tokens; fold or start fresh instead? Ctrl+S sends anyway")
		return nil
	}
	n.armMaybe, n.armCold = false, false
	putBack := ""
	if m.shownBeside(t.Pane.PaneID) {
		// The send never types into an agent beside Arbor: put it back
		// first, as Esc and the pages do, then send as to any other agent.
		m.hideShown("")
		if m.shownBeside(t.Pane.PaneID) {
			m.notesSay("Nothing sent: " + name + " is open beside Arbor and could not be put back (" +
				common.CleanLine(m.host.Notice(), 100) + "); Esc on the list puts it back" + notesKept)
			return nil
		}
		putBack = "Put " + name + " back where it came from, so the notes go to it. "
	}
	ids := map[int]bool{}
	for _, note := range a.Notes {
		ids[note.ID] = true
	}
	conv := ""
	if row.Session != nil {
		conv = row.Session.SessionID
	}
	n.sending = &notesSending{Owner: owner, IDs: ids, Who: t, Project: row.ProjectID, Conv: conv, Mode: d.Mode, PutBack: putBack}
	m.notesSay(putBack + "Sending " + notesCount(len(a.Notes)) + " to " + name + "...")
	read, err := m.diffReader(d.Mode, m.diffInfo())
	desk, parent := m.desk, m.agentsCtx()
	return func() tea.Msg {
		var out notesReadMsg
		if err == nil {
			ctx, cancel := context.WithTimeout(parent, diffTimeout)
			got := read(ctx)
			cancel()
			if got.Err == nil {
				out.Diff = &got
			}
		}
		screen, err := desk.CapturePaneByID(parent, t.Pane.PaneID, 60)
		if err != nil {
			out.Err = err
			return out
		}
		out.Screen, out.Why = tmuxdesk.ReplyReadiness(screen, t.Program)
		return out
	}
}

// replyUnderWay says why the notes can't go now because a reply or a key is
// being typed (answer.go sends one at a time), "" when none is.
func (m *State) replyUnderWay() string {
	a := &m.agents.Answer
	if !a.Busy {
		return ""
	}
	if a.Sending != nil {
		return "A reply to " + common.CleanLine(a.Sending.Who.shownName(), common.MaxTitleRunes) + " is still being sent; Ctrl+S again once it is"
	}
	return "A key or a reply is still being typed into an agent; Ctrl+S again in a moment"
}

// handleNotesRead is the look before a send: it marks the notes whose code
// changed, then sends the message at once, holds it, or says why not.
func (m *State) handleNotesRead(msg notesReadMsg) tea.Cmd {
	n := &m.agents.Notes
	s := n.sending
	if s == nil {
		return nil
	}
	d := &m.agents.Diff
	if msg.Diff != nil && d.Owner == s.Owner && d.Mode == s.Mode && !d.Loading && d.Err == "" {
		d.Files, d.FilesCut = msg.Diff.Files, msg.Diff.FilesCut
		if msg.Diff.Result != nil {
			m.notesNewText(msg.Diff.Result.Text, msg.Diff.Result.Truncated)
		}
	}
	name := common.CleanLine(s.Who.shownName(), common.MaxTitleRunes)
	refuse := func(why string) tea.Cmd {
		n.sending = nil
		m.notesSay(s.PutBack + why + notesKept)
		return nil
	}
	if msg.Err != nil {
		return refuse(answerFailure("read the screen", msg.Err))
	}
	var notes []*diffNote
	if a := m.notesOf(s.Owner, false); a != nil {
		for _, note := range a.Notes {
			if s.IDs[note.ID] {
				notes = append(notes, note)
			}
		}
	}
	if len(notes) == 0 {
		n.sending = nil
		m.notesSay("The notes were dropped meanwhile; nothing sent")
		return nil
	}
	s.Text = composeNotes(notes, s.Who.Program)
	if size, fits := notesSize(s.Text, s.Who.Program); !fits {
		return refuse("With the changed code marked, the notes are longer than one message to " + name + " can be (" + groupDigits(size) + " characters): shorten or drop one")
	}
	if !m.boxAgentUnderCursor(s.Who, "") {
		return refuse("The cursor moved; Ctrl+S again on " + name + "'s diff")
	}
	resolve := func() (answerTarget, string) {
		if row, ok := m.CursorRow(); ok {
			return m.answerTargetFor(row)
		}
		return answerTarget{}, "Select an agent first"
	}
	if now, why := resolve(); why != "" {
		return refuse(why)
	} else if !now.Pane.SameAgent(s.Who.Pane) {
		return refuse("The agent changed; Ctrl+S again on " + name + "'s diff")
	}
	if why := m.replyUnderWay(); why != "" {
		// A reply typed while the notes were being read: they never go
		// over it, and its text is never taken for theirs.
		return refuse(why)
	}
	if msg.Screen == tmuxdesk.Ready || msg.Screen == tmuxdesk.NotReadyWorking {
		// Checked again after the look, which can take seconds: another
		// window may have held a message for the agent meanwhile, and the
		// notes never go beside it.
		if _, _, held := m.heldFor(s.Project, s.Who.Name); held {
			return refuse(name + " already has a held message; r on " + name + " to see it")
		}
	}
	switch {
	case msg.Screen == tmuxdesk.Ready:
		cmd := m.sendResolved(s.Who, resolve, s.Text, true)
		if cmd == nil { // refused before anything was typed; sendResolved said why
			return refuse(m.host.Notice())
		}
		s.Typing = true
		return cmd
	case msg.Screen == tmuxdesk.NotReadyWorking:
		e := workspace.HeldMessage{
			ID: workspace.NewHeldID(), State: workspace.HeldWaiting,
			Project: s.Project, Agent: s.Who.Name, Shown: s.Who.Shown, Program: s.Who.Program,
			Pane: s.Who.Pane.PaneID, PID: s.Who.Pane.PID, Conversation: s.Conv,
			Text: s.Text, At: m.now().UTC(),
		}
		s.Held, s.HeldKey = true, workspace.HeldKey(s.Project, s.Who.Name)
		cmd := m.saveHeld(e, false, "", s.Who)
		if cmd == nil { // no home: saveHeld said why
			return refuse(m.host.Notice())
		}
		return cmd
	}
	return refuse(msg.Why)
}

// notesAfterReply runs after the answer code took a reply's result: when it
// was the notes' send, the notes go (sent), or stay with the reason. A paste
// that may have reached the agent's box marks them, so the next Ctrl+S asks
// first.
func (m *State) notesAfterReply(msg tea.Msg) {
	n := &m.agents.Notes
	s := n.sending
	done, ok := msg.(ReplyDoneMsg)
	if !ok || s == nil || !s.Typing || done.Name != s.Who.Name {
		return
	}
	n.sending = nil
	name := common.CleanLine(firstText(done.Shown, done.Name), common.MaxTitleRunes)
	switch {
	case done.Err == nil:
		count := m.dropSent(s)
		if n.Focus && n.FocusOwner == s.Owner && !n.Box.Open && !n.askDrop {
			m.leaveNotes()
			m.notesSay("Sent " + notesCount(count) + " to " + name + "; back on the list (Tab: the diff's lines)")
			break
		}
		m.notesSay("Sent " + notesCount(count) + " to " + name)
	case errors.Is(done.Err, tmuxdesk.ErrLeftInBox), errors.Is(done.Err, tmuxdesk.ErrPasteTried):
		if a := m.notesOf(s.Owner, false); a != nil {
			a.MaybeSent = true
		}
		m.notesSay(s.PutBack + m.host.Notice() + notesKept + "; Ctrl+S asks before sending them again")
	default:
		m.notesSay(s.PutBack + m.host.Notice() + notesKept)
	}
}

// notesHeldResult takes the result of holding the notes (held.go saveHeld)
// before held.go would: the bool is false for any other held message. Held,
// the notes go and held.go says so as for any hold. Not held (another window
// held a message for the agent meanwhile, the file could not be written),
// the notes are the copy that is kept: no box is opened on their text and
// nothing is kept for r, so they can never go twice.
func (m *State) notesHeldResult(msg heldMsg) (tea.Cmd, bool) {
	n := &m.agents.Notes
	s := n.sending
	if s == nil || !s.Held || msg.kind != heldSaved || msg.key != s.HeldKey || msg.text != s.Text {
		return nil, false
	}
	n.sending = nil
	name := common.CleanLine(s.Who.shownName(), common.MaxTitleRunes)
	if msg.err == nil && !msg.clash && !msg.gone {
		cmd := m.handleHeld(msg)
		count := m.dropSent(s)
		they := "they are"
		if count == 1 {
			they = "it is"
		}
		line := s.PutBack + "Held " + notesCount(count) + " for " + name + ": " + they + " sent when " + name + " is at rest"
		if n.Focus && n.FocusOwner == s.Owner && !n.Box.Open && !n.askDrop {
			line += " · keys still in the diff (Tab: back to the list)"
		}
		m.notesSay(line)
		return cmd, true
	}
	note := "The notes were not held"
	switch {
	case msg.clash:
		note = name + " already has a held message (another window held it meanwhile); r on " + name + " to see it"
	case msg.err != nil:
		note = "Could not hold the notes: " + common.CleanLine(msg.err.Error(), 100)
	}
	m.notesSay(s.PutBack + note + notesKept)
	if msg.pruned > 0 {
		m.logAnswer(msg.agent, common.Plural(msg.pruned, "old held message")+" dropped")
	}
	return m.heldTick(), true
}

// dropSent removes the notes a send took (notes written meanwhile stay) and
// says how many went.
func (m *State) dropSent(s *notesSending) int {
	a := m.notesOf(s.Owner, false)
	if a == nil {
		return 0
	}
	count := 0
	kept := a.Notes[:0]
	for _, note := range a.Notes {
		if s.IDs[note.ID] {
			count++
			continue
		}
		kept = append(kept, note)
	}
	a.Notes, a.MaybeSent = kept, false
	if len(a.Notes) == 0 {
		delete(m.agents.Notes.All, s.Owner)
	}
	return count
}
