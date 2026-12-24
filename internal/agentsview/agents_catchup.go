package agentsview

import (
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the catch-up line of the one screen: where each Claude agent is
// at, and what it handed to whom.
//
// The idea in plain words: Claude Code writes a short recap into an agent's
// transcript when you have been away, and records every message the agent sent
// to another session or got from one. Once per poll, in the poll's goroutine,
// Arbor reads the end of those files (internal/tokens, read only, no model),
// and the list shows the newest of the two as a dim line under the agent. A
// handoff between two agents Arbor lists is also written to the event log, once.

// maxCatchLogged caps the handoffs remembered as logged, so a long run does not
// keep growing the set.
const maxCatchLogged = 2000

// readCatchUps reads the catch-up of every Claude target, through the cache so a
// file that has not changed is not read again. It runs in the poll's goroutine.
func readCatchUps(cache *tokens.Cache, targets []tokenTarget) map[string]tokens.CatchUp {
	out := map[string]tokens.CatchUp{}
	for _, t := range targets {
		if t.Codex {
			continue
		}
		if t.Later {
			if up, ok := cache.LastCatchUp(t.Last); ok && t.Had {
				out[t.Key] = up
			}
			continue
		}
		path := t.path(cache)
		if path == "" {
			continue
		}
		if up, ok := cache.CatchUp(path, tokens.ReadCatchUp); ok {
			out[t.Key] = up
		}
	}
	return out
}

// agentNames is every name an agent Arbor lists answers to (lowercase, to its
// row's name), by session id: its row name, Claude's name for it and its tmux
// session. A message's "to" matches any of them.
func (m *State) agentNames() map[string]string {
	known := map[string]string{} // lowercase name to the session id
	for _, s := range m.agents.Sessions {
		for _, n := range []string{m.agentName(s), s.Name, m.tmuxNameOf(s.ID)} {
			if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
				if _, taken := known[n]; !taken {
					known[n] = s.ID
				}
			}
		}
	}
	return known
}

// takeCatchUps keeps the poll's catch-ups, drops the handoffs that are not
// between agents Arbor lists (a message to anything else is not a handoff of
// this desk), and logs each new handoff once.
func (m *State) takeCatchUps(read map[string]tokens.CatchUp) {
	a := &m.agents
	known := m.agentNames()
	now := m.QuietNow(time.Time{})
	if a.catchSince.IsZero() {
		a.catchSince = now // handoffs from before Arbor looked are not new
	}
	a.CatchUps = map[string]tokens.CatchUp{}
	for _, s := range a.Sessions {
		key := programs.ClaudeKey(s.ID)
		up, ok := read[key]
		if !ok {
			continue
		}
		self := m.agentName(s)
		var kept []tokens.Handoff
		for _, h := range up.Handoffs {
			other := strings.ToLower(h.Other)
			if other == strings.ToLower(self) || other == strings.ToLower(s.Name) {
				continue
			}
			_, listed := known[other]
			if h.Out && !listed {
				continue // only a message to another agent Arbor lists is a handoff
			}
			kept = append(kept, h)
			if h.Out || !listed { // one line per handoff: the sender's side, or an unlisted sender's
				m.logHandoff(h, self, a.Groups[s.ID].ProjectID, a.catchSince)
			}
		}
		up.Handoffs = kept
		if !up.Empty() || len(kept) > 0 {
			a.CatchUps[key] = up
		}
	}
}

// logHandoff writes "from → to: summary" to the event log the first time a
// handoff is seen, when it is newer than the first poll. Names and the summary
// only, never the message.
func (m *State) logHandoff(h tokens.Handoff, self, project string, since time.Time) {
	a := &m.agents
	if h.ID == "" || a.catchLogged[h.ID] || m.host == nil {
		return
	}
	if len(a.catchLogged) >= maxCatchLogged {
		a.catchLogged = nil
	}
	if a.catchLogged == nil {
		a.catchLogged = map[string]bool{}
	}
	a.catchLogged[h.ID] = true
	if !h.At.After(since) {
		return // seen, but older than this run
	}
	from, to := self, h.Other
	if !h.Out {
		from, to = h.Other, self
	}
	line := ui.SafeText(from + " → " + to)
	if h.Text != "" {
		line += ": " + ui.SafeText(h.Text)
	}
	m.host.LogEventIn(project, line) // under the project of the agent whose transcript says it
}

// CatchLine is the dim line under an agent's row: what to say, and how long ago.
type CatchLine struct {
	Text string // "← from planner: summary", "→ to worker: summary" or "recap: ..."
	Age  string // "now", "5m", "3h", "2d"
}

// CatchUpOf is the catch-up line of the agent with this row key: the newest of
// its recap (when no prompt of yours came after it) and its latest handoff.
// false when it has nothing to show.
func (m *State) CatchUpOf(key string) (CatchLine, bool) {
	up, ok := m.agents.CatchUps[key]
	if !ok {
		return CatchLine{}, false
	}
	var text string
	var at time.Time
	if len(up.Handoffs) > 0 {
		h := newestHandoff(up.Handoffs)
		arrow := "← from "
		if h.Out {
			arrow = "→ to "
		}
		text, at = arrow+h.Other, h.At
		if h.Text != "" {
			text += ": " + h.Text
		}
	}
	if up.Recap != "" && !up.RecapStale && (text == "" || up.RecapAt.After(at)) {
		text, at = "recap: "+up.Recap, up.RecapAt
	}
	if text == "" {
		return CatchLine{}, false
	}
	age := ""
	if !at.IsZero() {
		age = catchAge(m.QuietNow(time.Time{}).Sub(at))
	}
	return CatchLine{Text: ui.SafeText(text), Age: age}, true
}

// newestHandoff is the handoff with the latest time (the list is newest first
// within each direction, so the two directions are compared here).
func newestHandoff(hs []tokens.Handoff) tokens.Handoff {
	best := hs[0]
	for _, h := range hs[1:] {
		if h.At.After(best.At) {
			best = h
		}
	}
	return best
}

// catchAge is how long ago, in as few characters as possible.
func catchAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return QuietAge(d)
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	}
	return strconv.Itoa(int(d.Hours()/24)) + "d"
}

// CatchDetail is everything the right pane shows about one agent's catch-up:
// the full latest recap (even a stale one, marked), and its recent handoffs,
// at most three in each direction, newest first.
type CatchDetail struct {
	Recap, RecapAge string
	Stale           bool
	In, Out         []CatchLine
}

// CatchDetailOf is the detail of the agent with this row key; false when it has
// no recap and no handoff.
func (m *State) CatchDetailOf(key string) (CatchDetail, bool) {
	up, ok := m.agents.CatchUps[key]
	if !ok || up.Empty() {
		return CatchDetail{}, false
	}
	now := m.QuietNow(time.Time{})
	d := CatchDetail{Recap: ui.SafeText(up.Recap), Stale: up.RecapStale}
	if up.Recap != "" && !up.RecapAt.IsZero() {
		d.RecapAge = catchAge(now.Sub(up.RecapAt))
	}
	for _, h := range up.Handoffs { // newest first within each direction
		line := "← from " + h.Other
		if h.Out {
			line = "→ to " + h.Other
		}
		if h.Text != "" {
			line += ": " + h.Text
		}
		c := CatchLine{Text: ui.SafeText(line)}
		if !h.At.IsZero() {
			c.Age = catchAge(now.Sub(h.At))
		}
		if h.Out && len(d.Out) < 3 {
			d.Out = append(d.Out, c)
		} else if !h.Out && len(d.In) < 3 {
			d.In = append(d.In, c)
		}
	}
	return d, true
}
