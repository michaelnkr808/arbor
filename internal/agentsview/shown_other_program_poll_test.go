package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAShownAgentOfAnotherProgramKeepsItsRowThroughAPoll(t *testing.T) {
	for _, c := range otherProgramCases {
		r, _, k := otherProgramRig(t, c)
		key := k.RowKey(c.session)
		r.s.agents.Started = map[string]StartedAgent{c.session: {Role: "builder", Program: k.Program}}
		r.s.labels.byKey = map[string]string{key: "q"}
		r.s.labels.ident = nil
		var p CodexPane
		if k.IsOpenCode() {
			p = r.s.agents.OpenCodePanes[0]
		} else {
			p = r.s.agents.BasicPanes[0]
		}
		p.Name = "arbor"
		msg := ClaudePollMsg{}
		if k.IsOpenCode() {
			msg.OpenCode = CodexResult{Panes: []CodexPane{p}}
		} else {
			msg.Basic = CodexResult{Panes: []CodexPane{p}}
		}
		applyShown(&msg, map[string]string{c.pane: c.session})
		r.s.agents.OpenCodePanes, r.s.agents.BasicPanes = msg.OpenCode.Panes, msg.Basic.Panes
		var row Row
		found := false
		for _, rw := range r.s.AgentRows() {
			if rw.TmuxName == c.session || rw.TmuxName == "arbor" && rw.Key != programs.ClaudeKey("s1") {
				row, found = rw, true
			}
		}
		if !found || row.Key != key || row.Name != c.session || row.Runtime != k.Runtime {
			t.Errorf("%s: the shown agent's row is %+v (found %v), want key %q named %q", k.Name, row, found, key, c.session)
			continue
		}
		if got := r.s.IdentityOf(row); got != "builder" {
			t.Errorf("%s: identity %q", k.Name, got)
		}
		if got := r.s.LabelOf(row.Key); got != "q" {
			t.Errorf("%s: label %q", k.Name, got)
		}
	}
}

func TestEscAndTheShownBorderFindAShownAgentOfAnotherProgram(t *testing.T) {
	for _, c := range otherProgramCases {
		r, fs, k := otherProgramRig(t, c)
		fs.origins = map[string]string{c.pane: c.session}
		row, ok := r.s.shownRow()
		if !ok || row.TmuxName != c.session {
			t.Errorf("%s: the shown row is %+v (%v)", k.Name, row, ok)
			continue
		}
		r.s.refreshBorder(labelled{row: row, local: true})
		if len(fs.labels) != 1 {
			t.Errorf("%s: a relabel drew %d border labels", k.Name, len(fs.labels))
		}
	}
}
