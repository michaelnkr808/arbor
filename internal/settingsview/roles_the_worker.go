package settingsview

import (
	"errors"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type WorkerFiles interface {
	CreateWorker() error
	SetWorkerPlace(file string, own bool) (notice string, err error)
	TurnIntoWorker(file string) (notice string, err error)
}

const (
	workerOn      = "on"
	workerOff     = "off"
	inPlaceYes    = "yes"
	inPlaceNo     = "no"
	inPlaceHint   = "yes: helpers your agents start are this Worker, where the program can take it | no: each program uses its own helper"
	runningNotice = "Agents that are running keep the worker they started with until they are started again"
	turnHint      = "This file is not the one Worker yet, which can take the place of each program's own helper. t turns it into that, and shows what would change first."
)

func (t *rolesTab) worker() (workspace.Role, bool) { return workspace.WorkerOf(t.roles) }

func (t *rolesTab) isTheWorker(r workspace.Role) bool {
	w, ok := t.worker()
	return ok && w.File == r.File && r.HasPlaceLine()
}

func (t *rolesTab) canTurn(r workspace.Role) bool {
	w, ok := t.worker()
	return ok && t.canMakeWorker && w.File == r.File && !r.HasPlaceLine()
}

func onWord(r workspace.Role) string {
	if r.TakesPlace() {
		return workerOn
	}
	return workerOff
}

func workerFormKeys() []string {
	keys := []string{"name", workspace.ReplacesKey, workspace.WhenKey}
	for _, id := range workspace.RoleBackends() {
		k := programs.ByID(id)
		if !k.Has(programs.WorkerHelpers) {
			continue
		}
		keys = append(keys, "model."+id)
		if k.Has(programs.Effort) && len(workspace.EffortLevels(id)) > 0 {
			keys = append(keys, "effort."+id)
		}
	}
	return append(keys, "prompt_file")
}

func fieldOf(r workspace.Role, key string) (on workspace.Role, field string) {
	field, program, perProgram := strings.Cut(key, ".")
	if !perProgram {
		return r, key
	}
	return r.WorkerOn(program), field
}

func fieldLabel(key string) string {
	field, program, perProgram := strings.Cut(key, ".")
	switch {
	case perProgram:
		return programs.ByID(program).Name + " " + field
	case key == workspace.ReplacesKey:
		return "in place of each program's own"
	}
	return key
}

func (s *State) workerFormLines(r workspace.Role, userHome string) []ui.PageLine {
	tab := &s.page.roles
	keys := workerFormKeys()
	at := common.ClampTo(tab.formRow, len(keys))
	var lines []ui.PageLine
	for i, key := range keys {
		if key == "prompt_file" {
			lines = append(lines, keepsLines()...)
		}
		on, field := fieldOf(r, key)
		value := orWord(roleFieldValue(on, field), "not set")
		if field == "prompt_file" {
			value = common.DisplayPath(value, userHome)
		}
		lines = append(lines, formLine(i == at, fieldLabel(key), common.CleanLine(value, 60)))
	}
	on, field := fieldOf(r, keys[at])
	return append(lines, ui.PageLine{}, ui.PageLine{Label: "allowed:", Text: roleHint(on, field), Style: ui.PageDim})
}

func keepsLines() []ui.PageLine {
	var lines []ui.PageLine
	for _, id := range workspace.RoleBackends() {
		if k := programs.ByID(id); !k.Has(programs.WorkerHelpers) {
			lines = append(lines, ui.PageLine{Text: "  " + k.Name + " keeps its own: " + k.Launch().Helpers.KeepsBrief, Style: ui.PageDim})
		}
	}
	return lines
}

func theWorkerLines(answers workspace.HelperAnswers, r workspace.Role, userHome string) []ui.PageLine {
	state := "Off: each program uses its own helper"
	if r.TakesPlace() {
		state = "On: in place of each program's own helper"
	}
	lines := []ui.PageLine{{}, {Text: state}, {}}
	show := func(path string) string { return common.CleanLine(common.DisplayPath(path, userHome), 200) }
	for _, id := range workspace.RoleBackends() {
		lines = append(lines, ui.PageLine{Label: programs.ByID(id).Name + ":", Text: workspace.PlaceLine(answers, r, id, show)})
	}
	return append(lines, ui.PageLine{}, ui.PageLine{Label: "When:", Text: common.CleanLine(r.When, workspace.MaxWhen)})
}

func noWorkerLines() []ui.PageLine {
	return []ui.PageLine{
		{Text: workspace.WorkerName, Style: ui.PageHead},
		{},
		{Text: "Off: each program uses its own helper"},
		{Text: "There is no file for the Worker. ↵ makes it, still off."},
	}
}

func (s *State) makeWorker(h Host) {
	tab := &s.page.roles
	files, ok := h.Workspace().(WorkerFiles)
	if !ok {
		return
	}
	if err := files.CreateWorker(); err != nil {
		tab.message = notMade(err, "worker.md", workspace.WorkerName)
		return
	}
	s.reloadRoles(h, "")
	if w, ok := tab.worker(); ok {
		s.reloadRoles(h, w.File)
		tab.mode, tab.formRow = RoleForm, 0
	}
}

func (s *State) turnQuestion(r workspace.Role) string {
	return "Turn " + common.CleanLine(r.Name, 30) + " into the one Worker? In " + common.CleanLine(r.File, 40) + ": " + strings.Join(r.TurnChanges(), "; ") +
		". The rest stays as you wrote it, and a copy goes to backups/identities. It is off until you turn it on. y/n"
}

func (s *State) answerTurn(h Host, yes bool) {
	tab := &s.page.roles
	tab.mode = RoleList
	files, ok := h.Workspace().(WorkerFiles)
	sel := s.SelectedRole()
	if !yes || !ok || sel.Role == nil {
		return
	}
	file := sel.Role.File
	notice, err := files.TurnIntoWorker(file)
	if err != nil {
		tab.message = "Not changed: " + err.Error()
		return
	}
	s.reloadRoles(h, file)
	h.Notice(orWord(notice, "This is the Worker now, and it is off. ↵ opens its form"))
}

func (s *State) saveField(h Host, r workspace.Role, key, value string) (notice string, err error) {
	files, ok := h.Workspace().(WorkerFiles)
	if key != workspace.ReplacesKey || !ok {
		return h.Workspace().SetRoleField(r.File, key, value)
	}
	return files.SetWorkerPlace(r.File, value == inPlaceYes)
}

func (s *State) savedWords(was workspace.Role, key, value string) string {
	tab := &s.page.roles
	words := "Saved " + fieldLabel(key)
	if key == workspace.ReplacesKey {
		words = "The Worker is " + workerOff
		if value == inPlaceYes {
			words = "The Worker is " + workerOn
		}
	}
	now, ok := tab.worker()
	if tab.toldRunning || !ok || now.File != was.File || !was.TakesPlace() && !now.TakesPlace() {
		return words
	}
	tab.toldRunning = true
	return words + ". " + runningNotice
}

func notMade(err error, file, name string) string {
	switch {
	case errors.Is(err, workspace.ErrRoleExists):
		return file + " already exists. Pick another name"
	case errors.Is(err, workspace.ErrRoleNameTaken):
		return nameTaken(err, name)
	}
	return "Could not make " + file + ": " + err.Error()
}

func workerFirst(entries []roleEntry, root map[int]int, at int) {
	slices.SortStableFunc(entries, func(a, b roleEntry) int {
		switch first, second := root[a.idx] == at, root[b.idx] == at; {
		case first == second:
			return 0
		case first:
			return -1
		}
		return 1
	})
}
