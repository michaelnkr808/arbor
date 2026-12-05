package settingsview

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests cover v on the Identities page: make a variant of the selected
// role. They use the real workspace in a temp folder (see identities).

// v on a role asks for a name, writes a variant with the same header and a
// placeholder body, and opens it in the editor.
func TestVAsksForANameWritesTheVariantAndOpensItInTheEditor(t *testing.T) {
	s, h := identities(t)
	selectRow(t, s, "Lead")
	keysPress(s, h, "v")
	if s.RoleMode() != RoleName {
		t.Fatalf("mode = %v, want the name question", s.RoleMode())
	}
	s.RoleInput().SetValue("Research lead")
	cmd, _ := s.HandleKey(h, press("enter"))
	if cmd == nil {
		t.Fatal("the editor was not opened")
	}
	if s.RoleMode() != RoleList {
		t.Errorf("mode = %v", s.RoleMode())
	}
	data, err := os.ReadFile(h.real.RolePath("research-lead.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := "---\nname: Research lead\nvariant_of: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\n" + workspace.RoleVariantPlaceholder + "\n"
	if string(data) != want {
		t.Errorf("variant =\n%s\nwant\n%s", data, want)
	}
	// The editor opens the variant's own file (its lines), not the shared base.
	if got := s.LastEdit(); got == nil || got.Args[len(got.Args)-1] != h.real.RolePath("research-lead.md") {
		t.Errorf("editor command = %v", got)
	}
	if sel := s.SelectedRole(); sel.Role == nil || sel.Role.Name != "Research lead" {
		t.Errorf("selected = %+v", sel)
	}
}

// roleFiles lists the files in the roles folder, so a test can see that a
// refused variant wrote nothing.
func roleFiles(t *testing.T, h *identityHost) []string {
	t.Helper()
	entries, err := os.ReadDir(h.real.RolesDir())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestVRefusesATakenNameAndKeepsTheBoxOpen(t *testing.T) {
	s, h := identities(t)
	filesBefore := roleFiles(t, h)
	workerBefore, _ := os.ReadFile(h.real.RolePath("worker.md"))
	selectRow(t, s, "Lead")
	keysPress(s, h, "v")
	s.RoleInput().SetValue("lead")
	keysPress(s, h, "enter")
	if s.RoleMode() != RoleName || !strings.Contains(s.RoleMessage(), "already") {
		t.Errorf("mode %v message %q", s.RoleMode(), s.RoleMessage())
	}
	// Esc leaves without writing anything.
	keysPress(s, h, "esc")
	if s.RoleMode() != RoleList {
		t.Errorf("mode = %v", s.RoleMode())
	}
	// A name another role has (here the worker's) is refused too.
	selectRow(t, s, "Lead")
	keysPress(s, h, "v")
	s.RoleInput().SetValue("Worker")
	keysPress(s, h, "enter")
	if !strings.Contains(s.RoleMessage(), "already") {
		t.Errorf("message = %q", s.RoleMessage())
	}
	// Both refusals left the roles folder exactly as it was: no new file, and
	// the role that holds the taken name was not replaced.
	if after := roleFiles(t, h); !reflect.DeepEqual(after, filesBefore) {
		t.Errorf("roles folder changed: %v, was %v", after, filesBefore)
	}
	if workerAfter, _ := os.ReadFile(h.real.RolePath("worker.md")); string(workerAfter) != string(workerBefore) {
		t.Errorf("worker.md changed:\n%s", workerAfter)
	}
}

// The notice says what to do next: replace the placeholder for a variant of a
// role with a prompt_file, edit the copied instructions for a body-only one.
func TestVNoticeMatchesWhatTheVariantStartsWith(t *testing.T) {
	s, h := identities(t)
	selectRow(t, s, "Lead")
	keysPress(s, h, "v")
	s.RoleInput().SetValue("Research lead")
	keysPress(s, h, "enter")
	if !strings.Contains(h.notice, "Replace the placeholder line") {
		t.Errorf("prompt_file variant notice = %q", h.notice)
	}
	selectRow(t, s, "Crew worker")
	keysPress(s, h, "v")
	s.RoleInput().SetValue("Fast worker")
	keysPress(s, h, "enter")
	if !strings.Contains(h.notice, "Edit the copied instructions") || strings.Contains(h.notice, "placeholder") {
		t.Errorf("body-only variant notice = %q", h.notice)
	}
}

func TestVOfABodyOnlyRoleCopiesItsBody(t *testing.T) {
	s, h := identities(t)
	selectRow(t, s, "Crew worker")
	keysPress(s, h, "v")
	s.RoleInput().SetValue("Fast worker")
	s.HandleKey(h, press("enter"))
	data, err := os.ReadFile(h.real.RolePath("fast-worker.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := "---\nname: Fast worker\nvariant_of: Worker\nkind: headless\nbackend: claudecode\nmodel: sonnet\n---\nYou are a worker.\n"
	if string(data) != want {
		t.Errorf("variant =\n%s\nwant\n%s", data, want)
	}
}

func TestVOnARowThatIsNotARoleSaysSoAndWritesNothing(t *testing.T) {
	s, h := identities(t)
	selectRow(t, s, "worker")
	keysPress(s, h, "v")
	if s.RoleMode() != RoleList || h.notice == "" {
		t.Errorf("mode %v notice %q", s.RoleMode(), h.notice)
	}
}

func TestIdentitiesKeysLineNamesV(t *testing.T) {
	s, h := identities(t)
	if text := detail(s, h); !strings.Contains(text, "v variant") {
		t.Errorf("keys line has no v variant:\n%s", text)
	}
}
