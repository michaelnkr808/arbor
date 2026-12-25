package agentsview

import (
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func (k *keptReply) isFor(t answerTarget, leadID, prefix string) bool {
	return k.Who.Name == t.Name && programs.ByProgram(k.Who.Program).ID == programs.ByProgram(t.Program).ID && k.LeadID == leadID && k.Prefix == prefix
}

func (a *answerState) allKept() []*keptReply {
	all := slices.Clone(a.KeptBefore)
	if a.Kept != nil {
		all = append(all, a.Kept)
	}
	return all
}

func (a *answerState) setKept(all []*keptReply) {
	a.Kept, a.KeptBefore = nil, nil
	if n := len(all); n > 0 {
		a.Kept, a.KeptBefore = all[n-1], all[:n-1]
	}
}

func (a *answerState) keep(k *keptReply) {
	a.projectKept(k.Who.Name)
	all := slices.DeleteFunc(a.allKept(), func(old *keptReply) bool {
		return old.isFor(k.Who, k.LeadID, k.Prefix) && old.Text == k.Text && old.Owed == k.Owed
	})
	a.setKept(append(all, k))
}

func (a *answerState) projectKept(name string) {
	if k := a.Project.keptBy[name]; k != nil {
		delete(a.Project.keptBy, name)
		a.keep(k)
	}
}

func (a *answerState) takeKept(match func(*keptReply) bool) *keptReply {
	all := a.allKept()
	for i := len(all) - 1; i >= 0; i-- {
		if k := all[i]; match(k) {
			a.setKept(slices.Delete(all, i, i+1))
			return k
		}
	}
	return nil
}

func workerPrefix(description string) string {
	return "Re " + common.CleanLine(description, 80) + ": "
}

func (k *keptReply) worker() string {
	return strings.TrimSuffix(strings.TrimPrefix(k.Prefix, "Re "), ": ")
}

func (m *State) workerAsks(leadID, prefix string) bool {
	return leadID != "" && slices.ContainsFunc(m.agents.Crews[leadID].Workers, func(w crew.Worker) bool {
		return w.Report.Status == crew.ReportBlocked && workerPrefix(workerName(w)) == prefix
	})
}

func (m *State) comesBackTo(k *keptReply, t answerTarget, leadID, prefix string) bool {
	if k.isFor(t, leadID, prefix) {
		return true
	}
	return leadID == "" && prefix == "" && k.isFor(t, k.LeadID, k.Prefix) && !m.workerAsks(k.LeadID, k.Prefix)
}

func (m *State) keptFor(t answerTarget, leadID, prefix string) int {
	a := &m.agents.Answer
	n := 0
	for _, k := range a.allKept() {
		if m.comesBackTo(k, t, leadID, prefix) {
			n++
		}
	}
	if k := a.Project.keptBy[t.Name]; k != nil && m.comesBackTo(k, t, leadID, prefix) {
		n++
	}
	return n
}

func (m *State) keptWhere(t answerTarget, leadID, prefix string) (n int, about, on, later string) {
	name := common.CleanLine(t.shownName(), common.MaxTitleRunes)
	if !m.workerAsks(leadID, prefix) {
		return m.keptFor(t, "", ""), "", name, ""
	}
	worker := (&keptReply{Prefix: prefix}).worker()
	return m.keptFor(t, leadID, prefix), " about the worker " + worker, "the worker " + worker, "; once it is not BLOCKED, r on " + name + " does"
}

func (m *State) keptSays(k *keptReply) string {
	n, about, on, later := m.keptWhere(k.Who, k.LeadID, k.Prefix)
	if n > 1 {
		return "Your " + common.Plural(n, "message") + " to " + common.CleanLine(k.Who.shownName(), common.MaxTitleRunes) + about + " are kept: r on " + on + " brings them back, newest first" + later
	}
	return "Your message is kept: r on " + on + " brings it back" + later
}

func (m *State) moreKept(t answerTarget, leadID, prefix string) string {
	name := common.CleanLine(t.shownName(), common.MaxTitleRunes)
	switch n, about, on, later := m.keptWhere(t, leadID, prefix); n {
	case 0:
		return ""
	case 1:
		return ". Another message to " + name + about + " is kept: r on " + on + " brings it back" + later
	default:
		return ". " + common.Plural(n, "more message") + " to " + name + about + " are kept: r on " + on + " brings them back, newest first" + later
	}
}

func (m *State) bringBack(t answerTarget, leadID, prefix string) {
	a := &m.agents.Answer
	name := common.CleanLine(t.shownName(), common.MaxTitleRunes)
	k := a.takeKept(func(k *keptReply) bool { return m.comesBackTo(k, t, leadID, prefix) })
	if k == nil {
		for _, old := range slices.Backward(a.allKept()) {
			switch {
			case old.Who.Name != t.Name:
				continue
			case programs.ByProgram(old.Who.Program).ID != programs.ByProgram(t.Program).ID:
				m.host.SetNotice("Your message to the " + programs.ByProgram(old.Who.Program).Name + " agent that was " + name + " before stays kept, not for this one: quitting Arbor puts it in a file")
			case leadID == "" && m.workerAsks(old.LeadID, old.Prefix):
				m.host.SetNotice(m.keptSays(old))
			default:
				continue
			}
			return
		}
		return
	}
	text, said := k.Text, "Your message is back in the box"
	if k.Prefix != prefix {
		text = k.Prefix + text
		said = "Your message for the worker " + k.worker() + ", not BLOCKED any more, is back in the box, to " + name
	}
	a.Reply.Input.SetValue(text)
	if n := m.keptFor(t, leadID, prefix); n > 0 {
		said += "; " + common.Plural(n, "more message") + " to " + name + map[bool]string{true: " is", false: " are"}[n == 1] + " kept, r again after this one"
	}
	m.host.SetNotice(said)
}

func (m *State) keepBox() {
	box := &m.agents.Answer.Reply
	text := box.Input.Value()
	if box.Project != "" {
		m.keepProjectText(box.Project, strings.TrimSpace(text))
		m.closeProjectBox()
		return
	}
	k := &keptReply{Who: box.Who, LeadID: box.LeadID, Prefix: box.Prefix, Text: text, ColdWarned: box.ColdWarned}
	if box.HoldOwed != nil {
		k.Owed = box.HoldOwed.Token
	}
	typed, was := strings.TrimSpace(text), strings.TrimSpace(box.HoldWas)
	m.closeReply()
	if typed == "" || typed == was {
		return
	}
	m.agents.Answer.keep(k)
	m.host.SetNotice("Nothing sent: the cursor is not on " + common.CleanLine(k.Who.shownName(), common.MaxTitleRunes) + " any more. " + m.keptSays(k))
}
