package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

// Keystroke counts of the core flows from Home. Each test
// drives the real key routing from the one screen and counts every key it
// presses, not counting the free text a person types. The target is about 3.

// drain delivers every message a command produced and the commands those
// produce, a few rounds deep, and returns the messages in order.
func drain(m *Model, cmd tea.Cmd) []tea.Msg {
	var all []tea.Msg
	queue := []tea.Cmd{cmd}
	for round := 0; round < 12 && len(queue) > 0; round++ {
		c := queue[0]
		queue = queue[1:]
		for _, msg := range messages(c) {
			switch msg.(type) {
			case agentsview.ClaudeTickMsg:
				continue // the next poll is not part of the flow
			}
			all = append(all, msg)
			_, next := m.Update(msg)
			queue = append(queue, next)
		}
	}
	return all
}

// realRepo turns the test project's folder into a real git repository with
// one commit, so a new worktree can be made from it.
func realRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil { // the fake empty .git
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "first")
}

// ---- start an agent in its own worktree ----

func TestTheNameQuestionOffersTheFolderWithCtrlF(t *testing.T) {
	e := newDeskEnv(t)
	realRepo(t, e.a.Path)
	pressC(e.m)
	press(e.m, "enter")
	if view := ansi.Strip(e.m.View()); !strings.Contains(view, "new worktree") || !strings.Contains(view, "^F") {
		t.Errorf("the name question should say what Enter and ^F do:\n%s", view)
	}
	cmd := pressCmd(e.m, "ctrl+f")
	var started *agentsview.AgentStartedMsg
	for _, msg := range drain(e.m, cmd) {
		if s, ok := msg.(agentsview.AgentStartedMsg); ok {
			started = &s
		}
	}
	if started == nil || started.Err != nil || started.Wt != nil {
		t.Fatalf("^F should start in the project folder: %+v (notice %q)", started, e.m.notice)
	}
}

func TestThePickerMoreLineOpensTheFullList(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	pressC(e.m)
	p := e.m.agents.Inner().Picker
	if len(p.Choices) != 2 {
		t.Fatalf("the picker opened with %d rows, want the default and more…", len(p.Choices))
	}
	press(e.m, "j")
	press(e.m, "enter") // more…
	if !e.m.agentPickerOpen() {
		t.Fatal("more… closed the picker")
	}
	if got := pickerLabels(e.m); len(got) < 4 || !strings.HasPrefix(got[0], "Claude Code · sonnet") {
		t.Errorf("full list = %v", got)
	}
}

// ---- Home lists agents that probably asked you a question ----

// ---- the palette ----

func TestPaletteFindsACommandFromAFewLettersAndListsMatches(t *testing.T) {
	e := newDeskEnv(t)
	goView(e.m, common.ViewAgents)
	send(e.m, tea.WindowSizeMsg{Width: 100, Height: 30})
	pressK(e.m, ":") // works with vim on or off
	typeText(e.m, "rev")
	view := ansi.Strip(e.m.View())
	if !strings.Contains(view, "review") {
		t.Errorf("the palette does not list the matching command:\n%s", view)
	}
	pressK(e.m, "esc")

	// Letters in order find it too: "rvw" is :review.
	names := func(word string) []string {
		var out []string
		for _, c := range e.m.paletteMatches(word) {
			out = append(out, c.name)
		}
		return out
	}
	if got := names("rvw"); len(got) == 0 || got[0] != "review" {
		t.Errorf(`"rvw" matches %v, want review first`, got)
	}
	if got := names("mut"); len(got) != 1 || got[0] != "mute" {
		t.Errorf(`"mut" in Agents matches %v`, got)
	}
}

func TestAMovedKeySaysWhereItWent(t *testing.T) {
	e := newDeskEnv(t)
	goView(e.m, common.ViewAgents)
	press(e.m, "o")
	if !strings.Contains(e.m.notice, ":project") || e.m.switcherOpen() {
		t.Errorf("o on Home: notice %q, switcher %v", e.m.notice, e.m.switcherOpen())
	}
}
