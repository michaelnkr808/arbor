package agentsview

import (
	"maps"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
)

type UnsentText struct {
	To, Project, Text string
	Going, Changed    bool
	Notes             int
}

func (m *State) UnsentTexts(withNotes bool) []UnsentText {
	a := &m.agents.Answer
	pr, sending := &a.Project, m.agents.Notes.sending
	var out []UnsentText
	add := func(t UnsentText) {
		if strings.TrimSpace(t.Text) != "" {
			out = append(out, t)
		}
	}
	name := func(who answerTarget) string { return common.CleanLine(who.shownName(), common.MaxTitleRunes) }
	inRun := func(text string) bool { return pr.run != nil && pr.run.text == text }
	for _, k := range m.keptReplies() {
		add(UnsentText{To: name(k.Who), Text: k.Text})
	}
	if k := a.Sending; k != nil && !inRun(k.Text) && !(withNotes && sending != nil && sending.Typing) {
		add(UnsentText{To: name(k.Who), Text: k.Text, Going: true})
	}
	for _, s := range a.Held.saves {
		text, going := s.unsaved()
		if !inRun(text) && !(sending != nil && sending.Held && sending.Text == s.text) {
			add(UnsentText{To: name(s.who), Text: text, Going: going})
		}
	}
	for _, k := range pr.kept {
		add(UnsentText{Project: k.id, Text: k.text})
	}
	switch {
	case pr.scanning:
		add(UnsentText{Project: pr.id, Text: pr.text})
	case pr.ask != nil:
		add(UnsentText{Project: pr.ask.id, Text: pr.ask.text})
	}
	if pr.run != nil {
		add(UnsentText{Project: pr.run.id, Text: pr.run.text, Going: true})
	}
	if box := &a.Reply; box.Open {
		t := UnsentText{To: name(box.Who), Text: box.Input.Value()}
		if box.Project != "" {
			t.To, t.Project = "", pr.id
		}
		if box.Hold == holdEdit && box.HoldWas != "" {
			if strings.TrimSpace(t.Text) == strings.TrimSpace(box.HoldWas) {
				t.Text = ""
			}
			_, e, held := m.heldFor(box.HoldProject, box.Who.Name)
			t.Changed = held && e.ID == box.HoldID
		}
		add(t)
	}
	if withNotes {
		out = append(out, m.unsentNotes()...)
	}
	return out
}

func (m *State) keptReplies() []*keptReply {
	a := &m.agents.Answer
	var out []*keptReply
	for _, k := range slices.Backward(a.allKept()) {
		out = append(out, k)
	}
	for _, name := range slices.Sorted(maps.Keys(a.Project.keptBy)) {
		out = append(out, a.Project.keptBy[name])
	}
	return out
}

func (m *State) unsentNotes() []UnsentText {
	n := &m.agents.Notes
	byOwner := map[string][]*diffNote{}
	for owner, a := range n.All {
		for _, note := range a.Notes {
			if !m.noteIsHeld(owner, note.ID) {
				byOwner[owner] = append(byOwner[owner], note)
			}
		}
	}
	written := func(b noteBox, text string) {
		old := m.noteByID(b.Owner, b.Edit)
		if strings.TrimSpace(text) != "" && (old == nil || strings.TrimSpace(old.Text) != strings.TrimSpace(text)) {
			byOwner[b.Owner] = append(byOwner[b.Owner], &diffNote{Path: b.Path, Mode: b.Mode, Words: b.Words, Lines: b.Lines, Text: text})
		}
	}
	if n.Draft != nil {
		written(n.Draft.Box, n.Draft.Text)
	}
	if n.Box.Open {
		written(n.Box, n.Box.Input.Value())
	}
	var out []UnsentText
	for _, owner := range slices.Sorted(maps.Keys(byOwner)) {
		notes := byOwner[owner]
		out = append(out, UnsentText{To: m.notesAgent(owner), Text: composeNotes(notes, ""), Notes: len(notes),
			Going: n.sending != nil && n.sending.Owner == owner && (n.sending.Typing || n.sending.Held)})
	}
	return out
}

func (m *State) notesAgent(owner string) string {
	if s := m.agents.Notes.sending; s != nil && s.Owner == owner {
		return common.CleanLine(s.Who.shownName(), common.MaxTitleRunes)
	}
	parts := strings.SplitN(owner, "\x00", 3)
	for _, r := range m.agentRowsWith(false) {
		if len(parts) > 1 && !r.Head && r.ProjectID == parts[0] && r.NodeID == parts[1] {
			return common.CleanLine(r.Name, common.MaxTitleRunes)
		}
	}
	for _, p := range m.host.ProjectTrees() {
		if len(parts) > 1 && p.ID == parts[0] {
			if node := p.Tree.Get(parts[1]); node != nil {
				return common.CleanLine(firstText(node.AskedName, node.ClaudeName, node.Title), common.MaxTitleRunes)
			}
		}
	}
	return "an agent"
}
