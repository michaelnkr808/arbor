package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// These tests cover the Identities page through the whole program: the Claude
// Code agents come from the shell's temp HOME (never the real ~/.claude), and
// every screen still fits the terminal.

func TestIdentitiesTabListsClaudeCodeAgentsFromHomeAndTheRepoAndFitsTheScreen(t *testing.T) {
	e := rolesEnv(t)
	repo := t.TempDir()
	e.m.project.Path = repo
	agents := filepath.Join(e.userHome, ".claude", "agents")
	if err := os.MkdirAll(agents, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agents, "worker.md"), []byte("---\nname: worker\ndescription: Does one task\nmodel: sonnet\n---\nYou do the task.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".claude", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".claude", "agents", "local.md"), []byte("---\nname: local\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.m.keys.ReloadRoles(e.m.settingsHost(), "")
	text := pageText(e.m)
	for _, want := range []string{"From Claude Code (read-only)", "worker  sonnet", "local  repo"} {
		if !strings.Contains(text, want) {
			t.Errorf("list lacks %q:\n%s", want, text)
		}
	}
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		send(e.m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		// Every row, and the Lead role with its form, its picker and its text box open.
		for i := 0; i < e.m.keys.RowCount(); i++ {
			*e.m.keys.Cursor() = i
			assertFits(t, e.m.View(), size[0], size[1])
		}
		selectRole(t, e.m, "Lead")
		pressAll(e.m, "enter")
		assertFits(t, e.m.View(), size[0], size[1])
		if !strings.Contains(pageText(e.m), "Esc back") {
			t.Errorf("%dx%d: the form's keys line was cut off:\n%s", size[0], size[1], pageText(e.m))
		}
		pressAll(e.m, "j", "j", "j", "enter") // the model picker
		assertFits(t, e.m.View(), size[0], size[1])
		if !strings.Contains(pageText(e.m), "other…") || !strings.Contains(pageText(e.m), "Esc back") {
			t.Errorf("%dx%d: the picker is cut off:\n%s", size[0], size[1], pageText(e.m))
		}
		pressAll(e.m, "esc", "k", "k", "k", "enter") // the name text box
		assertFits(t, e.m.View(), size[0], size[1])
		pressAll(e.m, "esc", "esc")
		if e.m.keys.RoleMode() != settingsview.RoleList {
			t.Fatalf("mode = %v, want the list", e.m.keys.RoleMode())
		}
	}
}

// With vim mode on the shell reads z itself, so za, zo and zc have to reach
// the Identities page through the shell's own fold motions.
func TestZaZoZcFoldVariantsOnTheIdentitiesTabWithVimOn(t *testing.T) {
	e := rolesEnv(t)
	if !e.m.Vim() {
		t.Fatal("vim mode is off in this environment")
	}
	if err := e.ws.CreateRoleVariant("lead.md", "research-lead.md", "Research lead"); err != nil {
		t.Fatal(err)
	}
	e.m.keys.ReloadRoles(e.m.settingsHost(), "")
	selectRole(t, e.m, "Lead")
	shown := func() bool { return strings.Contains(pageText(e.m), "└ Research lead") }
	if shown() {
		t.Fatalf("a variant shows before anything was opened:\n%s", pageText(e.m))
	}
	pressAll(e.m, "z", "o")
	if !shown() {
		t.Errorf("zo did not open the variants:\n%s", pageText(e.m))
	}
	pressAll(e.m, "z", "c")
	if shown() {
		t.Errorf("zc did not close the variants:\n%s", pageText(e.m))
	}
	pressAll(e.m, "z", "a")
	if !shown() {
		t.Errorf("za did not open the variants:\n%s", pageText(e.m))
	}
	pressAll(e.m, "z", "a")
	if shown() {
		t.Errorf("a second za did not close them:\n%s", pageText(e.m))
	}
	// on another tab they do nothing, and nothing breaks
	goTab(t, e.m, settingsview.TabGeneral)
	pressAll(e.m, "z", "a")
	if e.m.keys.Tab() != settingsview.TabGeneral {
		t.Error("za moved the tab")
	}
}
