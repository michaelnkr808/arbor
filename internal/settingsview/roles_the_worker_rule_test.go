package settingsview

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func firstWorker(t *testing.T, s *State) (name, tag string) {
	t.Helper()
	under := false
	for _, row := range s.RoleRows() {
		if row.Head != "" {
			under = row.Head == "Workers"
		}
		if under {
			return row.Text, row.Tag
		}
	}
	return "", ""
}

func onNoWorkerRow(t *testing.T, s *State) {
	t.Helper()
	at := slices.IndexFunc(s.page.roles.entries(), func(e roleEntry) bool { return e.kind == entryNoWorker })
	if at < 0 {
		t.Fatal("no row to make the Worker")
	}
	s.page.cursors[TabRoles] = at
}

func answerAsHanded(t *testing.T, h *answeringHost) {
	t.Helper()
	roles, _, _ := h.real.LoadRoles()
	on := map[string]workspace.HelperAnswer{}
	for _, id := range workspace.RoleBackends() {
		calls := map[string]string{}
		use, left := h.real.HelperWorkers(id, h.home)
		for _, u := range use {
			calls[u.File] = strings.Join(u.Called(), " and ")
		}
		on[id] = workspace.HelperAnswer{Calls: calls, Kept: left}
	}
	h.answers = workspace.NewHelperAnswers(roles, on)
}

func TestARenamedWorkerStaysTheWorkerOnThePageAndInTheHandover(t *testing.T) {
	for _, key := range []string{"r", "form"} {
		s, h := theWorker(t)
		setField(t, s, h, workspace.ReplacesKey, "yes")
		if key == "form" {
			s.page.roles.formRow = 0
			keysPress(s, h, "enter")
		} else {
			keysPress(s, h, "esc", "r")
		}
		s.page.roles.input.SetValue("Helper")
		keysPress(s, h, "enter")
		if name, tag := firstWorker(t, s); name != "Helper" || tag != "on" {
			t.Errorf("%s: first row %q %q, %q", key, name, tag, s.RoleMessage())
		}
		if sel := s.SelectedRole(); sel.Role == nil || sel.Role.File != "worker.md" || sel.Role.Name != "Helper" {
			t.Errorf("%s: %+v", key, sel.Role)
		}
		if s.RoleMode() == RoleForm {
			keysPress(s, h, "esc")
		}
		answerAsHanded(t, h)
		text := words(s.Detail(h, 100, 60))
		for _, id := range workspace.RoleBackends() {
			k := programs.ByID(id)
			if handed := strings.Contains(text, k.Name+": this Worker"); handed != k.Has(programs.WorkerHelpers) {
				t.Errorf("%s, %s: %s", key, id, text)
			}
		}
	}
}

func TestOtherIdentitiesStillMoveWithTheirName(t *testing.T) {
	s, h := theWorker(t)
	writeTo(t, h.real.RolePath("reader.md"), "---\nname: Reader\nkind: worker\nwhen: x\nreplaces: off\n---\nDo.\n")
	s.reloadRoles(h, "reader.md")
	keysPress(s, h, "r")
	s.page.roles.input.SetValue("Scout")
	keysPress(s, h, "enter")
	if sel := s.SelectedRole(); sel.Role == nil || sel.Role.File != "scout.md" {
		t.Errorf("%+v %q", sel.Role, s.RoleMessage())
	}
}

func TestAHandRenamedFileIsTurnedIntoTheWorker(t *testing.T) {
	s, h := workerFile(t, "---\nname: Builder\nkind: headless\nbackend: codex\nmodel: gpt-test\n---\nMine.\n")
	if name, _ := firstWorker(t, s); name != "Builder" {
		t.Errorf("first row %q", name)
	}
	keysPress(s, h, "t", "y", "enter")
	setField(t, s, h, workspace.ReplacesKey, "yes")
	if name, tag := firstWorker(t, s); name != "Builder" || tag != "on" {
		t.Errorf("first row %q %q", name, tag)
	}
	for _, id := range workspace.RoleBackends() {
		if use, _ := h.real.HelperWorkers(id, h.home); (len(use) == 1) != programs.ByID(id).Has(programs.WorkerHelpers) {
			t.Errorf("%s: %+v", id, use)
		}
	}
}

func TestASecondFileNamedWorkerIsAnOrdinaryRow(t *testing.T) {
	s, h := workerFile(t, "---\nname: Helper\nkind: worker\nwhen: any task\nreplaces: off\nbackend: codex\n---\nMine.\n")
	writeTo(t, h.real.RolePath("another.md"), "---\nname: Worker\nkind: worker\nwhen: x\nbackend: codex\n---\nDo.\n")
	s.reloadRoles(h, "another.md")
	if name, tag := firstWorker(t, s); name != "Helper" || tag != "off" {
		t.Errorf("first row %q %q", name, tag)
	}
	if text := words(s.Detail(h, 100, 60)); strings.Contains(text, "t make it the Worker") || strings.Contains(text, "Off:") {
		t.Errorf("%s", text)
	}
	if keys := s.formKeys(); !slices.Contains(keys, "backend") || slices.Contains(keys, workspace.ReplacesKey) {
		t.Errorf("%v", keys)
	}
}

func TestWhoeverGaveTheNameAwayIsLeftAloneAndTheWorkerGetsAFreeName(t *testing.T) {
	for what, c := range map[string]struct{ kind, why string }{
		"the old starter": {"headless\nbackend: claudecode", "The identity Refactorer was called Worker before"},
		"an agent":        {"agent\nbackend: codex", "The identity Refactorer was called Worker before"},
		"has it now":      {"agent\nbackend: codex", "An identity is already called Worker"},
	} {
		s, h := theWorker(t)
		writeTo(t, h.real.RolePath("worker.md"), "---\nname: Worker\nkind: "+c.kind+"\n---\nMine.\n")
		to, name := "refactorer.md", "Refactorer"
		if what == "has it now" {
			to, name = "own.md", "Worker"
		}
		if err := h.real.RenameRole("worker.md", to, name); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(h.real.RolePath(to))
		s.reloadRoles(h, "")
		onNoWorkerRow(t, s)
		if text := words(s.Detail(h, 100, 40)); strings.Contains(text, to) || strings.Contains(text, "t make") || !strings.Contains(text, "There is no file for the Worker") {
			t.Errorf("%s: %s", what, text)
		}
		if keysPress(s, h, "t"); s.RoleMode() != RoleList {
			t.Errorf("%s: t asks to turn somebody's identity", what)
		}
		keysPress(s, h, "enter")
		if sel := s.SelectedRole(); sel.Role == nil || sel.Role.File != "worker.md" || sel.Role.Name != "Worker 2" || !sel.Role.IsOff() {
			t.Errorf("%s: %+v %q", what, sel.Role, s.RoleMessage())
		}
		if !strings.Contains(h.notice, "Worker 2") || !strings.Contains(h.notice, c.why) || strings.Contains(h.notice, "Pick another name") || strings.Contains(h.notice, "\n") {
			t.Errorf("%s: notice %q", what, h.notice)
		}
		if after, _ := os.ReadFile(h.real.RolePath(to)); string(after) != string(before) {
			t.Errorf("%s: changed:\n%s", what, after)
		}
	}
}
