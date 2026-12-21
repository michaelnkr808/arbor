package settingsview

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/claudeagents"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests cover the Identities page: the role form, its pickers and text
// boxes, and the read-only Claude Code agent rows. They use the real
// workspace in a temp folder (not the fake one) so a save really lands in a
// file, and a temp HOME so the owner's own ~/.claude is never read.

// identityHost is a fake shell with a real workspace and Claude Code agent
// folders under a temp HOME.
type identityHost struct {
	*fakeHost
	real    *workspace.Workspace
	home    string
	project string // the project folder; "" for none
}

func (h *identityHost) Workspace() Workspace { return h.real }
func (h *identityHost) UserHome() string     { return h.home }
func (h *identityHost) ClaudeAgentFolders() []claudeagents.Folder {
	out := []claudeagents.Folder{{Dir: filepath.Join(h.home, ".claude", "agents")}}
	if h.project != "" {
		out = append(out, claudeagents.Folder{Dir: filepath.Join(h.project, ".claude", "agents"), InRepo: true})
	}
	return out
}

func writeTo(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// identities builds a State on the Identities page with two roles, one user
// level Claude Code agent, one in the repo and one with a bad header.
func identities(t *testing.T) (*State, *identityHost) {
	t.Helper()
	root := t.TempDir()
	h := &identityHost{fakeHost: &fakeHost{ws: &fakeWS{dir: root}}, home: filepath.Join(root, "home"), project: filepath.Join(root, "repo")}
	h.real = workspace.Open(filepath.Join(root, "arbor-home"))
	writeTo(t, h.real.RolePath("lead.md"), "---\nname: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\n")
	writeTo(t, h.real.RolePath("worker.md"), "---\nname: Worker\nkind: headless\nbackend: claudecode\nmodel: sonnet\n---\nYou are a worker.\n")
	writeTo(t, filepath.Join(h.home, ".claude", "lead-prompt.md"), "Be a lead.\n")
	writeTo(t, filepath.Join(h.home, ".claude", "agents", "worker.md"), "---\nname: worker\ndescription: Does one task\nmodel: sonnet\ntools: Read, Edit\nisolation: worktree\nmemory: project\n---\nYou take a task and do it.\nSecond line.\n")
	writeTo(t, filepath.Join(h.home, ".claude", "agents", "broken.md"), "---\nthis is not yaml\n---\nbody\n")
	writeTo(t, filepath.Join(h.project, ".claude", "agents", "repo-helper.md"), "---\nname: repo-helper\ndescription: Knows this repo\n---\nHelp.\n")
	s := newState(t, h.fakeHost, nil)
	s.Enter(h)
	s.ShowIdentities(h)
	if s.Tab() != TabRoles {
		t.Fatalf("tab = %v", s.Tab())
	}
	return s, h
}

// detail is the right pane as plain text, on one line.
func detail(s *State, h Host) string {
	lines := strings.Split(ansi.Strip(s.Detail(h, 90, 40)), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.Join(lines, " ") // wrapped lines read as one
}

// selectRow moves the cursor onto the row whose text contains want.
func selectRow(t *testing.T, s *State, want string) {
	t.Helper()
	rows := s.RoleRows()
	for i, row := range rows { // an exact name first: "worker" is also in "Crew worker"
		if row.Text == want {
			*s.Cursor() = i
			return
		}
	}
	for i, row := range rows {
		if strings.Contains(row.Text, want) {
			*s.Cursor() = i
			return
		}
	}
	t.Fatalf("no row with %q in %+v", want, s.RoleRows())
}

func keysPress(s *State, h Host, names ...string) {
	for _, n := range names {
		s.HandleKey(h, press(n))
	}
}

func TestIdentitiesListShowsRolesThenClaudeCodeAgents(t *testing.T) {
	s, h := identities(t)
	var texts []string
	for _, r := range s.RoleRows() {
		texts = append(texts, r.Text)
	}
	got := strings.Join(texts, "|")
	for _, want := range []string{"Lead", "Crew worker", "worker", "repo-helper", "broken.md: line 2 is not"} {
		if !strings.Contains(got, want) {
			t.Errorf("rows lack %q: %s", want, got)
		}
	}
	// Rows sit under small headings by kind, the model is a dim tag after the
	// name (not part of it), and Claude Code's own agents come last.
	var heads []string
	tags := map[string]string{}
	for _, r := range s.RoleRows() {
		if r.Head != "" {
			heads = append(heads, r.Head)
		}
		tags[r.Text] = r.Tag
	}
	if want := []string{"Agents", "Background jobs", "From Claude Code (read-only)"}; !reflect.DeepEqual(heads, want) {
		t.Errorf("headings = %q, want %q", heads, want)
	}
	if tags["Crew worker"] != "sonnet" || tags["Lead"] != "" || tags["repo-helper"] != "repo" {
		t.Errorf("tags = %q", tags)
	}
	// The bad agent file is marked bad and its reason is on the row.
	for _, r := range s.RoleRows() {
		if strings.HasPrefix(r.Text, "broken.md") && !r.Bad {
			t.Error("a bad agent file should be marked")
		}
	}
	_ = h
}

func TestAgentFormIsReadOnlyAndSaysSo(t *testing.T) {
	s, h := identities(t)
	selectRow(t, s, "worker")
	text := detail(s, h)
	for _, want := range []string{
		"Claude Code agent · sonnet", "Does one task", "Tools: Read, Edit", "isolation: worktree", "memory: project",
		"Read-only here. Changes to the file apply to every Claude Code session.",
		"You take a task and do it.", "e opens the file in your editor",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("agent form lacks %q:\n%s", want, text)
		}
	}
	selectRow(t, s, "repo-helper")
	if text := detail(s, h); !strings.Contains(text, "in the repo") || !strings.Contains(text, "Knows this repo") {
		t.Errorf("repo agent form:\n%s", text)
	}
	selectRow(t, s, "broken.md")
	if text := detail(s, h); !strings.Contains(text, "line 2 is not") {
		t.Errorf("bad agent form lacks the reason:\n%s", text)
	}
}

// snapshot lists every file under dir with its content, mode and mod time.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		content := ""
		if !d.IsDir() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			content = string(data)
		}
		out[path] = info.Mode().String() + "|" + info.ModTime().String() + "|" + content
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestNothingUnderClaudeOrTheRepoChangesWhateverKeyIsPressedOnAgentRows(t *testing.T) {
	s, h := identities(t)
	claudeDir := filepath.Join(h.home, ".claude")
	repoDir := filepath.Join(h.project, ".claude")
	beforeHome, beforeRepo := snapshot(t, claudeDir), snapshot(t, repoDir)
	allKeys := []string{"n", "d", "y", "enter", " ", "j", "k", "up", "down", "x", "e", "esc", "enter", "y", "n", "d", "n", "1", "2", "3", "s", "p", "tab", "shift+tab"}
	for _, name := range []string{"worker", "repo-helper", "broken.md"} {
		for _, k := range allKeys {
			selectRow(t, s, name)
			s.HandleKey(h, press(k))
			if s.RoleMode() != RoleList {
				t.Fatalf("key %q on %s left the tab in mode %v", k, name, s.RoleMode())
			}
		}
	}
	// Enter, n and d each say why nothing happened.
	selectRow(t, s, "worker")
	for _, k := range []string{"enter", "n", "d"} {
		h.notice = ""
		s.HandleKey(h, press(k))
		if !strings.Contains(h.notice, "read-only") {
			t.Errorf("%s on an agent row: notice = %q", k, h.notice)
		}
	}
	if after := snapshot(t, claudeDir); !reflect.DeepEqual(beforeHome, after) {
		t.Errorf("something under the temp ~/.claude changed")
	}
	if after := snapshot(t, repoDir); !reflect.DeepEqual(beforeRepo, after) {
		t.Errorf("something under the repo's .claude changed")
	}
	// The roles were not touched either (no key reached them from those rows).
	if _, err := os.Stat(h.real.BackupsDir()); err == nil {
		t.Error("a backup was made while only agent rows were used")
	}
}

func TestEOnAnAgentRowOpensTheRealFileInTheEditor(t *testing.T) {
	s, h := identities(t)
	// A fake editor: a script that writes the file it is given to a marker.
	dir := t.TempDir()
	marker := filepath.Join(dir, "opened.txt")
	script := filepath.Join(dir, "fake-editor")
	writeTo(t, script, "#!/bin/sh\necho \"$1\" > \""+marker+"\"\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	s.Settings.Editor = script
	selectRow(t, s, "worker")
	want := filepath.Join(h.home, ".claude", "agents", "worker.md")
	before := snapshot(t, filepath.Join(h.home, ".claude"))
	if cmd := keyCmd(s, h, "e"); cmd == nil {
		t.Fatal("e should hand the terminal to the editor")
	}
	edit := s.LastEdit()
	if edit == nil || edit.Args[len(edit.Args)-1] != want {
		t.Fatalf("editor command = %v, want it to open %s", edit, want)
	}
	if err := edit.Run(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(marker); strings.TrimSpace(string(got)) != want {
		t.Errorf("the editor was given %q", got)
	}
	if after := snapshot(t, filepath.Join(h.home, ".claude")); !reflect.DeepEqual(before, after) {
		t.Error("Arbor changed a file under ~/.claude; only the editor may")
	}
	// The same on the repo-level agent, and a role with a prompt_file opens that file.
	selectRow(t, s, "repo-helper")
	keyCmd(s, h, "e")
	if got := s.LastEdit().Args; got[len(got)-1] != filepath.Join(h.project, ".claude", "agents", "repo-helper.md") {
		t.Errorf("repo agent editor args = %q", got)
	}
	selectRow(t, s, "Lead")
	keyCmd(s, h, "e")
	if got := s.LastEdit().Args; got[len(got)-1] != filepath.Join(h.home, ".claude", "lead-prompt.md") {
		t.Errorf("Lead should open its prompt_file, got %q", got)
	}
	selectRow(t, s, "Crew worker")
	keyCmd(s, h, "e")
	if got := s.LastEdit().Args; got[len(got)-1] != h.real.RolePath("worker.md") {
		t.Errorf("Worker should open its role file, got %q", got)
	}
}

// keyCmd presses a key and returns the command it produced.
func keyCmd(s *State, h Host, name string) tea.Cmd {
	cmd, _ := s.HandleKey(h, press(name))
	return cmd
}

func TestRoleFormShowsEveryFieldAndEachFieldCanBeEdited(t *testing.T) {
	s, h := identities(t)
	selectRow(t, s, "Crew worker")
	text := detail(s, h)
	// The list shows a readable summary: empty fields are left out.
	for _, want := range []string{"Crew worker", "Claude Code background job · sonnet", "You are a worker.", "e opens the full prompt"} {
		if !strings.Contains(text, want) {
			t.Errorf("summary lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"prompt_file", "effort", "permission", "-"} {
		if strings.Contains(text, not) {
			t.Errorf("summary shows %q (a field that is not set):\n%s", not, text)
		}
	}
	path := h.real.RolePath("worker.md")
	bodyBefore := "You are a worker.\n"

	// Enter opens the form; each row is a picker or a text box.
	keysPress(s, h, "enter")
	if s.RoleMode() != RoleForm {
		t.Fatalf("mode = %v, want the form", s.RoleMode())
	}
	form := detail(s, h)
	for _, want := range []string{"name: Worker", "kind: headless", "backend: claudecode", "model: sonnet", "effort: -", "permission: -", "skip_permissions: false", "prompt_file: -", "allowed:"} {
		if !strings.Contains(form, want) {
			t.Errorf("form lacks %q:\n%s", want, form)
		}
	}
	edit := func(row int, steps ...string) {
		t.Helper()
		s.page.roles.formRow = row
		keysPress(s, h, steps...)
	}

	// name: free text.
	edit(0, "enter")
	if s.RoleMode() != RoleText {
		t.Fatalf("name should be a text box, mode = %v", s.RoleMode())
	}
	s.page.roles.input.SetValue("Helper")
	keysPress(s, h, "enter")
	// kind: a picker; pick "review" (agent, headless, review: headless is first-after).
	edit(1, "enter")
	if s.RoleMode() != RolePick {
		t.Fatalf("kind should be a picker, mode = %v", s.RoleMode())
	}
	keysPress(s, h, "j", "enter")
	// backend: pick codex (claudecode, codex, ...).
	edit(2, "enter", "j", "enter")
	// model: "type a name..." then a typed name.
	edit(3, "enter")
	for i := 0; i < 10 && s.page.roles.choices[s.page.roles.pickAt] != typeChoice; i++ {
		keysPress(s, h, "j")
	}
	keysPress(s, h, "enter")
	if s.RoleMode() != RoleText {
		t.Fatalf("type a name should open a text box, mode = %v", s.RoleMode())
	}
	s.page.roles.input.SetValue("gpt-test")
	keysPress(s, h, "enter")
	// effort: (none) first, then low.
	edit(4, "enter", "j", "enter")
	// permission: (none), acceptEdits, plan ...
	edit(5, "enter", "j", "j", "enter")
	if s.RoleMode() != RoleForm {
		t.Fatalf("mode = %v", s.RoleMode())
	}
	got, _ := os.ReadFile(path)
	want := "---\nname: Helper\nkind: review\nbackend: codex\nmodel: gpt-test\neffort: low\npermission: plan\n---\n" + bodyBefore
	if string(got) != want {
		t.Errorf("file =\n%s\nwant\n%s", got, want)
	}
	if rows := detail(s, h); !strings.Contains(rows, "▸ ") {
		t.Errorf("the form should mark the row:\n%s", rows)
	}

	// skip_permissions and prompt_file on the Lead role (kind agent, no body).
	keysPress(s, h, "esc")
	selectRow(t, s, "Lead")
	keysPress(s, h, "enter")
	edit(6, "enter", "j", "enter") // true
	edit(7, "enter")
	s.page.roles.input.SetValue("~/.claude/other.md")
	keysPress(s, h, "enter")
	lead, _ := os.ReadFile(h.real.RolePath("lead.md"))
	if string(lead) != "---\nname: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/other.md\nskip_permissions: true\n---\n" {
		t.Errorf("lead.md =\n%s", lead)
	}
	// Back to false removes the line.
	edit(6, "enter", "k", "enter")
	lead, _ = os.ReadFile(h.real.RolePath("lead.md"))
	if strings.Contains(string(lead), "skip_permissions") {
		t.Errorf("skip_permissions: false should drop the line:\n%s", lead)
	}
	// One backup per save, holding the version before it.
	// Worker was saved 6 times, Lead 3 times; the oldest copy of each is the
	// file as it was before the first save.
	entries, _ := os.ReadDir(h.real.BackupsDir())
	var worker, leadCopies []string
	for _, e := range entries {
		switch {
		case strings.HasPrefix(e.Name(), "worker-"):
			worker = append(worker, e.Name())
		case strings.HasPrefix(e.Name(), "lead-"):
			leadCopies = append(leadCopies, e.Name())
		}
	}
	if len(worker) != 6 || len(leadCopies) != 3 || len(entries) != 9 {
		t.Fatalf("backups: worker %d, lead %d, all %d; want 6, 3, 9", len(worker), len(leadCopies), len(entries))
	}
	first, _ := os.ReadFile(filepath.Join(h.real.BackupsDir(), worker[0]))
	if string(first) != "---\nname: Worker\nkind: headless\nbackend: claudecode\nmodel: sonnet\n---\nYou are a worker.\n" {
		t.Errorf("oldest worker backup =\n%s", first)
	}
	first, _ = os.ReadFile(filepath.Join(h.real.BackupsDir(), leadCopies[0]))
	if string(first) != "---\nname: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\n" {
		t.Errorf("oldest lead backup =\n%s", first)
	}
}

func TestAfterTheEditorBreaksTheRoleTheFormGoesBackToTheList(t *testing.T) {
	s, h := identities(t)
	selectRow(t, s, "Crew worker")
	keysPress(s, h, "enter")
	if s.RoleMode() != RoleForm {
		t.Fatal("the form should be open")
	}
	writeTo(t, h.real.RolePath("worker.md"), "no header at all\n")
	s.HandleRoleEdited(h, RoleEditedMsg{File: "worker.md"})
	if s.RoleMode() != RoleList {
		t.Errorf("mode = %v, want the list (the role is bad now)", s.RoleMode())
	}
}

func TestRenamingARoleWarnsThatThePickerFindsRolesByName(t *testing.T) {
	s, h := identities(t)
	selectRow(t, s, "Crew worker")
	keysPress(s, h, "enter", "enter")
	s.page.roles.input.SetValue("Helper")
	keysPress(s, h, "enter")
	if !strings.Contains(h.notice, "finds identities by name") {
		t.Errorf("notice = %q", h.notice)
	}
}

func TestARoleLinkedOutsideHomeIsRefusedInTheForm(t *testing.T) {
	s, h := identities(t)
	outside := filepath.Join(t.TempDir(), "dotfiles", "ext.md")
	writeTo(t, outside, "---\nname: Ext\nkind: headless\nbackend: claudecode\n---\nhi\n")
	if err := os.Symlink(outside, h.real.RolePath("ext.md")); err != nil {
		t.Fatal(err)
	}
	s.ReloadRoles(h, "ext.md")
	keysPress(s, h, "enter", "j", "j", "j", "enter") // the model row's picker
	keysPress(s, h, "j", "enter")
	if msg := s.RoleMessage(); !strings.Contains(msg, "outside Arbor's home; press e") {
		t.Errorf("message = %q", msg)
	}
	if got, _ := os.ReadFile(outside); !strings.Contains(string(got), "hi\n") || strings.Contains(string(got), "model") {
		t.Errorf("the outside file changed:\n%s", got)
	}
	keysPress(s, h, "esc", "d", "y")
	if _, err := os.Lstat(h.real.RolePath("ext.md")); err != nil {
		t.Error("the link was deleted")
	}
}

func TestARefusedEditShowsThePlainReasonAndWritesNothing(t *testing.T) {
	s, h := identities(t)
	selectRow(t, s, "Crew worker")
	before, _ := os.ReadFile(h.real.RolePath("worker.md"))
	keysPress(s, h, "enter")
	s.page.roles.formRow = 7 // prompt_file; a relative file must exist next to the roles
	keysPress(s, h, "enter")
	s.page.roles.input.SetValue("nothere.md")
	keysPress(s, h, "enter")
	if s.RoleMode() != RoleText {
		t.Fatalf("a refused value should leave the box open, mode = %v", s.RoleMode())
	}
	if text := detail(s, h); !strings.Contains(text, "Not saved") || !strings.Contains(text, "was not found") {
		t.Errorf("the reason is missing:\n%s", text)
	}
	keysPress(s, h, "esc")
	// skip_permissions on a headless role.
	s.page.roles.formRow = 6
	keysPress(s, h, "enter", "j", "enter") // true
	if msg := s.RoleMessage(); !strings.Contains(msg, "only applies to kind: agent") {
		t.Errorf("message = %q", msg)
	}
	// The name of another role.
	s.page.roles.formRow = 0
	keysPress(s, h, "enter")
	s.page.roles.input.SetValue("lead")
	keysPress(s, h, "enter")
	if msg := s.RoleMessage(); !strings.Contains(msg, "already used by lead.md") {
		t.Errorf("message = %q", msg)
	}
	after, _ := os.ReadFile(h.real.RolePath("worker.md"))
	if string(before) != string(after) {
		t.Errorf("a refused edit changed the file:\n%s", after)
	}
	if _, err := os.Stat(h.real.BackupsDir()); err == nil {
		t.Error("a refused edit made a backup")
	}
}

func TestNewRoleAsksForANameThenShowsItsForm(t *testing.T) {
	s, h := identities(t)
	keysPress(s, h, "n", "2")
	if s.RoleMode() != RoleName {
		t.Fatalf("mode = %v", s.RoleMode())
	}
	s.RoleInput().SetValue("Security reviewer")
	keysPress(s, h, "enter")
	if s.RoleMode() != RoleForm {
		t.Fatalf("mode = %v, want the form", s.RoleMode())
	}
	if sel := s.SelectedRole(); sel.Role == nil || sel.Role.Name != "Security reviewer" {
		t.Errorf("selected = %+v", sel)
	}
	if _, err := os.Stat(h.real.RolePath("security-reviewer.md")); err != nil {
		t.Error(err)
	}
	// A second one with the same name is refused and nothing is replaced.
	keysPress(s, h, "esc", "n", "2")
	s.RoleInput().SetValue("Security reviewer")
	keysPress(s, h, "enter")
	if !strings.Contains(s.RoleMessage(), "already exists") {
		t.Errorf("message = %q", s.RoleMessage())
	}
}

func TestDeleteAsksFirstAndEscLeavesTheForm(t *testing.T) {
	s, h := identities(t)
	selectRow(t, s, "Crew worker")
	keysPress(s, h, "d", "n")
	if _, err := os.Stat(h.real.RolePath("worker.md")); err != nil {
		t.Fatal("n should not delete")
	}
	keysPress(s, h, "d", "y")
	if _, err := os.Stat(h.real.RolePath("worker.md")); err == nil {
		t.Error("y should delete")
	}
	selectRow(t, s, "Lead")
	keysPress(s, h, "enter", "esc")
	if s.RoleMode() != RoleList {
		t.Errorf("esc should leave the form, mode = %v", s.RoleMode())
	}
}

func TestModelPickerOffersTheBackendsModelsAndKeepsATypedOne(t *testing.T) {
	r := workspace.Role{Backend: keys.ClaudeCode, Model: "my-model"}
	got := pickChoices(r, "model")
	want := []string{noneChoice, "sonnet", "opus", "fable", "haiku", "my-model", typeChoice}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("choices = %v, want %v", got, want)
	}
	if pickChoices(r, "name") != nil || pickChoices(r, "prompt_file") != nil {
		t.Error("name and prompt_file are free text")
	}
}
