package agentsview

import (
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file feeds the slim agent preview: a header line, the agent's
// last message, and one hint line.
//
// The idea in plain words: the right pane used to show everything Arbor knew
// about an agent. Now it says who the agent is and how long it has been in its
// state, what it last said (read from its conversation file by the poll, never
// copied off its screen), and the one key that shows it. The words of the hint
// come from the key table, so they cannot go stale.

// maxLastText is the most of a last message kept per agent; the pane shows
// only what fits, so a long reply is cut here.
const maxLastText = 2000

// stateStamp is when Arbor first saw a row in its current state word.
type stateStamp struct {
	Word string
	At   time.Time
}

// stateWord is the part of a row's state that names the state: "quiet 23m"
// counts as "quiet", so the age inside the word does not restart the clock.
func stateWord(state string) string {
	if f := strings.Fields(state); len(f) > 0 {
		return f[0]
	}
	return ""
}

// trackStates remembers, for every agent row, when it entered its current
// state, as far as Arbor has been watching. It runs after each poll and
// forgets rows that are gone.
func (m *State) trackStates() {
	a := &m.agents
	if a.Since == nil {
		a.Since = map[string]stateStamp{}
	}
	now := m.QuietNow(time.Time{})
	seen := map[string]bool{}
	for _, r := range m.agentRowsWith(false) {
		if r.Key == "" || r.Head || r.Header {
			continue
		}
		seen[r.Key] = true
		word := stateWord(r.State)
		if st, ok := a.Since[r.Key]; !ok || st.Word != word {
			a.Since[r.Key] = stateStamp{Word: word, At: now}
		}
	}
	for k := range a.Since {
		if !seen[k] {
			delete(a.Since, k)
		}
	}
}

// stateAge is how long a row has been in its state, in a few characters
// ("4m"), "" when it is not known or under a minute.
func (m *State) stateAge(key string) string {
	st, ok := m.agents.Since[key]
	if !ok {
		return ""
	}
	d := m.QuietNow(time.Time{}).Sub(st.At)
	if d < time.Minute {
		return ""
	}
	return QuietAge(d)
}

// slim turns a detail into the three-part preview for an agent row: the header
// (with the time in state), the last message and the hint from the key table.
func (m *State) slim(d ui.ClaudeDetail, row Row) ui.ClaudeDetail {
	d.Slim = true
	d.Since = m.stateAge(row.Key)
	d.Last = m.agents.Last[row.Key]
	letter := ""
	if labelEligible(row) {
		m.syncLabels()
		letter = m.LabelOf(row.Key)
	}
	d.Hint = ui.PreviewHint(m.hintContext(), letter)
	if d.AnswerKeys != "" { // a numbered prompt is up: how to answer comes first
		d.Hint = d.AnswerKeys + " · " + d.Hint
	}
	return d
}

// clipLast cleans a last message for keeping: safe text, at most maxLastText
// runes, trimmed.
func clipLast(text string) string {
	text = strings.TrimSpace(ui.SafeText(text))
	if r := []rune(text); len(r) > maxLastText {
		text = strings.TrimSpace(string(r[:maxLastText])) + " …"
	}
	return text
}
