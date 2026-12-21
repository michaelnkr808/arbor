package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func shownPollOf(r *answerRig, c otherProgramCase, isOpenCode bool, session string) ClaudePollMsg {
	var p CodexPane
	if isOpenCode {
		p = r.s.agents.OpenCodePanes[0]
	} else {
		p = r.s.agents.BasicPanes[0]
	}
	p.Name = session
	msg := ClaudePollMsg{Sessions: r.s.agents.Sessions}
	if isOpenCode {
		msg.OpenCode = CodexResult{Ok: true, Panes: []CodexPane{p}}
	} else {
		msg.Basic = CodexResult{Ok: true, Panes: []CodexPane{p}}
	}
	return msg
}

func TestTheCursorStaysOnAShownAgentOfAnotherProgramAndEnterPutsItBack(t *testing.T) {
	for _, c := range otherProgramCases {
		r, fs, k := otherProgramRig(t, c)
		key := k.RowKey(c.session)
		before, _ := r.s.CursorRow()
		place := r.s.agents.Cursor
		fs.outcome = tmuxdesk.Shown
		r.s.agentsEnter()
		fs.origins = map[string]string{c.pane: c.session}
		msg := shownPollOf(r, c, k.IsOpenCode(), "arbor")
		applyShown(&msg, fs.origins)
		r.s.handlePoll(msg)
		row, ok := r.s.CursorRow()
		if !ok || row.Key != key || row.Name != before.Name || r.s.agents.Cursor != place {
			t.Errorf("%s: after a poll the cursor is on %q %q at %d, want %q %q at %d", k.Name, row.Key, row.Name, r.s.agents.Cursor, key, before.Name, place)
			continue
		}
		fs.outcome = tmuxdesk.PutBack
		r.s.agentsEnter()
		if len(fs.toggles) != 2 || fs.toggles[1].PaneID != c.pane || !strings.Contains(r.h.notice, "back where it came from") {
			t.Errorf("%s: the second Enter: %d toggles, notice %q", k.Name, len(fs.toggles), r.h.notice)
		}
	}
}

func TestAnotherWindowKeepsTheNameOfAnAgentOfAnotherProgramShownElsewhere(t *testing.T) {
	for _, c := range otherProgramCases {
		r, _, k := otherProgramRig(t, c)
		msg := shownPollOf(r, c, k.IsOpenCode(), "other-arbor")
		applyShown(&msg, withShownElsewhere(nil, map[string]string{c.pane: c.session}))
		r.s.handlePoll(msg)
		found := false
		for _, row := range r.s.AgentRows() {
			if row.TmuxName == "other-arbor" {
				t.Errorf("%s: a row took the other window's session name", k.Name)
			}
			found = found || row.Key == k.RowKey(c.session) && row.Name == c.session
		}
		if !found {
			t.Errorf("%s: the row lost its name in the other window", k.Name)
		}
	}
}
