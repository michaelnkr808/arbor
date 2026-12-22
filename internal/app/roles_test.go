package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// These tests cover the Roles tab: the list, the red "backend can't do this"
// mark, and new / edit / delete through a fake $EDITOR (a small script that
// rewrites the file it is given). No real editor runs.

// writeRoleFile saves a role file in the test workspace.
func writeRoleFile(t *testing.T, e *homeEnv, file, text string) {
	t.Helper()
	if err := os.MkdirAll(e.ws.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.ws.RolePath(file), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeEditor sets $EDITOR to a script that replaces the file it is given with
// the text, and returns nothing else. The Settings "editor" is left empty so
// $EDITOR is used.
func fakeEditor(t *testing.T, replacement string) {
	t.Helper()
	dir := t.TempDir()
	body := filepath.Join(dir, "replacement.txt")
	if err := os.WriteFile(body, []byte(replacement), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "fake-editor")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncat \""+body+"\" > \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDITOR", script)
	t.Setenv("VISUAL", "")
}

// rolesEnv is the Settings page on the Roles tab with the built-in roles
// written (the Lead role points at a lead prompt file that exists).
func rolesEnv(t *testing.T) *homeEnv {
	t.Helper()
	e := settingsEnv(t)
	lead := filepath.Join(e.userHome, ".claude", "lead-prompt.md")
	if err := os.MkdirAll(filepath.Dir(lead), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lead, []byte("Be a lead.\nSecond line.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ws.WriteRoleExamples(lead); err != nil {
		t.Fatal(err)
	}
	press(e.m, "esc")
	openSettings(e.m)
	goTab(t, e.m, settingsview.TabRoles)
	return e
}

// roleNamesNow lists the good roles' names as the tab has them.
func roleNamesNow(m *Model) []string {
	var out []string
	for _, r := range m.keys.Roles() {
		out = append(out, r.Name)
	}
	return out
}

// selectRole moves the Roles cursor onto the role with this name.
func selectRole(t *testing.T, m *Model, name string) {
	t.Helper()
	shown := name
	if strings.EqualFold(name, "worker") {
		shown = "Crew worker" // the page's name for Arbor's worker role
	}
	for i, row := range m.keys.RoleRows() { // rows sit in groups, not in the order the files load
		if !row.Dim && strings.HasSuffix(row.Text, shown) {
			*m.keys.TabCursor(settingsview.TabRoles) = i
			return
		}
	}
	t.Fatalf("no role %q in %v", name, roleNamesNow(m))
}

func TestRolesTabListsTheBuiltInsWithKindBackendAndModel(t *testing.T) {
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	text := pageText(e.m)
	for _, want := range []string{"Lead", "Crew worker", "Reviewer  codex", "Fold  haiku"} {
		if !strings.Contains(text, want) {
			t.Errorf("Roles tab lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Chat:") {
		t.Errorf("the Chat provider row is gone:\n%s", text)
	}
	if got := e.m.keys.RowCount(); got != 4 {
		t.Errorf("row count = %d, want the 4 roles", got)
	}
}

func TestRoleDetailShowsTheHeaderAndFirstPromptLines(t *testing.T) {
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	selectRole(t, e.m, "Lead")
	text := pageText(e.m)
	for _, want := range []string{"Claude Code agent", "Prompt file:", "lead-prompt.md", "Be a lead.", "Second line."} {
		if !strings.Contains(text, want) {
			t.Errorf("Lead detail lacks %q:\n%s", want, text)
		}
	}
	selectRole(t, e.m, "Worker")
	text = pageText(e.m)
	for _, want := range []string{"Claude Code background job · sonnet", "You are a worker."} {
		if !strings.Contains(text, want) {
			t.Errorf("Worker detail lacks %q:\n%s", want, text)
		}
	}
}

func TestPromptPreviewShowsEveryLineThatFits(t *testing.T) {
	e := rolesEnv(t)
	writeRoleFile(t, e, "long.md", "---\nname: Long\nkind: headless\nbackend: claudecode\n---\none\ntwo\n\nthree\nfour\nfive\nsix\nseven\n")
	press(e.m, "esc")
	openSettings(e.m)
	goTab(t, e.m, settingsview.TabRoles)
	selectRole(t, e.m, "Long")
	text := pageText(e.m)
	if !strings.Contains(text, "six") || !strings.Contains(text, "seven") {
		t.Errorf("preview should fill the pane:\n%s", text)
	}
}

func TestBadRoleFilesAreListedWithTheirReason(t *testing.T) {
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	writeRoleFile(t, e, "broken.md", "---\nkind: review\n---\n")
	e.m.keys.ReloadRoles(e.m.settingsHost(), "broken.md")
	text := pageText(e.m)
	if !strings.Contains(text, "✗ broken.md") || !strings.Contains(text, "backend is required") || !strings.Contains(text, "can't be used") {
		t.Errorf("bad file not explained:\n%s", text)
	}
}

// ---- new ----

func TestNMakesARoleFromTheTemplateShowsItsFormAndEOpensTheEditor(t *testing.T) {
	fakeEditor(t, "---\nname: Security reviewer\nkind: review\nbackend: codex\nmodel: gpt-test\n---\nLook for injection bugs.\n")
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	pressAll(e.m, "n", "3") // review
	if e.m.keys.RoleMode() != settingsview.RoleName {
		t.Fatalf("mode = %v, want the name question", e.m.keys.RoleMode())
	}
	typeText(e.m, "Security reviewer")
	if cmd := pressCmd(e.m, "enter"); cmd != nil {
		t.Fatal("enter should open the form, not the editor")
	}
	path := e.ws.RolePath("security-reviewer.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the template was not written: %v", err)
	}
	for _, want := range []string{"name: Security reviewer", "kind: review", "backend: claudecode", "careful code reviewer"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("template lacks %q:\n%s", want, data)
		}
	}
	// The new file is already a valid role, so it is listed and selected, with its form open.
	if !strings.Contains(pageText(e.m), "Security reviewer") || e.m.keys.RoleMode() != settingsview.RoleForm {
		t.Errorf("new role not listed or form not open:\n%s", pageText(e.m))
	}
	if cmd := pressCmd(e.m, "e"); cmd == nil {
		t.Fatal("e should hand the terminal to the editor")
	}
	edit := e.m.keys.LastEdit()
	if edit == nil || edit.Args[len(edit.Args)-1] != path {
		t.Fatalf("editor command = %v, want it to open %s", edit, path)
	}
	// Run the fake editor the way tea.ExecProcess would, then deliver the
	// message it sends back.
	if err := edit.Run(); err != nil {
		t.Fatal(err)
	}
	e.m.Update(settingsview.RoleEditedMsg{File: "security-reviewer.md"})
	if text := pageText(e.m); !strings.Contains(text, "Security reviewer  codex gpt-test") {
		t.Errorf("the list did not pick up the edit:\n%s", text)
	}
	press(e.m, "esc") // out of the form, to the summary and the prompt
	if text := pageText(e.m); !strings.Contains(text, "gpt-test") || !strings.Contains(text, "Look for injection bugs.") {
		t.Errorf("the detail lacks the new prompt:\n%s", text)
	}
}

func TestNeverOverwritesAnExistingRoleFileAndBlankNamesAreRefused(t *testing.T) {
	e := rolesEnv(t)
	before, _ := os.ReadFile(e.ws.RolePath("worker.md"))
	pressAll(e.m, "n", "2")
	typeText(e.m, "worker")
	if cmd := pressCmd(e.m, "enter"); cmd != nil {
		t.Error("an existing file was opened as if it were new")
	}
	if msg := e.m.keys.RoleMessage(); !strings.Contains(msg, "already exists") {
		t.Errorf("message = %q", msg)
	}
	after, _ := os.ReadFile(e.ws.RolePath("worker.md"))
	if string(before) != string(after) {
		t.Error("worker.md was overwritten")
	}
	e.m.keys.RoleInput().SetValue("!!!")
	pressCmd(e.m, "enter")
	if msg := e.m.keys.RoleMessage(); !strings.Contains(msg, "some letters or digits") {
		t.Errorf("blank-name message = %q", msg)
	}
	press(e.m, "esc")
	if e.m.keys.RoleMode() != settingsview.RoleList {
		t.Error("esc did not cancel the new role")
	}
}

func TestNewRoleNameBoxKeepsItsKeys(t *testing.T) {
	e := rolesEnv(t)
	pressAll(e.m, "n", "3")
	typeText(e.m, "jgg:q1 [")
	if got := e.m.keys.RoleInput().Value(); got != "jgg:q1 [" {
		t.Errorf("name box = %q, vim keys or view keys leaked", got)
	}
	if e.m.view != common.ViewSettings || e.m.keys.Tab() != settingsview.TabRoles || e.m.line.open() {
		t.Errorf("typing the name changed the page: view %v tab %d", e.m.view, e.m.keys.Tab())
	}
}

// ---- edit ----

func TestEOpensTheSelectedFileInTheEditorAndTheListReloads(t *testing.T) {
	fakeEditor(t, "---\nname: Worker\nkind: headless\nbackend: codex\nmodel: edited-model\n---\nEdited prompt.\n")
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	selectRole(t, e.m, "Worker")
	cmd := pressCmd(e.m, "e")
	if cmd == nil {
		t.Fatal("e should hand the terminal to the editor")
	}
	edit := e.m.keys.LastEdit()
	if edit == nil || edit.Args[len(edit.Args)-1] != e.ws.RolePath("worker.md") {
		t.Fatalf("editor command = %v", edit)
	}
	if err := edit.Run(); err != nil {
		t.Fatal(err)
	}
	e.m.Update(settingsview.RoleEditedMsg{File: "worker.md"})
	text := pageText(e.m)
	if !strings.Contains(text, "Crew worker  codex") || !strings.Contains(text, "edited-model") || !strings.Contains(text, "Edited prompt.") {
		t.Errorf("edit not shown:\n%s", text)
	}
	if got := e.m.keys.SelectedRole(); got.Role == nil || got.Role.Name != "Worker" {
		t.Errorf("cursor moved off the edited role: %+v", got)
	}
}

func TestEditorSettingBeatsEditorVariable(t *testing.T) {
	t.Setenv("EDITOR", "from-env")
	t.Setenv("VISUAL", "")
	e := rolesEnv(t)
	e.m.keys.Settings.Editor = "code -w"
	selectRole(t, e.m, "Fold")
	pressCmd(e.m, "e")
	args := e.m.keys.LastEdit().Args
	if len(args) != 3 || args[0] != "code" || args[1] != "-w" || args[2] != e.ws.RolePath("fold.md") {
		t.Errorf("editor command = %q", args)
	}
}

func TestAnEditorThatLeavesABrokenFileShowsItAsBad(t *testing.T) {
	fakeEditor(t, "no header at all\n")
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	selectRole(t, e.m, "Fold")
	pressCmd(e.m, "e")
	if err := e.m.keys.LastEdit().Run(); err != nil {
		t.Fatal(err)
	}
	e.m.Update(settingsview.RoleEditedMsg{File: "fold.md"})
	if got := roleNamesNow(e.m); strings.Contains(strings.Join(got, ","), "Fold") {
		t.Errorf("a broken role still counts as good: %v", got)
	}
	if text := pageText(e.m); !strings.Contains(text, "✗ fold.md") || !strings.Contains(text, "must start with a --- header") {
		t.Errorf("broken file not shown:\n%s", text)
	}
}

// ---- delete ----

func TestDeleteAsksFirstAndOnlyYDeletes(t *testing.T) {
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	selectRole(t, e.m, "Fold")
	press(e.m, "d")
	if !strings.Contains(pageText(e.m), "Delete the identity Fold? y/n (deletes fold.md)") {
		t.Fatalf("no question:\n%s", pageText(e.m))
	}
	press(e.m, "n")
	if _, err := os.Stat(e.ws.RolePath("fold.md")); err != nil {
		t.Fatal("n deleted the file")
	}
	press(e.m, "d")
	press(e.m, "x") // any other key cancels too
	if _, err := os.Stat(e.ws.RolePath("fold.md")); err != nil {
		t.Fatal("x deleted the file")
	}
	press(e.m, "d")
	press(e.m, "y")
	if _, err := os.Stat(e.ws.RolePath("fold.md")); !os.IsNotExist(err) {
		t.Fatal("y did not delete the file")
	}
	if strings.Contains(pageText(e.m), "Fold headless") {
		t.Error("the deleted role is still listed")
	}
	// A deleted built-in does not come back at the next start.
	if wrote, err := e.ws.WriteRoleExamples(""); err != nil || wrote {
		t.Errorf("WriteRoleExamples after a delete: %v %v", wrote, err)
	}
}

func TestDeleteAlsoRemovesABadFile(t *testing.T) {
	e := rolesEnv(t)
	writeRoleFile(t, e, "broken.md", "junk")
	e.m.keys.ReloadRoles(e.m.settingsHost(), "broken.md")
	pressAll(e.m, "d", "y")
	if _, err := os.Stat(e.ws.RolePath("broken.md")); !os.IsNotExist(err) {
		t.Error("the bad file was not deleted")
	}
}

func TestQuestionsOnTheRolesTabTakeEveryKey(t *testing.T) {
	e := rolesEnv(t)
	selectRole(t, e.m, "Fold")
	for _, key := range []string{"]", "1"} {
		press(e.m, "d")
		press(e.m, key)
		if e.m.view != common.ViewSettings || e.m.keys.Tab() != settingsview.TabRoles {
			t.Errorf("key %s left the Roles tab while a question was open: view %v tab %d", key, e.m.view, e.m.keys.Tab())
		}
		if e.m.keys.RoleMode() != settingsview.RoleList {
			t.Errorf("key %s did not end the question", key)
		}
	}
}

func TestDeletingARoleRemovesItsPromptCopy(t *testing.T) {
	e := rolesEnv(t)
	writeRoleFile(t, e, "body.md", "---\nname: Body\nkind: agent\nbackend: claudecode\n---\nreal prompt\n")
	e.m.keys.ReloadRoles(e.m.settingsHost(), "body.md")
	role := e.m.keys.SelectedRole().Role
	if _, err := e.ws.RolePromptPath(*role, true); err != nil {
		t.Fatal(err)
	}
	pressAll(e.m, "d", "y")
	if _, err := os.Stat(e.ws.RolePromptCopy("body.md")); !os.IsNotExist(err) {
		t.Error("the prompt copy was left behind")
	}
}

func TestNewAgentRoleTemplateCarriesThePlaceholderAndAHint(t *testing.T) {
	e := rolesEnv(t)
	pressAll(e.m, "n", "1")
	typeText(e.m, "Fresh")
	pressCmd(e.m, "enter")
	data, _ := os.ReadFile(e.ws.RolePath("fresh.md"))
	if !strings.Contains(string(data), "PLACEHOLDER") || !strings.Contains(string(data), "# prompt_file:") {
		t.Errorf("template = %s", data)
	}
	if e.m.keys.RoleMode() != settingsview.RoleForm {
		t.Errorf("mode = %v, want the form", e.m.keys.RoleMode())
	}
}

func TestNMeansNewRoleEvenDuringASearch(t *testing.T) {
	e := rolesEnv(t)
	e.m.motion = motionState{query: "lead", queryView: common.ViewSettings}
	press(e.m, "n")
	if e.m.keys.RoleMode() != settingsview.RoleKind {
		t.Errorf("n during a search: mode %v, want the name question", e.m.keys.RoleMode())
	}
	if e.m.motion.query != "" {
		t.Error("the search was not cleared")
	}
}
