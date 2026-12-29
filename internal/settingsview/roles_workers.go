package settingsview

import (
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type HelperHost interface {
	HelperAnswers() workspace.HelperAnswers
}

func helperAnswers(h Host) workspace.HelperAnswers {
	if a, ok := h.(HelperHost); ok {
		return a.HelperAnswers()
	}
	return workspace.HelperAnswers{}
}

func workerLines(answers workspace.HelperAnswers, r workspace.Role) []ui.PageLine {
	lines := []ui.PageLine{{Label: "When:", Text: common.CleanLine(r.When, workspace.MaxWhen)}}
	if calls := workspace.HelperCalls(answers, r); calls != "" {
		label := "As a subagent:"
		if r.TakesPlace() {
			label = "In place of:"
		}
		lines = append(lines, ui.PageLine{Label: label, Text: calls})
	}
	for _, gap := range workspace.HelperGaps(answers, r) {
		lines = append(lines, ui.PageLine{Text: gap, Style: ui.PageDim})
	}
	if r.Backend == "" {
		return lines
	}
	if line := r.NotUsedLine(r.Backend); line != "" {
		lines = append(lines, ui.PageLine{Label: "Not used:", Text: line})
	}
	if r.Model != "" || r.Effort != "" {
		lines = append(lines, ui.PageLine{Text: "Its model and effort are for " + common.BackendName(r.Backend) + ": on another program they are not used, unless the file has a line for it (model.PROGRAM, effort.PROGRAM)", Style: ui.PageDim})
	}
	return lines
}

func (s *State) formKeys() []string {
	if sel := s.SelectedRole(); sel.Role != nil {
		if s.page.roles.isTheWorker(*sel.Role) {
			return workerFormKeys()
		}
		return workspace.FieldKeysOf(sel.Role.Kind)
	}
	return workspace.RoleFieldKeys()
}
