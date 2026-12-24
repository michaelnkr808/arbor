package agentsview

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

// This file is the calm pace of the agent poll.
//
// The idea in plain words: a poll starts several programs (claude's list, tmux,
// ps), and a desk where nothing works and nobody types has nothing new to find
// most of the time. So once the desk has been calm for a while, every other
// tick only looks at the session cards Claude Code keeps (a few file stats, no
// program) and polls only when one of them changed; the tick after that polls
// in any case. A key, a click, a working agent or a poll that found something
// new brings back a poll on every tick. The worst case for something only a
// poll can see is two ticks, two "Agents poll" pauses.

const (
	// calmTicks is how many ticks a calm desk waits between polls.
	calmTicks = 2
	// calmAfter is how long after the last key or click the desk may turn calm.
	calmAfter = 30 * time.Second
)

// PollWaitMsg is a tick of a calm desk: cards is what the session cards looked
// like when it fired. It changes nothing on screen: when it decides to poll it
// only hands over a ClaudeTickMsg.
type PollWaitMsg struct{ cards string }

// calmState is what the pace remembers between polls.
type calmState struct {
	inputs  int       // the input count last seen (NoteUserInput)
	inputAt time.Time // when that count last changed, or the first tick
	shape   string    // what the last poll found, in short (pollShape)
	changed bool      // the last poll found something the one before did not
	cards   string    // the session cards when the last poll began (cardsStamp)
	waited  int       // ticks since the last poll that only looked at the cards
	clock   func() time.Time
}

func (c *calmState) now() time.Time {
	if c.clock != nil {
		return c.clock()
	}
	return time.Now()
}

// deskCalm reports whether the next tick may skip the poll: no key or click
// for calmAfter, the last poll worked and found nothing new, and nothing is
// working, starting or waiting to be sent.
func (m *State) deskCalm() bool {
	a := &m.agents
	c := &a.calm
	now := c.now()
	if c.inputAt.IsZero() || a.inputs != c.inputs {
		c.inputs, c.inputAt = a.inputs, now
	}
	if now.Sub(c.inputAt) < calmAfter || c.changed || !a.Polled || a.PollErr != "" {
		return false
	}
	if a.StartingAgent || len(a.pendingNodes) > 0 || a.Picker != nil || a.Answer.Busy || a.Answer.Sending != nil || len(a.Answer.Held.All) > 0 {
		return false
	}
	for _, s := range a.Sessions {
		switch s.State {
		case claudecode.StateIdle, claudecode.StateNeedsYou, claudecode.StateDone, claudecode.StateFailed, claudecode.StateStopped:
		default:
			return false
		}
	}
	for _, list := range [][]CodexPane{a.CodexPanes, a.OpenCodePanes, a.BasicPanes} {
		for _, p := range list {
			if p.Unread || p.State != CodexIdle && p.State != CodexNeedsYou {
				return false
			}
		}
	}
	for _, lead := range a.Crews {
		for _, w := range lead.Workers {
			if !w.Finished && w.Report.Status == "" {
				return false
			}
		}
	}
	return true
}

// calmTick is the tick of a calm desk: it reads the session cards when it
// fires, off the screen's loop.
func (m *State) calmTick() tea.Cmd {
	dir, _ := m.cardOps()
	return tea.Tick(m.PollDelay(), func(time.Time) tea.Msg { return PollWaitMsg{cards: cardsStamp(dir)} })
}

// handlePollWait hands over a normal tick at once when the cards changed, when
// the desk is no longer calm, or when enough ticks went by: the poll then
// starts the way every poll does, under the project's lock from a tree brought
// up to date. Otherwise it waits one more tick. The tick stays pending until
// the handed-over tick arrives.
func (m *State) handlePollWait(msg PollWaitMsg) tea.Cmd {
	a := &m.agents
	if a.Stopped {
		a.TickPending = false
		return nil
	}
	if msg.cards != a.calm.cards || a.calm.waited+1 >= calmTicks || !m.deskCalm() {
		return func() tea.Msg { return ClaudeTickMsg{} }
	}
	a.TickPending = false
	a.calm.waited++
	return m.scheduleTick()
}

// notePollShape keeps what this poll found, to tell the next one whether
// anything changed.
func (m *State) notePollShape(msg ClaudePollMsg) {
	c := &m.agents.calm
	c.waited = 0
	c.cards = msg.cards
	shape := m.pollShape()
	c.changed = shape != c.shape
	c.shape = shape
}

// pollShape is what a poll found that the person sees: each agent with its
// state and pane, the other programs' panes, the workers, and the poll's error.
func (m *State) pollShape() string {
	a := &m.agents
	var parts []string
	for _, s := range a.Sessions {
		parts = append(parts, strings.Join([]string{"s", s.ID, s.SessionID, s.Name, string(s.State), s.Reason, strconv.Itoa(s.PID), a.TmuxNames[s.ID], a.TmuxPanes[s.ID]}, "\x00"))
	}
	for kind, list := range [][]CodexPane{a.CodexPanes, a.OpenCodePanes, a.BasicPanes} {
		for _, p := range list {
			parts = append(parts, strings.Join([]string{"p", strconv.Itoa(kind), p.Name, p.PaneID, string(p.State), p.NotIdle}, "\x00"))
		}
	}
	for id, lead := range a.Crews {
		for _, w := range lead.Workers {
			parts = append(parts, strings.Join([]string{"w", id, w.ID, strconv.FormatBool(w.Finished), string(w.Report.Status), w.Report.ID}, "\x00"))
		}
	}
	for id := range a.Outside {
		parts = append(parts, "o\x00"+id)
	}
	for id := range a.Recognised {
		parts = append(parts, "r\x00"+id)
	}
	sort.Strings(parts)
	return a.PollErr + "\x01" + strings.Join(parts, "\x01")
}

// cardsStamp is the name, size and change time of every session card in dir,
// in one string: a card Claude Code writes when its session starts, ends, or
// changes state changes it.
func cardsStamp(dir string) string {
	if dir == "" {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "unreadable"
	}
	var b strings.Builder
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := os.Lstat(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		b.WriteString(e.Name())
		b.WriteByte(' ')
		b.WriteString(strconv.FormatInt(info.Size(), 10))
		b.WriteByte(' ')
		b.WriteString(strconv.FormatInt(info.ModTime().UnixNano(), 10))
		b.WriteByte('\n')
	}
	return b.String()
}
