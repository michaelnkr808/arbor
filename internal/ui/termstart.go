package ui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Handing the keyboard over to bubbletea after the question (task "look").
// The idea in plain words: keys the owner typed while Arbor listened must
// reach Arbor before anything typed later, and an answer that comes after
// Arbor stopped listening must not be read as keys. StartModel wraps Arbor's
// model for its first messages to do both, then steps aside.

// LateAnswerWindow is how long after startup StartModel looks out for an
// answer that came too late.
const LateAnswerWindow = 3 * time.Second

// heldFor is how long a message that might start a late answer is held
// before it is handed on as the key it is.
const heldFor = 100 * time.Millisecond

// StartModel is inner with the outcome of the question applied:
//
//   - The keys typed while Arbor listened (ans.Typed) are given to inner in
//     its very first Update, before the message that Update was called with,
//     so they come before anything bubbletea read later: in order by
//     construction, whatever the timing. (A first message that is the window
//     size is given first, so the keys meet a model that knows its size; it
//     is never a key.)
//   - When the terminal did not finish answering (ans.Finished is false),
//     the answers still owed may come later and would reach bubbletea as
//     keys: Alt-], the answer's text, Alt-\\ or Ctrl-G, and for an answer cut
//     off at the deadline (ans.Cut) just the rest of it. Until DA1's answer
//     comes, or LateAnswerWindow passes, a message that can be part of such
//     an answer is held; once the held messages make a whole answer (OSC 10
//     or 11 with an rgb colour, the rest of a cut-off one, or the rest of DA1)
//     they are dropped, and as soon as they cannot, they are given to inner
//     in order, as are any held for heldFor. A cut-off start longer than "ESC ]"
//     is surely an answer and is never given to inner as keys.
//
// What a real key press can lose: only a burst that is itself exactly an
// answer in shape (Alt-], "10;rgb:" or "11;rgb:", hex digits and slashes,
// then Alt-\\ or Ctrl-G), typed within LateAnswerWindow of a start the
// terminal did not finish answering. Esc and Alt-] typed in that window can
// reach Arbor up to heldFor late; nothing else is held. With nothing typed
// and the answer finished, inner is returned as it is.
func StartModel(inner tea.Model, ans TermAnswer, now func() time.Time) tea.Model {
	typed := TypedKeys(ans.Typed)
	late := ans.Asked && !ans.Finished
	if len(typed) == 0 && !late {
		return inner
	}
	g := &startGuard{inner: inner, typed: typed, late: late, until: now().Add(LateAnswerWindow), now: now}
	if late {
		switch ans.Cut {
		case "":
		case "\x1b", "\x1b]": // may be Esc or Alt-] pressed just then: held
			g.pre, g.heldText = TypedKeys([]byte(ans.Cut)), ans.Cut
		default: // surely the start of an answer: its rest is owed
			g.owed = ans.Cut
		}
	}
	return g
}

// startGuard is StartModel's wrapper.
type startGuard struct {
	inner    tea.Model
	typed    []tea.Msg // to give inner first
	replayed bool
	late     bool // answers may still come
	until    time.Time
	now      func() time.Time
	owed     string    // the start of an answer cut off at the deadline, until its rest comes
	pre      []tea.Msg // the keys a short cut-off start stands for, held
	held     []tea.Msg // messages that so far look like (the rest of) a late answer
	heldText string    // what pre and held stand for
	gen      int       // which hold a release message is for
}

// guardRelease hands the held messages on after heldFor.
type guardRelease struct{ gen int }

func (g *startGuard) Init() tea.Cmd {
	if len(g.pre) > 0 {
		return tea.Batch(g.inner.Init(), g.release())
	}
	return g.inner.Init()
}

func (g *startGuard) View() string { return g.inner.View() }

// give hands one message to inner.
func (g *startGuard) give(m tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	g.inner, cmd = g.inner.Update(m)
	return cmd
}

// release is the command that hands the current hold on after heldFor.
func (g *startGuard) release() tea.Cmd {
	gen := g.gen
	return tea.Tick(heldFor, func(time.Time) tea.Msg { return guardRelease{gen} })
}

func (g *startGuard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	if !g.replayed {
		g.replayed = true
		if _, ok := msg.(tea.WindowSizeMsg); ok {
			cmds = append(cmds, g.give(msg))
			msg = nil
		}
		for _, k := range g.typed {
			cmds = append(cmds, g.give(k))
		}
		g.typed = nil
		if msg == nil {
			return g.next(cmds)
		}
	}
	switch {
	case !g.late:
		cmds = append(cmds, g.give(msg))
	case isRelease(msg, g.gen):
		cmds = append(cmds, g.flush()...)
	case isRelease(msg, -1):
		// an old hold's release: nothing to do
	case isDA1Answer(msg): // the last answer: nothing more can come
		cmds = append(cmds, g.flush()...)
		g.late, g.owed = false, ""
	case g.now().After(g.until):
		cmds = append(cmds, g.flush()...)
		g.late, g.owed = false, "" // an answer still owed is given up
		cmds = append(cmds, g.give(msg))
	default:
		cmds = append(cmds, g.lateMsg(msg)...)
	}
	return g.next(cmds)
}

// isRelease is whether msg is a guardRelease for gen (any, for -1).
func isRelease(msg tea.Msg, gen int) bool {
	r, ok := msg.(guardRelease)
	return ok && (gen < 0 || r.gen == gen)
}

// lateMsg handles one message while answers may still come: held when it
// can be part of one, otherwise given to inner after whatever was held.
func (g *startGuard) lateMsg(msg tea.Msg) []tea.Cmd {
	t, isText := msgText(msg)
	if isText {
		if cmd, ok := g.try(g.owed, g.heldText, t, msg); ok {
			return []tea.Cmd{cmd}
		}
	}
	cmds := g.flush()
	if isText {
		if g.owed != "" {
			if cmd, ok := g.try(g.owed, "", t, msg); ok {
				return append(cmds, cmd)
			}
		}
		// A new answer starting means the owed rest is never coming.
		if cmd, ok := g.try("", "", t, msg); ok {
			return append(cmds, cmd)
		}
	}
	return append(cmds, g.give(msg))
}

// try holds msg (text t) when base+cur+t can still be an answer, and drops
// everything held when it is a whole one. ok is false, with nothing changed,
// when it cannot be one.
func (g *startGuard) try(base, cur, t string, msg tea.Msg) (cmd tea.Cmd, ok bool) {
	cand := base + cur + t
	prefix, whole := answerShape(cand)
	if !prefix {
		return nil, false
	}
	g.gen++
	if whole {
		g.pre, g.held, g.heldText, g.owed = nil, nil, "", ""
		if strings.HasPrefix(cand, "\x1b[") {
			g.late = false // DA1's answer: the last one
		}
		return nil, true
	}
	g.owed = base
	g.held = append(g.held, msg)
	g.heldText = cur + t
	return g.release(), true
}

// flush gives inner what was held, in order: the keys a short cut-off start
// stands for (it was not an answer after all), then the held messages. What
// is owed stays owed.
func (g *startGuard) flush() []tea.Cmd {
	var cmds []tea.Cmd
	for _, m := range g.pre {
		cmds = append(cmds, g.give(m))
	}
	for _, m := range g.held {
		cmds = append(cmds, g.give(m))
	}
	g.pre, g.held, g.heldText = nil, nil, ""
	g.gen++
	return cmds
}

// next is the model to keep: the guard while it still has work, else inner,
// so bubbletea talks to Arbor's model directly from then on.
func (g *startGuard) next(cmds []tea.Cmd) (tea.Model, tea.Cmd) {
	if !g.late && len(g.pre) == 0 && len(g.held) == 0 {
		return g.inner, tea.Batch(cmds...)
	}
	return g, tea.Batch(cmds...)
}

// msgText is the text a key message stands for when it can be part of a late
// answer as bubbletea reads one: Alt-] is "ESC ]", Alt-\\ is "ESC \\", Ctrl-G is
// BEL, Esc is ESC, characters are themselves.
func msgText(msg tea.Msg) (string, bool) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return "", false
	}
	switch {
	case k.Alt && k.Type == tea.KeyRunes && string(k.Runes) == "]":
		return "\x1b]", true
	case k.Alt && k.Type == tea.KeyRunes && string(k.Runes) == "\\":
		return "\x1b\\", true
	case !k.Alt && k.Type == tea.KeyCtrlG:
		return "\a", true
	case !k.Alt && k.Type == tea.KeyEscape:
		return "\x1b", true
	case !k.Alt && k.Type == tea.KeyRunes:
		return string(k.Runes), true
	}
	return "", false
}

// isDA1Answer is whether msg is bubbletea's reading of a DA1 answer
// ("ESC [ ? ... c"): an unknown CSI sequence, a type bubbletea does not
// export, so it is told by its printed form "?CSI[63 ... 99]?".
func isDA1Answer(msg tea.Msg) bool {
	if fmt.Sprintf("%T", msg) != "tea.unknownCSISequenceMsg" {
		return false
	}
	s := fmt.Sprint(msg)
	return strings.HasPrefix(s, "?CSI[63 ") && strings.HasSuffix(s, " 99]?")
}

// answerShape says whether s is the start of an answer Arbor can still be
// owed (prefix) and whether it is a whole one: OSC 10 or 11 with an
// "rgb:" or "rgba:" colour of 1 to 4 hex digits a part, ended by ESC \\ or
// BEL; or DA1's answer, "ESC [ ?", digits and semicolons, "c".
func answerShape(s string) (prefix, whole bool) {
	if strings.HasPrefix(s, "\x1b[") || s == "\x1b" {
		if p, w := da1Shape(s); p {
			return p, w
		}
	}
	return oscShape(s)
}

func da1Shape(s string) (prefix, whole bool) {
	const head = "\x1b[?"
	if len(s) <= len(head) {
		return strings.HasPrefix(head, s), false
	}
	if !strings.HasPrefix(s, head) {
		return false, false
	}
	body := s[len(head):]
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case c >= '0' && c <= '9' || c == ';':
		case c == 'c' && i == len(body)-1 && i > 0:
			return true, true
		default:
			return false, false
		}
	}
	return true, false
}

func oscShape(s string) (prefix, whole bool) {
	pos := 0
	// lit matches a literal: 1 matched, 0 s ended inside it, -1 no.
	lit := func(l string) int {
		for k := 0; k < len(l); k++ {
			if pos == len(s) {
				return 0
			}
			if s[pos] != l[k] {
				return -1
			}
			pos++
		}
		return 1
	}
	if r := lit("\x1b]1"); r <= 0 {
		return r == 0, false
	}
	if pos == len(s) {
		return true, false
	}
	if s[pos] != '0' && s[pos] != '1' {
		return false, false
	}
	pos++
	if r := lit(";rgb"); r <= 0 {
		return r == 0, false
	}
	parts := 3
	if pos < len(s) && s[pos] == 'a' {
		parts = 4
		pos++
	}
	if r := lit(":"); r <= 0 {
		return r == 0, false
	}
	for p := 0; p < parts; p++ {
		n := 0
		for pos < len(s) && isHexDigit(s[pos]) {
			n++
			pos++
		}
		if n > 4 {
			return false, false
		}
		if pos == len(s) {
			return true, false
		}
		if n == 0 {
			return false, false
		}
		if p < parts-1 {
			if r := lit("/"); r <= 0 {
				return r == 0, false
			}
		}
	}
	switch {
	case s[pos] == '\a':
		pos++
	case s[pos] == 0x1b:
		if r := lit("\x1b\\"); r <= 0 {
			return r == 0, false
		}
	default:
		return false, false
	}
	return pos == len(s), pos == len(s)
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
