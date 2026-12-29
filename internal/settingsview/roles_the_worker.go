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
	CreateWorker() (name string, taken, err error)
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

func (t *rolesTab) worker() (workspace.Role, bool) {
	r, ok := workspace.AtWorkerFile(t.roles)
	return r, ok && (r.IsTheWorker() || r.Kind == workspace.RoleHeadless)
}

func (t *rolesTab) otherKind() (workspace.Role, bool) {
	r, found := workspace.AtWorkerFile(t.roles)
	_, can := t.worker()
	return r, found && !can
}

func (t *rolesTab) isTheWorker(r workspace.Role) bool { return r.IsTheWorker() && r.HasPlaceLine() }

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

func (s *State) workerFormLines(answers workspace.HelperAnswers, r workspace.Role, userHome string) []ui.PageLine {
	tab := &s.page.roles
	keys := workerFormKeys()
	at := common.ClampTo(tab.formRow, len(keys))
	var lines []ui.PageLine
	program := ""
	for i, key := range keys {
		if key == "prompt_file" {
			lines = append(lines, keepsLines()...)
		}
		if _, id, _ := strings.Cut(key, "."); id != "" && id != program {
			program = id
			lines = append(lines, ui.PageLine{Text: "  " + programs.ByID(id).Name + ": " + workspace.PlaceLine(answers, tab.roles, r, id, shownPath(userHome)), Style: ui.PageDim})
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

func offWords(roles []workspace.Role, r workspace.Role) string {
	if workspace.OtherTakesPlace(roles, r) {
		return "Off: no agent is handed this Worker"
	}
	return "Off: each program uses its own helper"
}

func shownPath(userHome string) func(path string) string {
	return func(path string) string { return common.CleanLine(common.DisplayPath(path, userHome), 200) }
}

func theWorkerLines(answers workspace.HelperAnswers, roles []workspace.Role, r workspace.Role, userHome string) []ui.PageLine {
	state := offWords(roles, r)
	if r.TakesPlace() {
		state = "On: in place of each program's own helper"
	}
	lines := []ui.PageLine{{}, {Text: state}, {}}
	show := shownPath(userHome)
	for _, id := range workspace.RoleBackends() {
		lines = append(lines, ui.PageLine{Label: programs.ByID(id).Name + ":", Text: workspace.PlaceLine(answers, roles, r, id, show), Vital: true})
	}
	return append(lines, ui.PageLine{}, ui.PageLine{Label: "When:", Text: common.CleanLine(r.When, workspace.MaxWhen)})
}

func (t *rolesTab) noWorkerPane() (lines []ui.PageLine, key string) {
	lines = []ui.PageLine{{Text: workspace.WorkerName, Style: ui.PageHead}, {}, {Text: offWords(t.roles, workspace.Role{})}}
	other, ok := t.otherKind()
	if !ok {
		return append(lines, ui.PageLine{Text: "There is no file for the Worker. ↵ makes it, still off."}), "↵ make it"
	}
	return append(lines,
		ui.PageLine{Text: "Your " + common.CleanLine(other.File, 40) + " is an identity of kind " + string(other.Kind) + ", so it can't be the Worker that agents are handed."},
		ui.PageLine{Text: "t makes it the Worker, and shows what would change first. To keep it as it is too, make a variant of it before that (v on its own row)."}), "t make it the Worker"
}

func (t *rolesTab) toTurn(sel RoleRow) (workspace.Role, bool) {
	if sel.NoWorker {
		other, ok := t.otherKind()
		return other, ok && t.canMakeWorker
	}
	if sel.Role == nil {
		return workspace.Role{}, false
	}
	return *sel.Role, t.canTurn(*sel.Role)
}

func (s *State) makeWorker(h Host) {
	tab := &s.page.roles
	files, ok := h.Workspace().(WorkerFiles)
	if !ok {
		return
	}
	name, taken, err := files.CreateWorker()
	if err != nil {
		tab.message = notMade(err, "worker.md", name)
		if held := (workspace.WorkerHeldError{}); errors.As(err, &held) {
			agent := common.CleanLine(held.Agent, 40)
			tab.message = "Not made: the agent " + agent + " still has the identity " + common.CleanLine(held.Held, 40) + " on its record and would get this file. Give " + agent + " another identity (" + giveAnother + "), then press ↵ again"
		}
		return
	}
	s.reloadRoles(h, "")
	if w, ok := tab.worker(); ok {
		s.reloadRoles(h, w.File)
		tab.mode, tab.formRow = RoleForm, 0
	}
	if taken != nil {
		why, _ := nameWhy(taken, workspace.WorkerName)
		h.Notice("The Worker is called " + name + " here. " + why)
	}
}

const (
	turnAsk       = "Change it? y/n"
	turnHeadRoom  = 16
	copyOffNotice = " It is off too: no agent is handed it until you take its replaces line out."
)

func turnLines(r workspace.Role, height int) []ui.PageLine {
	file := common.CleanLine(r.File, 40)
	var lines []ui.PageLine
	if height >= turnHeadRoom {
		lines = append(lines, ui.PageLine{Text: "Turn " + file + " into the one Worker", Style: ui.PageHead}, ui.PageLine{})
	}
	for _, change := range r.TurnChanges() {
		lines = append(lines, ui.PageLine{Text: change})
	}
	return append(lines, ui.PageLine{}, ui.PageLine{Text: "The rest of " + file + " stays as you wrote it, and a copy goes to backups/identities. It is off until you turn it on.", Style: ui.PageDim})
}

func (s *State) answerTurn(h Host, yes bool) {
	tab := &s.page.roles
	tab.mode = RoleList
	files, ok := h.Workspace().(WorkerFiles)
	r, can := tab.toTurn(s.SelectedRole())
	if !yes || !ok || !can {
		return
	}
	notice, err := files.TurnIntoWorker(r.File)
	if err != nil {
		tab.message = "Not changed: " + err.Error()
		return
	}
	s.reloadRoles(h, r.File)
	h.Notice(orWord(notice, "This is the Worker now, and it is off. ↵ opens its form"))
}

func fileValue(key, value string) string {
	switch {
	case key != workspace.ReplacesKey:
		return value
	case value == inPlaceYes:
		return workspace.ReplacesOwn
	}
	return workspace.ReplacesOff
}

func (s *State) savedWords(was workspace.Role, key, value string) string {
	words := "Saved " + fieldLabel(key)
	if key == workspace.ReplacesKey {
		words = "The Worker is " + workerOff
		if value == inPlaceYes {
			words = "The Worker is " + workerOn
		}
	}
	if s.page.roles.tellRunning(was) {
		words += ". " + runningNotice
	}
	return words
}

func (t *rolesTab) tellRunning(was workspace.Role) bool {
	now, ok := t.worker()
	if t.toldRunning || !ok || now.File != was.File || !was.TakesPlace() && !now.TakesPlace() {
		return false
	}
	t.toldRunning = true
	return true
}

const workerTextLimit = 128 << 10

func (s *State) workerText(h Host) string {
	r, ok := s.page.roles.worker()
	if !ok {
		return ""
	}
	text := common.ReadHead(h.Workspace().RolePath(r.File), workerTextLimit)
	if r.PromptFile != "" {
		text += common.ReadHead(common.ExpandHome(r.PromptFile, h.UserHome()), workerTextLimit)
	}
	return text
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
