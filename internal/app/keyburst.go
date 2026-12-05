package app

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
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

// keyBurst reports whether msg is several typed runes in one message.
func keyBurst(msg tea.KeyMsg) bool {
	return msg.Type == tea.KeyRunes && !msg.Paste && len(msg.Runes) > 1
}

// burstGap is how long Arbor waits after a burst for the rest of the read it
// came in. An unbracketed paste of words comes as several messages ("please",
// a space, "update", ...), each one short; they arrive together, well within
// this, while typed keys are many times further apart.
const burstGap = 25 * time.Millisecond

// burstGroupState is the read a burst came in, while it is counted.
type burstGroupState struct {
	on   bool
	seq  int
	keys []tea.KeyMsg
	// refuseUntil: a refused read's tail (a long paste can come in several
	// reads) is refused too, as long as each piece follows the last within
	// burstGap.
	refuseUntil time.Time
	// lone: the group holds one letter typed alone (loneHeld), waiting to
	// see whether a space and more text come right behind it in the same
	// read. Then it is the first word of a paste and the read is checked
	// whole; else the letter runs as the key it is.
	lone bool
}

// loneHeld reports whether a single key is a letter that would do more than
// move on the list (burstStep says it is not safe in a burst), so it is held
// for burstGap: Bubble Tea splits a paste at its spaces, and a paste that
// starts with a one-letter word ("u please merge") would otherwise run that
// letter at once, before the rest of the read shows it was a paste (the
// known gap). Only the real program holds (letterHold, set by Init):
// the tests that drive Update one key at a time see each key at once.
func (m *Model) loneHeld(k tea.KeyMsg) bool {
	if !m.letterHold || k.Type != tea.KeyRunes || k.Paste || k.Alt || len(k.Runes) != 1 || !unicode.IsLetter(k.Runes[0]) {
		return false
	}
	return burstStep(burstMoving, k) == burstUnsafe
}

// burstTailNote is added to the refusal when keys of the paste's tail are
// refused too.
const burstTailNote = " (nor the keys right behind them)"

// burstFlushMsg ends the wait for the rest of a burst's read.
type burstFlushMsg struct{ seq int }

// burstRefusedNote is what Arbor says when it refuses a read too long to be
// keys.
func burstRefusedNote(n int) string {
	return strconv.Itoa(n) + " keys arrived at once and none was taken: type them again one key at a time (a paste goes only into a text box; for a reply, press r first)"
}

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
		if !strings.Contains(m.notice, burstTailNote) {
			m.notice += burstTailNote
		}
		return true, nil
	case g.on && g.lone && k.Type != tea.KeySpace:
		// The held letter was typed alone: it runs now, then this key as
		// if it came on its own.
		held := g.keys[0]
		m.burstGroup = burstGroupState{seq: g.seq}
		_, first := m.updateKey(held)
		if taken, cmd := m.burstGroupTakes(k); taken {
			return true, tea.Batch(first, cmd)
		}
		_, next := m.updateKey(k)
		return true, tea.Batch(first, next)
	case g.on:
		g.lone = false // a space right behind a lone letter: a paste, counted whole
		g.keys = append(g.keys, k)
		m.oneKeyArrived() // a check's answer that lands while the read is held came up by itself
		return true, nil
	case m.replyWait.on || m.takesText():
		return false, nil
	case !keyBurst(k) && !m.loneHeld(k):
		return false, nil
	}
	m.oneKeyArrived()
	g.on, g.keys, g.lone = true, []tea.KeyMsg{k}, !keyBurst(k)
	g.seq++
	seq := g.seq
	return true, tea.Tick(burstGap, func(time.Time) tea.Msg { return burstFlushMsg{seq: seq} })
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
	if g.lone { // a letter typed alone, nothing right behind it: the key it is
		return m.updateKey(g.keys[0])
	}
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
	if !m.takesText() && !burstSafe(keys) {
		m.notice = burstRefusedNote(len(keys))
		m.burstGroup.refuseUntil = time.Now().Add(burstGap)
		return m, nil
	}
	var cmds []tea.Cmd
	var model tea.Model = m
	state := burstMoving
	for i, k := range keys {
		if i > 0 && !m.replyWait.on {
			m.View()
		}
		if state == burstMoving && burstStep(state, k) == burstUnsafe {
			// an earlier key of the read opened a page where this key acts
			m.notice = "The keys from " + k.String() + " on were not taken: on this page it does more than move. Type them again one key at a time"
			break
		}
		var cmd tea.Cmd
		model, cmd = m.updateKey(k)
		cmds = append(cmds, cmd)
		next := burstStep(state, k)
		if state == burstMoving && next != burstMoving && i < len(keys)-1 && !m.burstOpened(next) {
			m.notice = "The keys after " + k.String() + " were not taken: it opened nothing here. Type them again one key at a time"
			break
		}
		state = next
	}
	return model, tea.Batch(cmds...)
}

// The states of burstSafe's walk over a read's keys.
const (
	burstMoving = iota // keys act on the list: only moving keys are safe
	burstText          // the palette's or search's text, until Enter or Esc
	burstReply         // the reply behind r: all of it is text for the box
	burstAnswer        // the key after A: a digit answers; any key ends A's mode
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
	}
	switch k.Type {
	case tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight, tea.KeyEnter, tea.KeyEsc:
		return burstMoving
	case tea.KeyRunes:
	default:
		return burstUnsafe
	}
	if len(k.Runes) != 1 || k.Alt {
		return burstUnsafe
	}
	switch k.Runes[0] {
	case 'j', 'k', 'G':
		return burstMoving
	case 'g', 'h', 'l':
		return burstMoving
	case ':', '/':
		return burstText
	case 'r':
		return burstReply
	case 'A':
		return burstAnswer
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
	case burstReply: // r's reply, or a box r opens elsewhere (a rename on the Projects page or in Identities)
		return m.replyWait.on || m.agents.ReplyOpen() || m.takesText()
	case burstAnswer:
		return m.agents.AnswerModeOn()
	}
	return true
}

// updateKey is Update for one key message, after any burst's read is
// counted.
func (m *Model) updateKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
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
		if i > 0 {
			m.View() // the draw Bubble Tea makes between two presses
		}
		one := tea.KeyMsg{Type: tea.KeyRunes, Runes: runes[i : i+1], Alt: msg.Alt}
		if m.takesText() {
			one.Runes, i = runes[i:], len(runes)
		}
		var cmd tea.Cmd
		model, cmd = m.updateKeyOnce(one)
		cmds = append(cmds, cmd)
	}
	return model, tea.Batch(cmds...)
}

// updateKeyOnce is Update for one key; it notes when the key started r's
// look at the screen, so what follows waits for the reply box.
func (m *Model) updateKeyOnce(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	probing := m.replyProbing()
	dropped, said := m.restoreEsc(k), m.notice // Esc drops an R that waits (restore_wait.go)
	model, cmd := m.updateMsg(k)
	if dropped { // a dropped R always says so, whatever else Esc did
		const note = "R stopped waiting; press R again to restore the agents a restart stopped"
		if m.notice == said || m.notice == "" {
			m.notice = note
		} else {
			m.notice += ". " + note
		}
	}
	if !probing && m.replyProbing() {
		m.replyWait = replyWaitState{on: true}
	}
	return model, cmd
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
		w.text = append(w.text, k.Runes...)
		m.notice = w.notice()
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
	if len(w.text) == 0 {
		return nil
	}
	if !m.agents.ReplyOpen() {
		note := "the keys typed after r were not taken: " + strconv.Quote(string(w.text))
		if m.notice != "" && !strings.HasPrefix(m.notice, replyWaitNote) {
			note = strings.TrimRight(m.notice, ". ") + "; " + note
		}
		m.notice = note
		return nil
	}
	m.View() // the box is drawn before it takes the text
	_, cmd := m.updateMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: w.text})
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
	case m.line.open(), m.agents.ReplyOpen():
		return true
	case m.agents.PromptOpen() && !p.Stage.IsQuestion():
		return true
	case m.switcher != nil && (m.switcher.mode == ui.SwitchAdd || m.switcher.mode == ui.SwitchRename):
		return true
	case m.agents.PickerOpen() && m.agents.PickerView().Menu != nil && m.agents.PickerView().Menu.Typing: // a full model name
		return true
	case m.settingsPageShowing() && m.keys != nil && m.keys.State != nil && m.keys.CapturesKeys(): // a Settings value, an identity's name or text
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
