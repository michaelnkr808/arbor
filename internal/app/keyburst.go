package app

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// Keys that reach Arbor in one burst (a paste without bracketed paste, a
// laggy ssh link, tmux send-keys with several keys) come from Bubble Tea as
// ONE key message holding several runes: "jj" then Enter arrives as the key
// "jj" and the key Enter, and no handler knows a key "jj". keyBurst and
// updateBurst make such a burst behave as the same keys pressed one by one:
// each rune is its own key, and the screen is drawn between them as Bubble
// Tea draws it between two presses, so a panel an earlier key of the burst
// opened counts as the user's own for the keys after it (oneRecordSeen,
// onescreen_panel.go), and one that came up by itself is held as always.
//
// What keeps a burst from doing harm:
//   - A bracketed paste (Paste set) is never split: it is text, and only a
//     text box takes it. Once a key of the burst opens a text box (the
//     palette, a name), the rest goes to it in one message, as text.
//   - A burst waits burstGap for the rest of the read it came in (spaces
//     split a paste of words into short messages), and then the whole read
//     is checked: it runs only when every key is safe (burstSafe): moving
//     keys (j k g G h l, the arrows), Enter and Esc, ":" or "/" and the text
//     typed into them, r and the reply typed behind it, A and the key that
//     answers. Any other key refuses the whole read, with a notice to type it
//     again one key at a time; keys within burstGap after a refusal are the
//     paste's tail and are refused too. The owner chose this over a longer
//     wait: a slow link or a busy machine can split one paste across reads
//     whatever the wait, and only a rule on the keys holds then. A key
//     pressed alone is never a burst and never checked.
//   - r opens the reply box only after a look at the agent's screen. What is
//     typed behind it (the rest of the read, and any text key until the look
//     ends) is the reply: it is kept and typed into the box when the box
//     opens, and never runs on the list. If the box does not open, it is
//     dropped and the bottom line says so. No key typed while the look runs
//     reaches the list (replyWaitTakes). A safe read whose r, ":" or A opens
//     nothing here stops there: the rest is not run.
//   - An r refused at once (the agent is still starting, its row went, Arbor
//     can't tell its pane), or whose look opened no box, leaves what is typed
//     behind it the reply the owner meant: the "r did nothing" state ignores
//     every key until Enter or Esc, however slowly they come, or ends by
//     itself after 3 s when nothing at all was typed (replyHeldState has the
//     six rules). A y/n question a key of a burst opens never
//     takes its answer from that burst: burstSafe refuses any read with a
//     key that acts (d, w, y ...).
//
// The states, all in this window's memory and never saved:
//
//	idle ──burst, no text box──▶ group (keys held, each counted as it
//	  ▲                            arrives, so a check's answer landing
//	  │                            meanwhile came up by itself)
//	  │                              │ burstGap
//	  │            ┌─────────────────┴──────────────┐
//	  │        every key safe                 a key not safe
//	  │        run one by one                 refused ─▶ refusing (keys
//	  │            │                          within burstGap refused
//	  │            │ r starts its look        too) ─▶ idle
//	  │            ▼
//	  └──look ends── replyWait (text kept, Backspace edits, Esc cancels,
//	                 other keys not taken; nothing reaches the list)
//
// Ctrl+C goes through every state: it quits from anywhere.

func (m *Model) notePasted(k tea.KeyMsg) {
	now := m.oneNow()
	m.gate.quiet = m.gate.lastKey.IsZero() || now.Sub(m.gate.lastKey) >= burstGap
	m.gate.lastKey = now
	m.keyPasted = k.Paste || keyBurst(k) || now.Before(m.pasteUntil)
	if m.keyPasted {
		m.pasteUntil = now.Add(burstGap)
	}
}

// keyBurst reports whether msg is several typed runes in one message.
func keyBurst(msg tea.KeyMsg) bool {
	return msg.Type == tea.KeyRunes && !msg.Paste && len(msg.Runes) > 1
}

// burstGap is how long Arbor waits after a burst for the rest of the read it
// came in. An unbracketed paste of words comes as several messages ("please",
// a space, "update", ...), each one short; they arrive together, well within
// this, while typed keys are many times further apart.
const burstGap = common.BurstGap

// burstGroupState is the read a burst came in, while it is counted.
type burstGroupState struct {
	on   bool
	seq  int
	keys []tea.KeyMsg
	// refuseUntil: a refused read's tail (a long paste can come in several
	// reads) is refused too, as long as each piece follows the last within
	// burstGap.
	refuseUntil time.Time
	leftBy      string
	// lone: the group holds one letter typed alone (loneHeld), waiting to
	// see whether a space and more text come right behind it in the same
	// read. Then it is the first word of a paste and the read is checked
	// whole; else the letter runs as the key it is.
	lone  bool
	quiet bool
}

// loneHeld reports whether a single key is a letter that would do more than
// move on the list (burstStep says it is not safe in a burst), so it is held
// for burstGap: Bubble Tea splits a paste at its spaces, and a paste that
// starts with a one-letter word ("u please merge") would otherwise run that
// letter at once, before the rest of the read shows it was a paste (the
// known gap). Only the real program holds (letterHold, set by Init):
// the tests that drive Update one key at a time see each key at once.
func lineOpener(k tea.KeyMsg) bool {
	return k.Type == tea.KeyRunes && !k.Alt && len(k.Runes) == 1 && (k.Runes[0] == ':' || k.Runes[0] == '/')
}

func cancelKey(k tea.KeyMsg) bool {
	return (k.Type == tea.KeyEsc || k.Type == tea.KeyTab) && !k.Alt
}

func (m *Model) loneHeld(k tea.KeyMsg) bool {
	if m.letterHold && k.Type == tea.KeyEnter && !k.Alt && !k.Paste {
		return true
	}
	if !m.letterHold || k.Type != tea.KeyRunes || k.Paste || k.Alt || len(k.Runes) != 1 || !unicode.IsLetter(k.Runes[0]) {
		return false
	}
	return burstStep(burstMoving, k) == burstUnsafe
}

// burstTailNote is added to the refusal when keys of the paste's tail are
// refused too.
const burstTailNote = ". The keys that came right after them were not taken either"

// burstFlushMsg ends the wait for the rest of a burst's read.
type burstFlushMsg struct{ seq int }

// burstRefusedNote is what Arbor says when it refuses a read too long to be
// keys.
func burstRefusedNote(n int) string {
	return strconv.Itoa(n) + " keys arrived at once and none was taken: type them again one key at a time (a paste goes only into a text box; for a reply, press r first)"
}

const pasteDroppedNote = "The pasted text was not taken: nothing open here takes text"

const pasteQuestionNote = "A paste does not answer a question: press y or n yourself"

func burstQuestionNote(n int) string {
	return strconv.Itoa(n) + " keys arrived at once and none was taken: a paste does not answer a question, press y or n yourself"
}

type questionAsker interface{ QuestionOpen() bool }

func (m *Model) questionAskers() []questionAsker {
	out := []questionAsker{&m.one, &m.tv, &m.agents, m.review, &m.closing, &m.line, m.switcher, quitQuestion(m.quitAsk), projectAsker{&m.agents}, &m.remote}
	if m.keys != nil && m.keys.State != nil && m.settingsPageShowing() {
		out = append(out, m.keys)
	}
	return out
}

type answerGateState struct {
	lastKey time.Time
	quiet   bool
	open    string
	byKey   bool
	drawn   bool
	shownAt time.Time

	closed      bool
	closedDrawn bool
	closedAt    time.Time
}

const answerAloneNote = "That key was not taken: it came too close behind another key, and while a question is open each key must come alone. Press it again by itself"

func (m *Model) gateID() string {
	var b strings.Builder
	for i, a := range m.questionAskers() {
		if a.QuestionOpen() {
			b.WriteString(strconv.Itoa(i) + ",")
		}
	}
	if b.Len() > 0 {
		b.WriteString(m.one.overlay.name())
	}
	if m.inboxAnswersOnRow() {
		if it, ok := m.inbox.Selected(m.inboxItems()); ok {
			b.WriteString("|inbox:" + it.ID)
		}
	}
	if m.updateAsks() {
		u := &m.home.update
		b.WriteString("|update:" + u.found.Version + "|" + u.ready)
		if u.asks {
			b.WriteString("|" + u.why)
		}
	}
	return b.String()
}

func (m *Model) gateTrack(byKey bool) {
	id := m.gateID()
	if id != m.gate.open {
		m.gate.open, m.gate.byKey, m.gate.drawn, m.gate.shownAt = id, byKey, false, time.Time{}
	}
}

func (m *Model) answerCloseHolds(k tea.KeyMsg) bool {
	g := &m.gate
	if !g.closed {
		return false
	}
	if m.agents.AnswerModeOn() || g.closedDrawn && m.oneNow().Sub(g.closedAt) >= common.AnswerHold {
		g.closed = false
		return false
	}
	switch k.String() {
	case "y", "n", "enter":
	default:
		if !isDigitKey(k) {
			return false
		}
	}
	m.notice = oneHoldNotice
	return true
}

func (m *Model) gateDrawn() {
	if m.gate.closed && !m.gate.closedDrawn {
		m.gate.closedDrawn, m.gate.closedAt = true, m.oneNow()
	}
	if m.gate.open != "" && !m.gate.drawn {
		m.gate.drawn, m.gate.shownAt = true, m.oneNow()
	}
}

func editsText(k tea.KeyMsg) bool {
	return slices.Contains([]tea.KeyType{tea.KeyRunes, tea.KeySpace, tea.KeyBackspace, tea.KeyDelete, tea.KeyLeft, tea.KeyRight, tea.KeyEsc}, k.Type)
}

func (m *Model) answerRefused(k tea.KeyMsg) bool {
	if !m.letterHold || k.String() == "ctrl+c" || k.Paste || m.requestTyping() && editsText(k) {
		return false
	}
	switch {
	case !m.gate.quiet:
		m.notice = answerAloneNote
		return true
	case m.gate.byKey || k.String() == "esc":
		return false
	case m.gate.open == "" || m.gate.open != m.gateID() || !m.gate.drawn || m.oneNow().Sub(m.gate.shownAt) < common.AnswerHold:
		m.notice = oneHoldNotice
		return true
	}
	return false
}

func (m *Model) inboxAnswersOnRow() bool {
	return m.inbox.Open && !m.requestTyping() && requestUnderCursor(&m.inbox, m.inboxItems())
}

func requestUnderCursor(in *inboxview.State, items []inboxview.Item) bool {
	it, ok := in.Selected(items)
	return ok && it.Kind == inboxview.KindRequest
}

func (m *Model) questionOpen() bool {
	for _, a := range m.questionAskers() {
		if a.QuestionOpen() {
			return true
		}
	}
	return false
}

func (m *Model) pasteNotTaken(k tea.KeyMsg) bool {
	if !k.Paste || m.takesText() && m.line.ask == nil {
		return false
	}
	m.notice = pasteDroppedNote
	if m.questionOpen() || m.inboxAnswersOnRow() {
		m.notice = pasteQuestionNote
	}
	return true
}

const openCodeStartTooClose = " was not taken: it came right behind the text, and an OpenCode start takes it only by itself. Press it again"

// burstGroupTakes holds a burst (several runes in one message, with no text
// box open), and every key that follows it before burstGap ends, so the
// whole read is counted before any of it runs (burstFlush).
func (m *Model) burstGroupTakes(k tea.KeyMsg) (bool, tea.Cmd) {
	g := &m.burstGroup
	switch now := time.Now(); {
	case k.String() == "ctrl+c": // quits from anywhere
		return false, nil
	case now.Before(g.refuseUntil):
		g.refuseUntil = now.Add(burstGap)
		if g.leftBy != "" {
			m.notice = searchLeftNote(g.leftBy)
		} else if !strings.Contains(m.notice, burstTailNote) {
			m.notice += burstTailNote
		}
		return true, nil
	case g.on && g.lone && k.Type != tea.KeySpace && (g.keys[0].Type == tea.KeyRunes || m.questionOpen() || m.inboxAnswersOnRow() || m.agents.OpenCodeStartInView()):
		held := g.keys[0]
		asked := m.questionOpen() || m.inboxAnswersOnRow()
		afterAnswer := held.Type == tea.KeyRunes && lineOpener(k)
		if m.agents.OpenCodeStartInView() {
			m.burstGroup = burstGroupState{seq: g.seq, refuseUntil: now.Add(burstGap)}
			m.notice = "2 keys arrived at once and none was taken: an OpenCode start takes its keys one at a time"
			return true, nil
		}
		if asked && !afterAnswer {
			m.burstGroup = burstGroupState{seq: g.seq, refuseUntil: now.Add(burstGap)}
			m.notice = burstQuestionNote(2)
			return true, nil
		}
		quiet := g.quiet
		m.burstGroup = burstGroupState{seq: g.seq}
		m.gate.quiet = quiet
		_, first := m.updateKey(held)
		m.gate.quiet = false
		if !asked && m.questionOpen() && !afterAnswer && !cancelKey(k) {
			m.burstGroup.refuseUntil = now.Add(burstGap)
			m.notice = "The keys after " + held.String() + " were not taken: it opened a question, and keys that arrive with it never answer one. Press y or n yourself"
			return true, first
		}
		if !m.questionOpen() {
			if taken, cmd := m.burstGroupTakes(k); taken {
				return true, tea.Batch(first, cmd)
			}
		}
		_, next := m.updateKey(k)
		if k.Type == tea.KeyRunes && m.line.open() {
			m.line.pasted = true
		}
		return true, tea.Batch(first, next)
	case g.on:
		g.lone = false // a space right behind a lone letter: a paste, counted whole
		g.keys = append(g.keys, k)
		m.oneKeyArrived() // a check's answer that lands while the read is held came up by itself
		return true, nil
	case m.letterHold && !k.Paste && m.agents.OpenCodeStartInView() && m.takesText() && k.Type != tea.KeyEsc && editsText(k):
		return false, nil
	case m.letterHold && !k.Paste && !m.gate.quiet && m.agents.OpenCodeStartInView() && m.takesText() && (k.Type == tea.KeyEnter || k.Type == tea.KeyCtrlF):
		m.notice = k.String() + openCodeStartTooClose
		return true, nil
	case m.letterHold && !k.Paste && (m.questionOpen() && !m.lineOverQuestion() && !m.requestTyping() || m.agents.OpenCodeStartInView() || m.inboxAnswersOnRow() && (k.Type != tea.KeyRunes || k.String() == "y" || k.String() == "n")):
	case m.replyWait.on || m.takesText() || m.agents.NotesTakeKeys():
		// A diff that has the keys takes each one as it comes: its own keys
		// or ignored, never the list's (agentsview/diff_notes.go).
		return false, nil
	case !keyBurst(k) && !m.loneHeld(k):
		return false, nil
	}
	m.oneKeyArrived()
	g.on, g.keys, g.lone, g.quiet = true, []tea.KeyMsg{k}, !keyBurst(k), m.gate.quiet
	g.seq++
	seq := g.seq
	return true, tea.Tick(burstGap, func(time.Time) tea.Msg { return burstFlushMsg{seq: seq} })
}

const pasteEscNotice = "An Esc inside the paste: the rest of the paste after it was not taken"

type pasteEscState struct {
	last, until time.Time
	drawn       time.Time
	behind      bool
}

func (m *Model) pasteEscDrawn() {
	if p := &m.pasteEsc; p.drawn.Before(p.last) {
		p.drawn = time.Now()
	}
}

func pasteEscKey(k tea.KeyMsg) bool {
	return k.Type == tea.KeyEsc || k.Alt && (k.Type == tea.KeyRunes || k.Type == tea.KeySpace)
}

func cutAtEsc(r []rune) ([]rune, bool) {
	for i := 0; i < len(r); i++ {
		if r[i] == 0x1b && (i+1 == len(r) || r[i+1] != '[' && r[i+1] != ']') {
			return r[:i], true
		}
	}
	return r, false
}

func (m *Model) pasteEscTakes(k tea.KeyMsg) bool {
	p := &m.pasteEsc
	now := time.Now()
	last, since := p.last, p.last
	if p.drawn.After(since) {
		since = p.drawn
	}
	p.last = now
	p.behind = !last.IsZero() && now.Sub(since) < burstGap
	switch {
	case k.String() == "ctrl+c":
		return false
	case now.Before(p.until):
		p.until = now.Add(burstGap)
		return true
	case !m.letterHold || !pasteEscKey(k) || last.IsZero() || now.Sub(since) >= burstGap || !m.takesText() && !m.replyWait.on:
		return false
	}
	if h := m.lineHeld; h.on {
		m.lineHeld = lineHeldState{seq: h.seq, said: h.said}
		m.line.tab.Clear()
	}
	p.until = now.Add(burstGap)
	m.notice = pasteEscNotice
	if m.line.open() {
		m.line.pasted = true
	}
	return true
}

type lineHeldState struct {
	on   bool
	seq  int
	key  tea.KeyMsg
	said int
}

type lineHeldFlushMsg struct{ seq int }

func (m *Model) lineHoldsKey(k tea.KeyMsg) bool {
	if !m.letterHold {
		return false
	}
	if m.line.open() {
		return m.line.ask == nil && m.lineKeyIsText(k)
	}
	return m.folderPromptOpen() && m.lineKeyIsText(k) && k.Type != tea.KeyBackspace && k.Type != tea.KeyCtrlH
}

func (m *Model) folderPromptOpen() bool {
	return m.switcherOpen() && m.switcher.mode == ui.SwitchAdd
}

func (m *Model) lineKeyIsText(k tea.KeyMsg) bool {
	if k.Type == tea.KeyEnter || k.Type == tea.KeyTab {
		return true
	}
	return (k.Type == tea.KeyBackspace || k.Type == tea.KeyCtrlH) && m.line.text == ""
}

func (m *Model) lineHeldTakes(k tea.KeyMsg) (bool, tea.Cmd) {
	h := &m.lineHeld
	if h.on {
		held := h.key
		*h = lineHeldState{seq: h.seq, said: h.said}
		if k.String() == "ctrl+c" {
			return false, nil
		}
		m.lineKeyInText(held)
	}
	if !m.lineHoldsKey(k) {
		return false, nil
	}
	if m.line.open() && m.line.pasted && m.pasteEsc.behind {
		m.line.tab.Clear()
		if k.Type == tea.KeyEnter {
			m.notice, m.line.refused = linePasteBreakNotice, true
		}
		return true, nil
	}
	h.on, h.key = true, k
	h.seq++
	seq := h.seq
	return true, tea.Tick(burstGap, func(time.Time) tea.Msg { return lineHeldFlushMsg{seq: seq} })
}

func (m *Model) lineHeldFlush(f lineHeldFlushMsg) (tea.Model, tea.Cmd) {
	h := m.lineHeld
	if f.seq == h.said {
		m.lineHeld.said = 0
		if m.line.open() {
			m.notice, m.line.refused = linePasteBreakNotice, true
		} else if m.folderPromptOpen() {
			m.switcher.message = folderPasteBreakNotice
		}
		return m, nil
	}
	if !h.on || f.seq != h.seq {
		return m, nil
	}
	m.lineHeld = lineHeldState{seq: h.seq}
	m.line.pasted = false
	return m.updateKey(h.key)
}

// burstFlush runs the read a burst came in, after checking it whole:
// every key must be safe (burstSafe), or the whole read is refused with a
// notice. A safe read runs one key at a time, drawn in between as Bubble Tea
// draws between two presses. A key that should open text (":" or "/", r's
// reply, A's options) and opens nothing here stops the rest, which is never
// run on the list.
func (m *Model) burstFlush(f burstFlushMsg) (tea.Model, tea.Cmd) {
	g := m.burstGroup
	if !g.on || f.seq != g.seq {
		return m, nil
	}
	m.burstGroup = burstGroupState{seq: g.seq}
	m.gate.quiet = g.quiet
	if g.lone { // a letter typed alone, nothing right behind it: the key it is
		return m.updateKey(g.keys[0])
	}
	m.keyPasted = true
	var keys []tea.KeyMsg // one message per key
	for _, k := range g.keys {
		if k.Type != tea.KeyRunes || k.Paste {
			keys = append(keys, k)
			continue
		}
		for _, r := range k.Runes {
			keys = append(keys, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}, Alt: k.Alt})
		}
	}
	if m.questionOpen() {
		m.notice = burstQuestionNote(len(keys))
		m.burstGroup.refuseUntil = time.Now().Add(burstGap)
		return m, nil
	}
	if m.agents.NotesTakeKeys() { // a diff that has the keys: each key is its own or ignored
		var cmds []tea.Cmd
		for i, k := range keys {
			if !m.agents.NotesTakeKeys() { // a key of the read gave the list the keys: the rest is not the list's
				m.notice = burstRefusedNote(len(keys) - i)
				break
			}
			m.View()
			_, cmd := m.updateKey(k)
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)
	}
	if !m.takesText() && !burstSafe(keys) {
		m.notice = burstRefusedNote(len(keys))
		m.burstGroup.refuseUntil = time.Now().Add(burstGap)
		return m, nil
	}
	var cmds []tea.Cmd
	var model tea.Model = m
	state := burstMoving
	held := false // a key of this read was ignored as r's reply: so is the rest (rule 4)
	broke := false
	opened := false
	edits := lineReadEdits(keys)
	for i, k := range keys {
		if m.replyHeldTakes(k) {
			held = true
			continue
		}
		if held && k.String() != "ctrl+c" {
			m.replyHeld.n++
			m.notice = replyHeldNote(m.replyHeld.why, m.replyHeld.n)
			continue
		}
		if state == burstReply && !m.replyWait.on && !m.agents.ReplyOpen() && !m.takesText() {
			// The reply this read's r was for has ended (Esc cancelled its
			// look, Enter sent it): what follows in the read was checked as
			// its text, never as list keys, so it never runs.
			m.notice = "The keys after the reply (from " + k.String() + " on) were not taken: type them again one key at a time"
			break
		}
		if i > 0 && !m.replyWait.on {
			m.View()
		}
		if m.agents.OpenCodeStartInView() {
			m.notice = "The keys from " + k.String() + " on were not taken: an OpenCode start takes its keys one at a time"
			break
		}
		inLine := state == burstText && m.line.open() && m.line.ask == nil
		strict := opened && edits
		if (inLine || state == burstReply) && pasteEscKey(k) && (strict || i < len(keys)-1) {
			m.notice = pasteEscNotice
			m.burstGroup.refuseUntil = time.Now().Add(burstGap)
			break
		}
		if inLine && (strict || i < len(keys)-1) && m.lineKeyIsText(k) {
			broke = broke || k.Type == tea.KeyEnter
			m.line.tab.Clear()
			continue
		}
		if inLine && i == len(keys)-1 && m.lineHoldsKey(k) {
			_, cmd := m.lineHeldTakes(k)
			cmds = append(cmds, cmd)
			break
		}
		if state == burstMoving && burstStep(state, k) == burstUnsafe {
			// an earlier key of the read opened a page where this key acts
			m.notice = "The keys from " + k.String() + " on were not taken: on this page it does more than move. Type them again one key at a time"
			break
		}
		if i > 0 && m.questionOpen() {
			m.notice = "The keys from " + k.String() + " on were not taken: a key before them opened a question, and keys that arrive with it never answer one. Press y or n yourself"
			m.burstGroup.refuseUntil = time.Now().Add(burstGap)
			break
		}
		m.gate.quiet = i == 0 && g.quiet
		var cmd tea.Cmd
		model, cmd = m.updateKey(k)
		cmds = append(cmds, cmd)
		if inLine && !m.takesText() && i < len(keys)-1 {
			m.notice = "The keys after " + k.String() + " were not taken: it closed the line. Type them again one key at a time"
			break
		}
		next := burstStep(state, k)
		opened = opened || state == burstMoving && next == burstText && m.line.open()
		if state == burstMoving && next != burstMoving && i < len(keys)-1 && !m.burstOpened(next) {
			m.notice = "The keys after " + k.String() + " were not taken: it opened nothing here. Type them again one key at a time"
			break
		}
		state = next
	}
	if broke && m.line.open() {
		m.notice, m.line.refused = linePasteBreakNotice, true
	}
	if (broke || opened && edits) && m.line.open() {
		m.line.pasted = true
	}
	return model, tea.Batch(cmds...)
}

func lineReadEdits(keys []tea.KeyMsg) bool {
	from := -1
	for i, k := range keys {
		if k.Type == tea.KeyRunes && !k.Alt && len(k.Runes) == 1 && (k.Runes[0] == ':' || k.Runes[0] == '/') {
			from = i
			break
		}
	}
	if from < 0 {
		return false
	}
	for i, k := range keys[from+1:] {
		last := from+1+i == len(keys)-1
		if pasteEscKey(k) || k.Type == tea.KeyBackspace || k.Type == tea.KeyCtrlH || k.Type == tea.KeyTab || k.Type == tea.KeyEnter && !last {
			return true
		}
	}
	return false
}

// The states of burstSafe's walk over a read's keys.
const (
	burstMoving = iota // keys act on the list: only moving keys are safe
	burstText          // the palette's or search's text, until Enter or Esc
	burstReply         // the reply behind r: all of it is text for the box
	burstAnswer        // the key after A: a digit answers; any key ends A's mode
	burstCount
)

// burstStep is the state after key k in state s, and burstUnsafe when k may
// not run on the list as part of a burst.
func burstStep(s int, k tea.KeyMsg) int {
	switch s {
	case burstText:
		if k.Type == tea.KeyEnter || k.Type == tea.KeyEsc {
			return burstMoving
		}
		return burstText
	case burstReply:
		return burstReply
	case burstAnswer:
		return burstMoving // A's mode takes the next key, whatever it is
	case burstCount:
		return burstCountStep(k)
	}
	switch k.Type {
	case tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight, tea.KeyEnter, tea.KeyEsc:
		return burstMoving
	case tea.KeyCtrlD, tea.KeyCtrlU, tea.KeyCtrlF, tea.KeyCtrlB:
		return burstMoving
	case tea.KeyRunes:
	default:
		return burstUnsafe
	}
	if len(k.Runes) != 1 || k.Alt {
		return burstUnsafe
	}
	switch r := k.Runes[0]; {
	case r >= '1' && r <= '9':
		return burstCount
	case r == 'j', r == 'k', r == 'G', r == '{', r == '}':
		return burstMoving
	case r == 'g', r == 'h', r == 'l':
		return burstMoving
	}
	switch k.Runes[0] {
	case ':', '/':
		return burstText
	case 'r':
		return burstReply
	case 'A':
		return burstAnswer
	}
	return burstUnsafe
}

func burstCountStep(k tea.KeyMsg) int {
	switch k.Type {
	case tea.KeyUp, tea.KeyDown, tea.KeyCtrlD, tea.KeyCtrlU, tea.KeyCtrlF, tea.KeyCtrlB:
		return burstMoving
	case tea.KeyRunes:
	default:
		return burstUnsafe
	}
	if len(k.Runes) != 1 || k.Alt {
		return burstUnsafe
	}
	switch r := k.Runes[0]; {
	case r >= '0' && r <= '9':
		return burstCount
	case r == 'j', r == 'k', r == 'G', r == 'g', r == '{', r == '}':
		return burstMoving
	}
	return burstUnsafe
}

// burstUnsafe is burstStep's answer for a key that refuses the read.
const burstUnsafe = -1

// burstSafe reports whether every key of a read may run as part of a burst:
// moving keys (j k G g h l; the arrows), Enter and Esc (which do
// what they do on that page: on Settings Enter changes a setting), ":" or "/" and the
// text typed into them, r and the reply typed behind it, A and the key that
// answers. Any other key refuses the whole read: a paste split across reads
// (a slow ssh link, a busy machine) can never run d y on an agent. A single
// key pressed alone is never a burst and is not checked here.
func burstSafe(keys []tea.KeyMsg) bool {
	s := burstMoving
	for _, k := range keys {
		if s = burstStep(s, k); s == burstUnsafe {
			return false
		}
	}
	return true
}

// burstOpened reports whether the key that moved a burst's walk into state
// s really opened what the rest of the read is for.
func (m *Model) burstOpened(s int) bool {
	switch s {
	case burstText:
		return m.takesText()
	case burstReply: // r's reply, or a box r opens elsewhere (a rename on the Projects page or in Identities); a refused r drops it
		return m.replyWait.on || m.agents.ReplyOpen() || m.takesText() || m.replyHeld.on
	case burstAnswer:
		return m.agents.AnswerModeOn() || m.agents.AnswerWaiting()
	case burstCount:
		return m.motion.count != ""
	}
	return true
}

func answerWaitOwnKey(k tea.KeyMsg) bool {
	key := k.String()
	return key == "A" || key == "esc" || len(key) == 1 && key[0] >= '1' && key[0] <= '9'
}

// updateKey is Update for one key message, after any burst's read is
// counted.
func (m *Model) updateKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.agents.AnswerWaiting() && !answerWaitOwnKey(k) {
		m.agents.CancelAnswerWait()
	}
	m.endAnswerModeIfMoved()
	if m.answerCloseHolds(k) {
		m.oneKeyArrived()
		return m, nil
	}
	switch {
	case m.replyWaitTakes(k): // typed while r looks at the screen: it is for the reply box
		return m, nil
	case keyBurst(k):
		return m.updateBurst(k)
	}
	return m.updateKeyOnce(k)
}

// updateBurst is Update for a burst: one key at a time, drawn in between.
func (m *Model) updateBurst(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	runes := msg.Runes
	var cmds []tea.Cmd
	var model tea.Model = m
	for i := 0; i < len(runes); i++ {
		if m.replyWait.on { // r of this burst started its look: the rest is the reply
			m.replyWait.text = append(m.replyWait.text, runes[i:]...)
			m.notice = m.replyWait.notice()
			break
		}
		if m.replyHeld.on { // r of this burst was refused: the rest was its reply, dropped
			m.replyHeldTakes(tea.KeyMsg{Type: tea.KeyRunes, Runes: runes[i:], Alt: msg.Alt})
			break
		}
		if i > 0 {
			m.View() // the draw Bubble Tea makes between two presses
		}
		one := tea.KeyMsg{Type: tea.KeyRunes, Runes: runes[i : i+1], Alt: msg.Alt}
		if m.takesText() {
			one.Runes, one.Paste, i = runes[i:], true, len(runes)
		}
		var cmd tea.Cmd
		model, cmd = m.updateKeyOnce(one)
		cmds = append(cmds, cmd)
	}
	return model, tea.Batch(cmds...)
}

func (m *Model) escNote(said, note string) {
	if m.notice == said || m.notice == "" {
		m.notice = note
	} else {
		m.notice += ". " + note
	}
}

// updateKeyOnce is Update for one key; it notes when the key started r's
// look at the screen, so what follows waits for the reply box.
func (m *Model) updateKeyOnce(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	defer m.gateTrack(true)
	if m.pasteNotTaken(k) {
		return m, nil
	}
	if m.questionOpen() && !m.lineOverQuestion() && m.answerRefused(k) {
		return m, nil
	}
	esc := false
	if k.Paste {
		k.Runes, esc = cutAtEsc(k.Runes)
		if esc && len(k.Runes) == 0 {
			m.notice = pasteEscNotice
			return m, nil
		}
	}
	probing := m.replyProbing()
	listR := m.listTakesR(k)
	dropped, said := m.restoreEsc(k), m.notice // Esc drops an R that waits (restore_wait.go)
	stopped := ""
	if k.String() == "esc" {
		stopped = m.agents.StopWaitingReply()
	}
	model, cmd := m.updateMsg(k)
	if dropped { // a dropped R always says so, whatever else Esc did
		m.escNote(said, "R stopped waiting; press R again to restore the agents a restart stopped")
	}
	if stopped != "" {
		m.escNote(said, stopped)
	}
	if esc {
		m.escNote(said, pasteEscNotice)
	}
	if !probing && m.replyProbing() {
		m.replyWait = replyWaitState{on: true}
	}
	if listR && m.letterHold && !m.replyProbing() && !m.agents.ReplyOpen() && !m.takesText() {
		m.startReplyHeld(m.notice) // r was refused at once: what is typed behind it is dropped (replyHeldTakes)
	}
	return model, cmd
}

// listTakesR reports whether k is r pressed where the Agents list has the
// keys, or the Pipeline's status, which hands r to the list (no text box,
// question, picker or other page over it): r there means "reply to this
// agent", so what is typed behind it is the reply.
func (m *Model) listTakesR(k tea.KeyMsg) bool {
	return k.Type == tea.KeyRunes && !k.Paste && !k.Alt && len(k.Runes) == 1 && k.Runes[0] == 'r' &&
		m.view == common.ViewAgents && (m.one.overlay == ovNone || m.one.overlay == ovPipeline && m.pipelineTakesR()) && !m.inboxOnRemote() && !m.takesText() && !m.replyWait.on &&
		!m.agents.ReplyOpen() && !m.agents.AnswerModeOn() && !m.agents.PromptOpen() && !m.agents.PickerOpen() &&
		!m.agents.NotesTakeKeys() // a diff that has the keys (agentsview/diff_notes.go): r there is not the list's
}

// replyHeldState is the "r did nothing" state: an r on the list or in the
// inbox that opened no reply box (refused at once, or its look at the screen
// found no input line). What is typed next is the reply the owner meant, so
// no key of it may run on the list.
type replyHeldState struct {
	on     bool
	why    string    // r's refusal, as the bottom line said it
	since  time.Time // when r did nothing
	n      int       // keys ignored
	seq    int       // which state a silence tick is for
	ticked bool      // its silence tick is on its way
	after  time.Time // once ended: keys until then are ignored too (replyHeldAfter)
}

// Only the real program has the state (letterHold, set by Init), as only it
// reads keys from a terminal: the tests that drive Update one key at a time
// turn letterHold on to see it.
//
// The rule has no guess of a typing pace in it (two earlier rounds of timing
// rules let the tail of a slow reply through):
//  1. Every r that opens no reply box starts the state at once.
//  2. In it every key is ignored, however fast or slow it comes, except
//     Enter (ignored too, and it ends the state), Esc (it ends the state and
//     does nothing else, so an Esc typed to get out never closes something)
//     and Ctrl+C (always gets through).
//  3. It ends by itself after replyHeldSilence only when no key at all was
//     pressed since the r. Once a key was ignored only Enter or Esc end it.
//  4. After the ending Enter or Esc the rest of that read, and keys for
//     replyHeldAfter, are ignored as well (send-keys "ok" Enter "y").
//  5. The bottom line says so for as long as it lasts (replyHeldNotice), and
//     what went once it ends.
//  6. An Esc that is the last key of a read ends it like any Esc.
var (
	replyHeldSilence = 3 * time.Second
	replyHeldAfter   = 500 * time.Millisecond
)

// keyNow is the clock of the state: the one tests set (keyClock), else the
// real one.
func (m *Model) keyNow() time.Time {
	if m.keyClock != nil {
		return m.keyClock()
	}
	return time.Now()
}

// startReplyHeld starts the state after an r that opened no box; why is r's
// refusal.
func (m *Model) startReplyHeld(why string) {
	m.replyHeld = replyHeldState{on: true, why: why, since: m.keyNow(), seq: m.replyHeld.seq + 1}
	m.notice = m.replyHeldNotice()
}

// replyHeldTakes ignores a key in the "r did nothing" state, or in the
// moment after it ended (rule 4). It reports whether the key was taken.
func (m *Model) replyHeldTakes(k tea.KeyMsg) bool {
	h := &m.replyHeld
	now := m.keyNow()
	if k.String() == "ctrl+c" { // quits from anywhere
		*h = replyHeldState{seq: h.seq}
		return false
	}
	if !h.on {
		if h.after.IsZero() || now.After(h.after) {
			return false
		}
		h.n += keyCount(k) // right behind the ending Enter or Esc
		m.notice = replyHeldNote(h.why, h.n)
		return true
	}
	if h.n == 0 && now.Sub(h.since) >= replyHeldSilence {
		// The owner read the line and typed nothing (its tick is late):
		// the state is over, and this key runs.
		m.endReplyHeld(time.Time{})
		return false
	}
	if k.Type == tea.KeyEsc {
		m.endReplyHeld(now.Add(replyHeldAfter))
		return true
	}
	if k.Type == tea.KeyEnter {
		h.n++
		m.endReplyHeld(now.Add(replyHeldAfter))
		return true
	}
	h.n += keyCount(k)
	m.notice = m.replyHeldNotice()
	return true
}

// keyCount is how many keys a key message is (a burst's runes are several).
func keyCount(k tea.KeyMsg) int {
	if k.Type == tea.KeyRunes && len(k.Runes) > 0 {
		return len(k.Runes)
	}
	return 1
}

// endReplyHeld ends the state; keys until after are ignored too. The bottom
// line says what went, or clears.
func (m *Model) endReplyHeld(after time.Time) {
	h := &m.replyHeld
	if h.n > 0 {
		m.notice = replyHeldNote(h.why, h.n)
	} else if m.notice == m.replyHeldNotice() {
		m.notice = ""
	}
	*h = replyHeldState{seq: h.seq, why: h.why, n: h.n, after: after}
}

// replyHeldTickMsg comes replyHeldSilence after r did nothing: when no key
// was pressed since, the state ends.
type replyHeldTickMsg struct{ seq int }

// replyHeldTick is the silence tick of a state just started, nil otherwise.
func (m *Model) replyHeldTick() tea.Cmd {
	h := &m.replyHeld
	if !h.on || h.ticked {
		return nil
	}
	h.ticked = true
	seq := h.seq
	return tea.Tick(replyHeldSilence, func(time.Time) tea.Msg { return replyHeldTickMsg{seq: seq} })
}

// replyHeldSilent ends the state when its silence tick finds no key was
// pressed since r.
func (m *Model) replyHeldSilent(t replyHeldTickMsg) {
	if h := m.replyHeld; h.on && h.seq == t.seq && h.n == 0 && m.keyNow().Sub(h.since) >= replyHeldSilence {
		m.endReplyHeld(time.Time{})
	}
}

// replyWhy is r's refusal said short: "NAME is still starting" of "NAME is
// still starting, so r did nothing; try again in a moment".
func replyWhy(why string) string {
	for _, cut := range []string{", so r did nothing", " (r did nothing)", tmuxdesk.AskingAdvice, tmuxdesk.WorkingAdvice} {
		if before, _, ok := strings.Cut(why, cut); ok {
			why = before
		}
	}
	return strings.TrimRight(why, ". ;")
}

// replyHeldNotice is the bottom line while the state lasts; Update keeps it
// there (no other notice replaces it).
func (m *Model) replyHeldNotice() string {
	h := m.replyHeld
	head := "r did nothing"
	if w := replyWhy(h.why); w != "" {
		head += ": " + w
	}
	if h.n == 0 {
		return head + ". Press Esc to go on"
	}
	return head + ". " + common.Plural(h.n, "key") + " ignored; press Enter or Esc to go on"
}

// replyHeldNote is the bottom line once the state has ended with keys
// ignored: why r was refused, then how many keys went.
func replyHeldNote(why string, n int) string {
	note := "r was not ready; " + strconv.Itoa(n) + " keys typed after it were dropped"
	if n == 1 {
		note = "r was not ready; 1 key typed after it was dropped"
	}
	switch w := replyWhy(why); {
	case w == tmuxdesk.AskingWhy:
		note = w + ", so r opened no box; " + strings.TrimPrefix(note, "r was not ready; ")
	case w != "":
		note = w + ". " + note
	}
	return note
}

// replyWaitState is what was typed while r looks at the screen.
type replyWaitState struct {
	on        bool
	text      []rune
	cancelled bool     // Esc: the box is closed as soon as it opens, and nothing is kept
	dropped   []string // keys not taken meanwhile (Enter, an arrow), said on the bottom line
}

// replyWaitNotice is the bottom line while keys are kept, naming any key not
// taken meanwhile, so a dropped arrow is never silent.
func (w *replyWaitState) notice() string {
	if len(w.dropped) == 0 {
		return replyWaitNote
	}
	return replyWaitNote + "; not taken: " + strings.Join(w.dropped, " ")
}

// replyProbing reports whether r's look at the agent's screen is under way.
func (m *Model) replyProbing() bool { return m.agents.Inner().Answer.Reply.Probing }

// replyWaitNote is the bottom line while keys are kept for the reply box. It
// also explains the wait when the look itself waits (for another Arbor
// window's lock on the project, say).
const replyWaitNote = "Looking at the agent's screen first: what you type is kept for the reply box (Esc cancels)"

// replyWaitTakes takes every key typed while r looks at the screen, so none
// reaches the list (a d and a y there would delete an agent). Text (runes, a
// space, a paste) is kept for the box and Backspace edits it; Esc drops it
// and cancels the box; any other key (Enter, an arrow) is not taken, and the
// bottom line says so. Only Ctrl+C goes on: it quits from anywhere.
func (m *Model) replyWaitTakes(k tea.KeyMsg) bool {
	w := &m.replyWait
	if !w.on {
		return false
	}
	if !m.replyProbing() { // ended without a message here (never expected)
		*w = replyWaitState{}
		return false
	}
	switch {
	case k.String() == "ctrl+c":
		return false
	case w.cancelled:
		m.notice = "The reply was cancelled; " + strconv.Quote(k.String()) + " was not taken while Arbor looks at the agent's screen"
	case k.Type == tea.KeyRunes:
		runes, esc := cutAtEsc(k.Runes)
		w.text = append(w.text, runes...)
		m.notice = w.notice()
		if esc {
			m.notice = pasteEscNotice
		}
	case k.Type == tea.KeySpace:
		w.text = append(w.text, ' ')
		m.notice = w.notice()
	case k.Type == tea.KeyBackspace:
		if len(w.text) > 0 {
			w.text = w.text[:len(w.text)-1]
		}
		m.notice = w.notice()
	case k.Type == tea.KeyEsc:
		w.text, w.cancelled = nil, true
		m.notice = "Reply cancelled"
	default:
		w.dropped = append(w.dropped, k.String())
		m.notice = k.String() + " was not taken: the reply box is not open yet (what you typed is kept for it)"
	}
	return true
}

// replyWaitAfter runs after every message that is not a key: once r's look
// has ended it types what was kept into the reply box, drawn first as Bubble
// Tea would draw it; when the box did not open it says the keys were not
// taken; when Esc cancelled, it closes the box.
func (m *Model) replyWaitAfter() tea.Cmd {
	w := m.replyWait
	if !w.on || m.replyProbing() {
		return nil
	}
	m.replyWait = replyWaitState{}
	if w.cancelled {
		if m.agents.ReplyOpen() {
			cmd, _ := m.agents.HandleKey(tea.KeyMsg{Type: tea.KeyEsc}) // the open box takes Esc: it closes
			m.notice = "Reply cancelled"
			return cmd
		}
		return nil
	}
	if !m.agents.ReplyOpen() {
		note := m.notice // why r opened no box
		if len(w.text) > 0 {
			note = "the keys typed after r were not taken: " + strconv.Quote(string(w.text))
			if m.notice != "" && !strings.HasPrefix(m.notice, replyWaitNote) {
				note = strings.TrimRight(m.notice, ". ") + "; " + note
			}
			m.notice = note
		}
		// The reply may still be coming (all of it, when the look ended
		// before the first key of it): it is dropped too.
		if m.letterHold {
			m.startReplyHeld(note)
		}
		return nil
	}
	if len(w.text) == 0 {
		return nil
	}
	m.View() // the box is drawn before it takes the text
	_, cmd := m.updateMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: w.text, Paste: true})
	if len(w.dropped) > 0 {
		m.notice = "What you typed is in the reply box; not taken while Arbor looked at the screen: " + strings.Join(w.dropped, " ")
	}
	return cmd
}

// settingsPageShowing reports whether the Settings page or the Identities
// page (:identities; it shares Settings' keys and text boxes) has the keys.
func (m *Model) settingsPageShowing() bool {
	return m.view == common.ViewSettings || m.one.overlay == ovSettings || m.one.overlay == ovIdentities
}

// takesText reports whether a text box has the keys: the "/" and ":" lines
// (the palette), the reply box, a typed name or instruction, the project
// list's folder or name, the start picker's model name
// or a Settings value. A burst into a box it misses is checked like a burst
// on the list, so its letters are refused.
func (m *Model) takesText() bool {
	p := m.agents.Prompt()
	switch {
	case m.line.open() && m.line.ask == nil, m.agents.ReplyOpen(), m.agents.NoteBoxOpen(), m.remote.mode == remoteReply:
		return true
	case m.agents.PromptOpen() && !p.Stage.IsQuestion():
		return true
	case m.switcher != nil && (m.switcher.mode == ui.SwitchAdd || m.switcher.mode == ui.SwitchRename):
		return true
	case m.agents.PickerOpen() && m.agents.PickerView().Menu != nil && m.agents.PickerView().Menu.Typing: // a full model name
		return true
	case m.settingsPageShowing() && m.keys != nil && m.keys.State != nil && m.keys.TypesText(): // a Settings value, an identity's name or text
		return true
	case m.one.overlay == ovSearch && m.search.typing && !m.line.open():
		return true
	case m.requestTyping():
		return true
	}
	return false
}

// askWaitState is Enter's read of a request's details: keys typed while it
// runs are held, never run on the row (y there approves at once), and
// dropped when the panel opens, so they never answer it either.
type askWaitState struct {
	on    bool
	since time.Time
	keys  []string
}

// askWaitMax ends a read that never answers, so keys are not held forever.
const askWaitMax = 5 * time.Second

// askWaitTakes holds a key typed while a request's details are read. Ctrl+C
// goes on: it quits from anywhere.
func (m *Model) askWaitTakes(k tea.KeyMsg) bool {
	w := &m.askWait
	if !w.on {
		return false
	}
	if time.Since(w.since) > askWaitMax {
		*w = askWaitState{}
		return false
	}
	if k.String() == "ctrl+c" {
		return false
	}
	w.keys = append(w.keys, k.String())
	m.notice = "Reading the request first: keys typed now are not taken (" + strings.Join(w.keys, " ") + ")"
	return true
}

// askWaitAfter ends the wait when the request's details arrive, and names
// the keys that were not taken.
func (m *Model) askWaitAfter(msg tea.Msg) {
	if _, ok := msg.(requestLoadedMsg); !ok || !m.askWait.on {
		return
	}
	keys := m.askWait.keys
	m.askWait = askWaitState{}
	if len(keys) > 0 {
		note := "Not taken while the request was read: " + strings.Join(keys, " ") + "; press them again"
		if m.notice != "" {
			note = strings.TrimRight(m.notice, ". ") + ". " + note
		}
		m.notice = note
	}
}
