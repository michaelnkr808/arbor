package settingsview

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func theWorker(t *testing.T) (*State, *answeringHost) {
	t.Helper()
	s, plain := identities(t)
	h := &answeringHost{identityHost: plain}
	if err := os.Remove(h.real.RolePath("worker.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.real.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	s.reloadRoles(h, "worker.md")
	return s, h
}

func workerRow(t *testing.T, s *State) (tag string) {
	t.Helper()
	first := ""
	head := ""
	for _, row := range s.RoleRows() {
		if row.Head != "" {
			head = row.Head
		}
		if head == "Workers" && first == "" {
			first, tag = row.Text, row.Tag
		}
	}
	if first != "Worker" {
		t.Errorf("the first row under Workers is %q", first)
	}
	return tag
}

func setField(t *testing.T, s *State, h Host, key, choice string) {
	t.Helper()
	if s.RoleMode() == RoleList {
		selectRow(t, s, "Worker")
		keysPress(s, h, "enter")
	}
	s.page.roles.formRow = slices.Index(s.formKeys(), key)
	keysPress(s, h, "enter")
	at := slices.Index(s.page.roles.choices, choice)
	if s.RoleMode() != RolePick || at < 0 {
		t.Fatalf("%s: mode %v, choices %v", key, s.RoleMode(), s.page.roles.choices)
	}
	s.page.roles.pickAt = at
	keysPress(s, h, "enter")
}

func TestTheWorkerIsTheFirstRowUnderWorkersAndSaysOnOrOff(t *testing.T) {
	s, h := theWorker(t)
	writeTo(t, h.real.RolePath("a.md"), "---\nname: A first\nkind: worker\nwhen: x\n---\nDo.\n")
	s.reloadRoles(h, "worker.md")
	if tag := workerRow(t, s); tag != "off" {
		t.Errorf("tag %q", tag)
	}
	setField(t, s, h, workspace.ReplacesKey, "yes")
	if tag := workerRow(t, s); tag != "on" {
		t.Errorf("tag %q", tag)
	}
	data, _ := os.ReadFile(h.real.RolePath("worker.md"))
	if !strings.Contains(string(data), "replaces: own\n") || !strings.Contains(string(data), "backend: any\n") || !strings.Contains(string(data), "model.claudecode: sonnet\n") {
		t.Errorf("%s", data)
	}
	setField(t, s, h, workspace.ReplacesKey, "no")
	if tag := workerRow(t, s); tag != "off" {
		t.Errorf("tag %q", tag)
	}
}

func TestTheWorkersFormHasAModelAndEffortForEachProgramThatTakesIt(t *testing.T) {
	s, h := theWorker(t)
	keysPress(s, h, "enter")
	text := detail(s, h)
	if !strings.Contains(text, "in place of each program's own: no") || strings.Contains(text, "backend:") {
		t.Errorf("%s", text)
	}
	for _, id := range workspace.RoleBackends() {
		k := programs.ByID(id)
		takes := k.Has(programs.WorkerHelpers)
		if strings.Contains(text, k.Name+" model:") != takes || strings.Contains(text, k.Name+" effort:") != (takes && k.Has(programs.Effort)) || strings.Contains(text, k.Name+" keeps its own:") == takes {
			t.Errorf("%s:\n%s", k.Name, text)
		}
		if !takes {
			continue
		}
		s.page.roles.formRow = slices.Index(s.formKeys(), "model."+id)
		keysPress(s, h, "enter")
		want := s.fieldChoices(workspace.Role{Backend: id, Model: map[string]string{"claudecode": "sonnet"}[id]}, "model")
		if s.RoleMode() != RolePick || !slices.Equal(s.page.roles.choices, want) || !strings.Contains(detail(s, h), k.Name+" model") {
			t.Errorf("%s: mode %v, choices %v, want %v", id, s.RoleMode(), s.page.roles.choices, want)
		}
		keysPress(s, h, "esc")
	}
	setField(t, s, h, "effort.codex", "high")
	setField(t, s, h, "model.claudecode", "opus")
	s.page.roles.formRow = slices.Index(s.formKeys(), "model.codex")
	keysPress(s, h, "enter")
	s.page.roles.pickAt = len(s.page.roles.choices) - 1
	keysPress(s, h, "enter")
	s.page.roles.input.SetValue("gpt-test")
	keysPress(s, h, "enter")
	if data, _ := os.ReadFile(h.real.RolePath("worker.md")); !strings.Contains(string(data), "model: opus\n") || !strings.Contains(string(data), "effort.codex: high\nmodel.codex: gpt-test\n") {
		t.Errorf("%s", data)
	}
	if text := detail(s, h); !strings.Contains(text, "Codex model: gpt-test") || !strings.Contains(text, "Codex effort: high") || !strings.Contains(text, "Claude Code model: opus") || h.notice != "Saved Codex model" {
		t.Errorf("notice %q\n%s", h.notice, text)
	}
}

func TestSavingSaysOnceThatRunningAgentsKeepTheirWorker(t *testing.T) {
	s, h := theWorker(t)
	setField(t, s, h, "model.claudecode", "opus")
	if strings.Contains(h.notice, runningNotice) {
		t.Errorf("said while no agent has it: %q", h.notice)
	}
	setField(t, s, h, workspace.ReplacesKey, "yes")
	if h.notice != "The Worker is on. "+runningNotice {
		t.Errorf("%q", h.notice)
	}
	setField(t, s, h, "model.claudecode", "haiku")
	if h.notice != "Saved Claude Code model" {
		t.Errorf("%q", h.notice)
	}
}

func TestAnEditedWorkerFileIsOfferedAndChangedOnlyOnYes(t *testing.T) {
	s, h := identities(t)
	path := h.real.RolePath("worker.md")
	before, _ := os.ReadFile(path)
	selectRow(t, s, "Worker")
	if text := detail(s, h); !strings.Contains(text, "t turns it into that") || !strings.Contains(text, "t make it the Worker") {
		t.Errorf("no offer:\n%s", text)
	}
	keysPress(s, h, "t")
	if text := detail(s, h); !strings.Contains(text, "kind: headless becomes kind: worker") || !strings.Contains(text, "y/n") {
		t.Errorf("no question:\n%s", text)
	}
	if !s.QuestionOpen() || !s.CapturesKeys() {
		t.Error("the y/n is not guarded as a question")
	}
	keysPress(s, h, "n")
	if after, _ := os.ReadFile(path); string(after) != string(before) || s.RoleMode() != RoleList {
		t.Errorf("changed without a yes:\n%s", after)
	}
	keysPress(s, h, "t", "y")
	if tag := workerRow(t, s); tag != "off" {
		t.Errorf("tag %q", tag)
	}
	if text := detail(s, h); strings.Contains(text, "t make it the Worker") {
		t.Errorf("offered again:\n%s", text)
	}
	selectRow(t, s, "Lead")
	if keysPress(s, h, "t"); s.RoleMode() != RoleList {
		t.Error("t asks on another identity")
	}
}

func TestTheWorkerRowStaysWhenItsFileIsGoneAndEnterMakesIt(t *testing.T) {
	s, h := theWorker(t)
	keysPress(s, h, "d", "y")
	if tag := workerRow(t, s); tag != "off" {
		t.Errorf("tag %q", tag)
	}
	selectRow(t, s, "Worker")
	if text := detail(s, h); !strings.Contains(text, "There is no file for the Worker") {
		t.Errorf("%s", text)
	}
	keysPress(s, h, "enter")
	if sel := s.SelectedRole(); s.RoleMode() != RoleForm || sel.Role == nil || !sel.Role.IsOff() {
		t.Errorf("mode %v, %+v, %q", s.RoleMode(), sel, s.RoleMessage())
	}
}

func TestTheNarrowestListStillSaysOff(t *testing.T) {
	s, _ := theWorker(t)
	if list := ansi.Strip(s.List(13, 20)); !strings.Contains(list, "Worker  off") {
		t.Errorf("%s", list)
	}
}

func TestTheWorkersPageReadsWellWideAndNarrow(t *testing.T) {
	s, h := theWorker(t)
	pages := map[string]func(){
		"off": func() {},
		"on":  func() { setField(t, s, h, workspace.ReplacesKey, "yes"); keysPress(s, h, "esc") },
	}
	for _, state := range []string{"off", "on"} {
		pages[state]()
		roles, _, _ := h.real.LoadRoles()
		on := map[string]workspace.HelperAnswer{}
		for _, id := range workspace.RoleBackends() {
			on[id] = workspace.HelperAnswer{Calls: map[string]string{"worker.md": "x"}}
		}
		on["codex"] = workspace.HelperAnswer{Kept: []workspace.HelperLeft{{File: "worker.md", Native: []string{"default", "worker"}, Own: h.home + "/.codex/agents/helper.toml"}}}
		h.answers = workspace.NewHelperAnswers(roles, on)
		for _, width := range []int{100, 40} {
			shown := ansi.Strip(s.Detail(h, width, 60))
			for _, line := range strings.Split(shown, "\n") {
				if ansi.StringWidth(line) > width {
					t.Errorf("%s at %d: %q is too wide", state, width, line)
				}
			}
			t.Logf("%s at %d\n%s\n%s", state, width, ansi.Strip(s.List(width, 14)), shown)
			text := strings.Join(strings.Fields(shown), " ")
			for _, id := range workspace.RoleBackends() {
				if !strings.Contains(text, programs.ByID(id).Name+": ") {
					t.Errorf("%s at %d: nothing about %s", state, width, id)
				}
			}
			if own := strings.Contains(text, "Codex: you have your own, and yours is kept: ~/.codex/agents/helper.toml"); own != (state == "on") {
				t.Errorf("%s at %d:\n%s", state, width, shown)
			}
		}
	}
}
