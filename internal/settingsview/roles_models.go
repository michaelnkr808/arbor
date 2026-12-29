package settingsview

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type RoleModel struct{ Value, Name, Detail string }

type RoleLists struct {
	Models       []RoleModel
	Efforts      map[string][]string
	OtherEfforts []string
	Status       string
}

type RoleListsHost interface {
	RoleLists(k programs.Kind) func() RoleLists
}

type RoleListsMsg struct {
	ID    string
	Lists RoleLists
}

func listedProgram(r workspace.Role) (programs.Kind, bool) {
	k := programs.ByID(r.Backend)
	_, listed := k.ModelCatalog()
	return k, listed
}

func (s *State) readRoleLists(h Host, r workspace.Role) tea.Cmd {
	tab := &s.page.roles
	k, listed := listedProgram(r)
	host, ok := h.(RoleListsHost)
	if !listed || !ok || tab.reading[k.ID] {
		return nil
	}
	if tab.reading == nil {
		tab.reading, tab.lists = map[string]bool{}, map[string]RoleLists{}
	}
	tab.reading[k.ID] = true
	read := host.RoleLists(k)
	return func() tea.Msg { return RoleListsMsg{ID: k.ID, Lists: read()} }
}

func (s *State) handleRoleLists(msg RoleListsMsg) {
	tab := &s.page.roles
	delete(tab.reading, msg.ID)
	tab.lists[msg.ID] = msg.Lists
	sel := s.SelectedRole()
	if tab.mode != RolePick || sel.Role == nil {
		return
	}
	r, field := fieldOf(*sel.Role, tab.editKey)
	if programs.ByID(r.Backend).ID != msg.ID || field != "model" && field != "effort" {
		return
	}
	keep := tab.choices[common.ClampTo(tab.pickAt, len(tab.choices))]
	tab.choices = s.fieldChoices(r, field)
	tab.pickAt = max(0, slices.Index(tab.choices, keep))
}

func (s *State) fieldChoices(r workspace.Role, key string) []string {
	lists, read := s.page.roles.lists[r.Backend]
	out := pickChoices(r, key)
	switch {
	case !read:
		return out
	case key == "model" && len(lists.Models) > 0:
		out = []string{noneChoice}
		for _, m := range lists.Models {
			out = append(out, m.Value)
		}
		if r.Model != "" && !slices.Contains(out, r.Model) {
			out = append(out, r.Model)
		}
		return append(out, typeChoice)
	case key == "effort":
		levels, known := lists.Efforts[r.Model]
		if !known {
			levels = lists.OtherEfforts
		}
		out = append([]string{noneChoice}, levels...)
		if r.Effort != "" && !slices.Contains(out, r.Effort) {
			out = append(out, r.Effort)
		}
	}
	return out
}

func effortChoices(r workspace.Role) []string {
	if r.Backend == "" {
		return nil
	}
	return workspace.EffortLevels(r.Backend)
}

func (s *State) listedChoice(r workspace.Role, choice string) (RoleModel, bool) {
	models := s.page.roles.lists[r.Backend].Models
	at := slices.IndexFunc(models, func(m RoleModel) bool { return m.Value == choice })
	if at < 0 {
		return RoleModel{}, false
	}
	return models[at], true
}

func (s *State) listsNote(r workspace.Role, key string) string {
	tab := &s.page.roles
	k, listed := listedProgram(r)
	switch {
	case key != "model" && key != "effort" || r.Backend == "":
		return ""
	case key == "effort" && len(effortChoices(r)) == 0:
		return k.Lacks(programs.Effort)
	case !listed:
		return ""
	case tab.reading[k.ID]:
		return "loading " + k.Name + "'s models…"
	case key == "effort" && k.Launch().ListedEfforts && r.Model == "":
		return k.Name + " takes an effort as part of its model's name: set the model first"
	case key == "effort" && k.Launch().EffortNote != "":
		return k.Launch().EffortNote
	}
	return tab.lists[k.ID].Status
}

func roleHint(r workspace.Role, key string) string {
	if r.Backend == "" && (r.Kind == workspace.RoleAgent || r.Kind == workspace.RoleWorker) && (key == "model" || key == "effort") {
		return "one line for each program, in the file (e): " + key + ".codex, " + key + ".grok and so on"
	}
	if key == workspace.ReplacesKey {
		return inPlaceHint
	}
	if key == "effort" {
		levels := effortChoices(r)
		if len(levels) == 0 {
			return "nothing: " + programs.ByID(r.Backend).Lacks(programs.Effort)
		}
		return "(none) | " + strings.Join(levels, " | ")
	}
	return roleHints[key]
}

func programLines(r workspace.Role) []ui.PageLine {
	var lines []ui.PageLine
	for _, id := range workspace.RoleBackends() {
		var parts []string
		if v := r.Models[id]; v != "" {
			parts = append(parts, common.CleanLine(workspace.OneLevelModel(id, v, r.Efforts[id]), 60))
		}
		if v := r.Efforts[id]; v != "" {
			parts = append(parts, common.CleanLine(v, 20)+" effort")
		}
		if len(parts) > 0 {
			lines = append(lines, ui.PageLine{Label: "On " + programs.ByID(id).Name + ":", Text: strings.Join(parts, " · ")})
		}
	}
	return lines
}
