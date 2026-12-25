package agentsview

import (
	"strconv"

	"github.com/michaelnkr808/arbor/internal/common"
)

// This file is "next up": one key, from any view, that
// jumps to the next agent that needs you.
//
// The idea in plain words: instead of looking through Home or the Agents list
// for whoever is stuck, you press one key and land on them, with their
// question and pane showing so r (or a digit) answers in place. Press it again
// and you land on the next one; after the last it wraps to the first. The
// order is: the approvals of the project the cursor is in, its questions, then
// other projects' approvals, then their questions. The project stays the same
// while the key goes on from the agent it landed on, so one round visits
// everyone. A question here is only the "asked?" guess: from the transcript tail
// (internal/tokens), from Grok Build's and Antigravity's own files, or from
// the last answer on a Grok Build, Antigravity or Muse Code agent's screen.

// nextUpRank orders the candidates: lower comes first.
func nextUpRank(r Row, first string) int {
	rank := 0
	if r.ProjectID != first {
		rank = 2
	}
	if r.Asked {
		rank++
	}
	return rank
}

// nextUpRows lists the agents that need you, in jump order. Notes, headings,
// faint terminal sessions, workers (answered in their lead), worktree rows and
// the Recent records are never in it.
func (m *State) nextUpRows() []Row {
	first := m.nextUpProject()
	var buckets [4][]Row
	for _, r := range m.agentRowsWith(false) {
		if r.Head || r.Header || r.Dim || r.Worker || r.FinishedGroup || r.WorkersGroup ||
			r.ProjectID == RecentKey || !r.Selectable() {
			continue
		}
		if r.Remote != nil && (r.Remote.CrewWorker || isRemoteRecent(r)) {
			continue // another machine's worker or finished agent, as for the local ones
		}
		if r.Worktree != "" && r.Session == nil && r.TmuxName == "" {
			continue
		}
		if !r.Asked && effectiveRank(r) != RankNeedsYou {
			continue
		}
		b := nextUpRank(r, first)
		buckets[b] = append(buckets[b], r)
	}
	var out []Row
	for _, b := range buckets {
		out = append(out, b...)
	}
	return out
}

// NextUpRows is who W would visit, in order, for the status note (the
// app's waiting.go) and for the busy check.
func (m *State) NextUpRows() []Row { return m.nextUpRows() }

// NextUp jumps to the next agent that needs you, or says that nothing does.
// An Arbor worker waiting for a y/n opens in the Tree, where y and n are; any
// other agent is shown in the Agents view with the cursor on it, where r and a
// digit answer it.
func (m *State) NextUp() { m.nextUp() }

func (m *State) OnLastNextUp() bool {
	rows := m.nextUpRows()
	a := &m.agents
	return len(rows) > 0 && a.NextUpKey != "" && a.CursorKey == a.NextUpKey && rows[len(rows)-1].Key == a.NextUpKey
}

// NextUpAfterAnswer is NextUp right after the owner answered the agent in the
// tmux session answered: it goes on from that agent and never lands back on it
// (the poll may not have seen yet that it no longer waits). also are the tmux
// sessions of agents answered with it (answering them all, answer_all.go):
// it never lands on those either.
func (m *State) NextUpAfterAnswer(answered string, also ...string) {
	m.nextUp(append([]string{answered}, also...)...)
}

// nextUp is NextUp, skipping the agents in the tmux sessions skip ("" skips
// none).
func (m *State) nextUp(skip ...string) {
	skipped := map[string]bool{}
	for _, s := range skip {
		if s != "" {
			skipped[s] = true
		}
	}
	first := m.nextUpProject()
	rows := m.nextUpRows()
	if len(rows) == 0 {
		m.agents.NextUpKey, m.agents.NextUpIdx = "", 0
		m.host.SetNotice("Nothing is waiting for you")
		return
	}
	next := m.agents.NextUpIdx % len(rows) // the last one answered: its successor slid into its place
	ref := m.agents.CursorKey
	if ref == "" || m.agents.NextUpKey != "" && !m.agents.nextUpHas(rows, ref) {
		ref = m.agents.NextUpKey
	}
	for i, r := range rows {
		if r.Key == ref {
			next = (i + 1) % len(rows)
		}
	}
	if len(skipped) > 0 {
		found := false
		for k := range rows {
			if j := (next + k) % len(rows); !skipped[rows[j].TmuxName] {
				next, found = j, true
				break
			}
		}
		if !found {
			m.host.SetNotice("Nothing else is waiting for you")
			return
		}
	}
	row := rows[next]
	m.agents.NextUpKey, m.agents.NextUpIdx, m.agents.NextUpProject = row.Key, next, first
	m.setFolded(row.ProjectID, false)
	m.PointAgentsAt(row.Key)
	m.host.ShowView(common.ViewAgents)
	why := "wants your OK"
	if row.Asked {
		why = "asked? (a guess from its last message)"
	}
	m.host.SetNotice(strconv.Itoa(next+1) + " of " + strconv.Itoa(len(rows)) + " waiting: " + common.CleanLine(row.Name, common.MaxTitleRunes) + " " + why)
}

// nextUpProject is the project the jump order puts first: the one the cursor
// is in (its heading or any row under it), or, while the key goes on from the
// agent it landed on, the one it was in when the round began; the open
// project when the cursor is in none.
func (m *State) nextUpProject() string {
	a := &m.agents
	if a.NextUpKey != "" && a.CursorKey == a.NextUpKey && a.NextUpProject != "" {
		return a.NextUpProject
	}
	if row, ok := m.CursorRow(); ok && row.ProjectID != "" && row.ProjectID != RecentKey {
		return row.ProjectID
	}
	return m.host.Project().ID
}

// nextUpHas reports whether the key is one of the rows.
func (a *agentsState) nextUpHas(rows []Row, key string) bool {
	for _, r := range rows {
		if r.Key == key {
			return true
		}
	}
	return false
}
