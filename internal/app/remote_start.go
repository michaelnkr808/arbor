package app

import (
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

type remotePicker struct {
	choices *machines.ActStartChoices
	program int
	model   string
	effort  string
	cursor  int
	note    string
}

const remoteStartLines = 4

func remoteStartRow(row agentsview.Row) bool {
	r := row.Remote
	return r != nil && r.ID != "" && r.Fold == ""
}

func (m *Model) remoteStartAsk(row agentsview.Row) tea.Cmd {
	where := common.CleanLine(row.Remote.Machine, 30)
	if m.remote.busy {
		m.notice = "Still waiting for " + where + "'s answer"
		return nil
	}
	mach, why := m.remoteMachine(row.Remote.Machine)
	if why != "" {
		m.notice = why
		return nil
	}
	project := common.CleanLine(row.Remote.Project, 40)
	if project == "" {
		project = "that project"
	}
	m.remote.shut()
	m.remote.machine, m.remote.id, m.remote.pane, m.remote.name, m.remote.key = row.Remote.Machine, row.Remote.ID, row.Remote.Pane, project, row.Key
	m.notice = "Asking " + common.CleanLine(mach.Name, 30) + " what can start in " + project + "…"
	return m.remoteSend(mach, machines.ActRequest{Act: machines.ActChoices})
}

func (m *Model) remoteStartOpen(where string, c *machines.ActStartChoices) tea.Cmd {
	if !m.remoteStillPicked() {
		m.notice = "What can start on " + where + " came after the cursor moved; press c again"
		return nil
	}
	if len(c.Programs) == 0 {
		m.notice = "On " + where + ": no agent program can start there"
		return nil
	}
	s := &m.remote
	s.shut()
	s.mode = remoteStart
	p := remotePicker{choices: c}
	p.program = slices.IndexFunc(c.Programs, func(x machines.ActProgram) bool { return x.Word == c.Opening && x.Refusal == "" })
	if p.program < 0 {
		p.program = max(0, slices.IndexFunc(c.Programs, func(x machines.ActProgram) bool { return x.Refusal == "" }))
	}
	p.load()
	s.picker = p
	m.notice = ""
	return nil
}

func (p *remotePicker) prog() machines.ActProgram { return p.choices.Programs[p.program] }

func (p *remotePicker) load() {
	x := p.prog()
	p.model, p.effort, p.note = x.Model, x.Effort, x.Refusal
	p.fit()
}

func (p *remotePicker) models() []machines.ActLine {
	var out []machines.ActLine
	for _, l := range p.prog().Models {
		if !l.Dim && !l.Other {
			out = append(out, l)
		}
	}
	return out
}

func (p *remotePicker) levels() []machines.ActLine {
	x := p.prog()
	lines, ok := x.Efforts[p.model]
	if !ok {
		lines = x.Other
	}
	var out []machines.ActLine
	for _, l := range lines {
		if !l.Dim && !l.Other {
			out = append(out, l)
		}
	}
	return out
}

func (p *remotePicker) fit() {
	if p.effort == "" || p.prog().Refusal != "" {
		return
	}
	if slices.ContainsFunc(p.levels(), func(l machines.ActLine) bool { return l.Value == p.effort }) {
		return
	}
	p.note = p.modelShown() + " doesn't take " + p.effort + " there, so Effort is back to default"
	p.effort = ""
}

func next(lines []machines.ActLine, value string) string {
	if len(lines) == 0 {
		return value
	}
	at := slices.IndexFunc(lines, func(l machines.ActLine) bool { return l.Value == value })
	return lines[(at+1)%len(lines)].Value
}

func (p *remotePicker) modelShown() string {
	for _, l := range p.prog().Models {
		if !l.Other && !l.Dim && l.Value == p.model {
			return common.CleanLine(l.Name, 40)
		}
	}
	if p.model == "" {
		return "default"
	}
	return common.CleanLine(p.model, 40)
}

func (p *remotePicker) modelDetail() string {
	for _, l := range p.prog().Models {
		if !l.Other && !l.Dim && l.Value == p.model {
			return common.CleanLine(l.Detail, 40)
		}
	}
	return ""
}

func (p *remotePicker) effortShown() string {
	if p.effort == "" {
		return "default"
	}
	return common.CleanLine(p.effort, 20)
}

func (m *Model) remoteStartKey(msg tea.KeyMsg) tea.Cmd {
	s := &m.remote
	p := &s.picker
	switch msg.String() {
	case "esc":
		s.shut()
		m.notice = "Nothing started"
		return nil
	case "j", "down":
		p.cursor = min(p.cursor+1, remoteStartLines-1)
		return nil
	case "k", "up":
		p.cursor = max(p.cursor-1, 0)
		return nil
	case "enter":
	default:
		return nil
	}
	if msg.Paste {
		m.notice = "Not started: that Enter came in a paste. Press it yourself"
		return nil
	}
	p.note = ""
	switch p.cursor {
	case 1:
		p.program = (p.program + 1) % len(p.choices.Programs)
		p.load()
		return nil
	case 2:
		p.model = next(p.models(), p.model)
		p.fit()
		return nil
	case 3:
		p.effort = next(p.levels(), p.effort)
		return nil
	}
	x := p.prog()
	if x.Refusal != "" {
		p.note = x.Refusal
		return nil
	}
	if s.busy {
		m.notice = "Still waiting for " + common.CleanLine(s.machine, 30) + "'s answer"
		return nil
	}
	mach, why := m.remoteMachine(s.machine)
	if why != "" {
		s.shut()
		m.notice = "Not started: " + why
		return nil
	}
	req := machines.ActRequest{Act: machines.ActStart, Program: x.Word, Model: p.model, Effort: p.effort}
	name := common.CleanLine(x.Name, 30)
	s.shut()
	m.notice = "Asking " + common.CleanLine(mach.Name, 30) + " to start " + name + " in " + s.name + "…"
	return m.remoteSend(mach, req)
}

func (m *Model) remoteStartLines(width int) []string {
	s := &m.remote
	p := &s.picker
	if p.choices == nil {
		return nil
	}
	where := common.CleanLine(s.machine, 20)
	x := p.prog()
	kind := programs.ByID(programs.IDClaudeCode)
	if x.Word != "" {
		kind = programs.ByProgram(x.Word)
	}
	start := "Start " + common.CleanLine(x.Name, 30) + " · " + p.modelShown()
	if p.effort != "" {
		start += " · " + p.effortShown()
	}
	if p.choices.Where != "" {
		start += " · " + common.CleanLine(p.choices.Where, 30)
	}
	if x.NoAsk {
		start += " · does not ask"
	}
	if x.Perms == "Permissions: skip" || x.Perms == "" && p.choices.Skip && kind.Launch().SkipFlag != "" {
		const words = "skip perms"
		start = ui.CutBefore(start+" · ", words, width-2) + words
	}
	program := "Program: " + common.CleanLine(x.Name, 30)
	if x.Refusal != "" {
		program += " · can't start"
	}
	model := "Model: " + p.modelShown()
	if d := p.modelDetail(); d != "" {
		model += "  " + d
	}
	items := []string{start, program, model, "Effort: " + p.effortShown()}
	lines := []string{"Start an agent on " + where + " in " + common.CleanLine(s.name, max(8, min(40, width-30))) + " (↵ starts or changes a line, Esc cancels):"}
	for i, it := range items {
		mark := "  "
		if i == p.cursor {
			mark = "▶ "
		}
		lines = append(lines, mark+it)
	}
	perms := "Permissions: " + kind.PermissionWord(p.choices.Skip)
	if x.Perms != "" {
		perms = common.CleanLine(x.Perms, 80)
	}
	if d := common.CleanLine(x.PermsDetail, 40); d != "" {
		perms += "  " + d
	}
	lines = append(lines, "  "+perms+" (set on "+where+")")
	if x.Warning != "" {
		lines = append(lines, common.CleanLine(x.Warning, 200))
	}
	if p.note != "" {
		lines = append(lines, common.CleanLine(p.note, 200))
	}
	return lines
}
