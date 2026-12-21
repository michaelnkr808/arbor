package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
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

func TestTabNeverMakesTheLineLongerThanItsLimit(t *testing.T) {
	prefix := "project add ~/"
	for _, tc := range []struct {
		total int
		fits  bool
	}{{maxLineRunes, true}, {maxLineRunes + 1, false}} {
		e := newDeskEnv(t)
		dir := realDir(t)
		e.m.userHome = dir
		name := strings.Repeat("a", tc.total-len(prefix)-1)
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		press(e.m, ":")
		typeText(e.m, prefix+"a")
		press(e.m, "tab")
		if tc.fits {
			if want := prefix + name + "/"; e.m.line.text != want || len([]rune(e.m.line.text)) != maxLineRunes {
				t.Errorf("a completion that makes %d characters: line has %d", tc.total, len([]rune(e.m.line.text)))
			}
			continue
		}
		if e.m.line.text != prefix+"a" {
			t.Errorf("Tab put %d characters on the line", len([]rune(e.m.line.text)))
		}
		if !strings.Contains(e.m.notice, "Not completed") || !strings.Contains(ansi.Strip(e.m.View()), "Not completed") {
			t.Errorf("no notice: %q", e.m.notice)
		}
		if e.m.line.dropped {
			t.Error("nothing was dropped, but the line is marked")
		}
		if err := os.Mkdir(filepath.Join(dir, "b"), 0o755); err != nil {
			t.Fatal(err)
		}
		press(e.m, "backspace")
		typeText(e.m, "b")
		press(e.m, "tab")
		if e.m.line.text != prefix+"b/" {
			t.Errorf("a short completion after the refusal: %q", e.m.line.text)
		}
	}
}

func TestTabListKeepsTheRowThatSaysEnterRunsNothing(t *testing.T) {
	e := newDeskEnv(t)
	dir := makeFolders(t, "alpha", "alpine")
	press(e.m, ":")
	typeText(e.m, "project add "+dir+"/al")
	send(e.m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Repeat("x", maxLineRunes+1)), Paste: true})
	if !e.m.line.dropped {
		t.Fatal("the paste was not marked dropped")
	}
	press(e.m, "tab")
	press(e.m, "tab")
	if len(e.m.line.tab.Matches) != 2 {
		t.Fatalf("matches = %v", e.m.line.tab.Matches)
	}
	view := ansi.Strip(e.m.View())
	for _, want := range []string{"alpha/", "alpine/", "Enter runs nothing"} {
		if !strings.Contains(view, want) {
			t.Errorf("%q is not on screen:\n%s", want, view)
		}
	}
}
