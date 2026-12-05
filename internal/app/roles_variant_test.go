package app

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// v on the Identities page, through the real key path (vim mode included): it
// asks for a name, writes the variant and opens the editor on it.
func TestVMakesAVariantOfTheSelectedRoleAndOpensTheEditor(t *testing.T) {
	e := rolesEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	if text := pageText(e.m); !strings.Contains(text, "v variant") {
		t.Errorf("the keys line lacks v variant:\n%s", text)
	}
	before, _ := os.ReadFile(e.ws.RolePath("worker.md"))
	press(e.m, "v")
	if e.m.keys.RoleMode() != settingsview.RoleName {
		t.Fatalf("mode = %v, want the name question", e.m.keys.RoleMode())
	}
	typeText(e.m, "Quick worker")
	if cmd := pressCmd(e.m, "enter"); cmd == nil {
		t.Fatal("enter should hand the terminal to the editor")
	}
	path := e.ws.RolePath("quick-worker.md")
	if edit := e.m.keys.LastEdit(); edit == nil || edit.Args[len(edit.Args)-1] != path {
		t.Fatalf("editor command = %v, want it to open %s", edit, path)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "name: Quick worker") {
		t.Fatalf("variant = %q, %v", data, err)
	}
	if after, _ := os.ReadFile(e.ws.RolePath("worker.md")); string(before) != string(after) {
		t.Error("the base role changed")
	}
}
