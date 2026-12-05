package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// Tab completion on the folder prompts. The completion
// itself is tested in internal/common; these check each prompt is wired to it.

// makeFolders makes empty folders under a fresh temp dir and returns the dir.
func makeFolders(t *testing.T, names ...string) string {
	t.Helper()
	dir := realDir(t)
	for _, n := range names {
		if err := os.Mkdir(filepath.Join(dir, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestProjectAddLineTabCompletesThenLists(t *testing.T) {
	e := newDeskEnv(t)
	dir := makeFolders(t, "alpha", "alpine", "beta")
	homeOnProject(t, e)
	goView(e.m, common.ViewAgents)
	press(e.m, ":")
	typeText(e.m, "project add "+dir+"/al")
	press(e.m, "tab")
	if e.m.line.text != "project add "+dir+"/alp" {
		t.Fatalf("first Tab: text = %q, want the common prefix alp", e.m.line.text)
	}
	if len(e.m.line.tab.Matches) != 0 {
		t.Errorf("first Tab listed matches: %v", e.m.line.tab.Matches)
	}
	press(e.m, "tab")
	if got := e.m.line.tab.Matches; len(got) != 2 || got[0] != "alpha/" || got[1] != "alpine/" {
		t.Errorf("second Tab matches = %v", got)
	}
	view := ansi.Strip(e.m.View())
	if !strings.Contains(view, "alpha/") || !strings.Contains(view, "alpine/") {
		t.Errorf("the matches are not on screen:\n%s", view)
	}
	typeText(e.m, "h")
	if len(e.m.line.tab.Matches) != 0 {
		t.Error("typing did not put the match list away")
	}
	press(e.m, "tab")
	if e.m.line.text != "project add "+dir+"/alpha/" {
		t.Errorf("a single match should finish with a slash, got %q", e.m.line.text)
	}
}

func TestCommandLineProjectAddTabCompletes(t *testing.T) {
	e := newDeskEnv(t)
	dir := makeFolders(t, "solo")
	press(e.m, ":")
	typeText(e.m, "project add "+dir+"/so")
	press(e.m, "tab")
	if want := "project add " + dir + "/solo/"; e.m.line.text != want {
		t.Errorf("text = %q, want %q", e.m.line.text, want)
	}
}

func TestCommandLineTabOutsideProjectAddDoesNothing(t *testing.T) {
	e := newDeskEnv(t)
	press(e.m, ":")
	typeText(e.m, "tas")
	press(e.m, "tab")
	if e.m.line.text != "tas" || !e.m.line.open() {
		t.Errorf("Tab changed an ordinary command: %q", e.m.line.text)
	}
}

func TestSwitcherAddFolderTab(t *testing.T) {
	e := newDeskEnv(t)
	dir := makeFolders(t, "one1", "one2")
	command(e.m, "project")
	press(e.m, "a")
	if e.m.switcher.mode != ui.SwitchAdd {
		t.Fatal("a did not start the folder input")
	}
	typeText(e.m, dir+"/o")
	press(e.m, "tab")
	if got := e.m.switcher.input.Value(); got != dir+"/one" {
		t.Fatalf("input = %q, want the common prefix", got)
	}
	press(e.m, "tab")
	if got := e.m.switcher.tab.Matches; len(got) != 2 {
		t.Fatalf("matches = %v", got)
	}
	if !strings.Contains(ansi.Strip(e.m.View()), "one2/") {
		t.Error("the switcher does not draw the matches")
	}
}
