package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const askOldWords = "Old words from an hour ago."

const askCodexScreen = "• I looked at the build and it is broken.\n• Ran git status\n  └ clean\n\n" + approvalScreen

const askClaudeScreen = "────────────────────────────────\n" + treePermScreen

const askMuseScreen = "❯ clean the build\n\n  Should I drop the old table too?\n\n⟩ 1. Allow once\n  2. Reject once\n"

func askFixture(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{".."}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func askPaneLine(k programs.Kind, name, dir string) string {
	return name + "\t%7\t" + k.Process() + "\t" + dir + "\t1700000000\t/usr/bin/env " + k.Program
}

func askScene(t *testing.T, k programs.Kind, screen string) (*previewEnv, string) {
	t.Helper()
	e := newInboxPreviewEnv(t, screen)
	name := "arbor-live-one"
	if !k.IsClaudeCode() {
		name = "asker"
		e.setSessions(name)
		e.setPanes(askPaneLine(k, name, e.a.Path))
		e.listing()
		e.pollAndSettle(t)
	}
	oneOnAt(e.m, 100, 34)
	in := e.m.agents.Inner()
	in.Last, in.LastAt = map[string]string{}, map[string]time.Time{}
	for _, r := range e.m.agents.InboxRows() {
		in.Last[r.Key], in.LastAt[r.Key] = askOldWords, e.m.oneNow().Add(-time.Hour)
	}
	feed(e.m, command(e.m, "pipeline"))
	diaChoose(t, e.m, name)
	return e, name
}

func TestThePipelineShowsTheQuestionOfAnAgentOfEveryProgram(t *testing.T) {
	for id, c := range map[string]struct {
		screen string
		want   []string
		never  []string
	}{
		programs.IDClaudeCode: {askClaudeScreen, []string{"Bash command", "ls -la", "1. Yes", "3. No"}, nil},
		programs.IDCodex: {askCodexScreen, []string{"Would you like to run the following command?", "$ curl -sI https://example.com", "1. Yes, proceed", "3. No, and tell Codex"},
			[]string{"I looked at the build", "Ran git status"}},
		programs.IDOpenCode:    {ocAppPermission, []string{"Permission required", "$ go test ./...", "Allow once", "Always allow", "Reject"}, []string{"Fix the typo"}},
		programs.IDAntigravity: {askFixture(t, "agentsview", "testdata", "antigravity", "04-perm-later.txt"), []string{"Run this command?", "ls", "1. Yes, run command", "4. No, cancel"}, []string{"tell me how many files"}},
		programs.IDGrok:        {askFixture(t, "tmuxdesk", "testdata", "grok", "trust-question.txt"), []string{"Do you trust the contents of this directory?", "Yes, proceed", "No, quit"}, nil},
		programs.IDMuse:        {askFixture(t, "tmuxdesk", "testdata", "muse", "trust-120.txt"), []string{"Do you trust this workspace?", "1. Trust and continue", "2. Quit"}, nil},
	} {
		k := programs.ByID(id)
		t.Run(k.Name, func(t *testing.T) {
			e, name := askScene(t, k, c.screen)
			e.pollAndSettle(t)
			check := func(where, got string) {
				t.Helper()
				flat := strings.Join(strings.Fields(got), " ")
				for _, w := range c.want {
					if !strings.Contains(flat, w) {
						t.Errorf("%s: no %q:\n%s", where, w, got)
					}
				}
				for _, w := range append([]string{askOldWords}, c.never...) {
					if strings.Contains(flat, w) {
						t.Errorf("%s: %q is not what it asks:\n%s", where, w, got)
					}
				}
			}
			panel := pagePanel(e.m)
			if !strings.HasPrefix(panel, name+" · ") || !strings.Contains(panel, "asks you") {
				t.Errorf("the panel is about %q", panel)
			}
			check("panel", panel)
			t.Logf("\n%s", panel)
			send(e.m, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
			check("page", pagePanelBody(e.m))
		})
	}
}

func pagePanelBody(m *Model) string {
	_, after, _ := strings.Cut(oneScreenText(m), "▸ ")
	return after
}

func TestThePipelineSaysSoWhenAQuestionCannotBeRead(t *testing.T) {
	for id, screen := range map[string]string{
		programs.IDClaudeCode: "  a dialog Arbor does not know\n",
		programs.IDCodex:      "  a cut screen\n" + strings.Repeat("  $ more\n", 80) + "  Press enter to confirm or esc to cancel\n",
		programs.IDMuse:       askMuseScreen,
		programs.IDOpenCode:   strings.Replace(ocAppPermission, "┃  $ go test ./...\n", "┃  $ go test ./...\n"+strings.Repeat("┃  more of a long command\n", 12), 1),
	} {
		k := programs.ByID(id)
		t.Run(k.Name, func(t *testing.T) {
			e, _ := askScene(t, k, screen)
			e.pollAndSettle(t)
			for range 2 {
				got := pagePanelBody(e.m)
				if !strings.Contains(got, "waiting for your answer in its pane") || strings.Contains(got, askOldWords) || strings.Contains(got, "more of a long") || strings.Contains(got, "a cut screen") || strings.Contains(got, "old table") {
					t.Errorf("got:\n%s", got)
				}
				send(e.m, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
			}
		})
	}
}

func TestThePipelineNeverShowsOneAgentsQuestionUnderAnother(t *testing.T) {
	e, _ := askScene(t, programs.ByID(programs.IDClaudeCode), askClaudeScreen)
	e.pollAndSettle(t)
	in := e.m.agents.Inner()
	for i := range in.Sessions {
		if in.Sessions[i].ID == "i0000002" {
			in.Sessions[i].State, in.Sessions[i].Reason = "needs you", "waiting for your permission"
		}
	}
	diaChoose(t, e.m, "arbor-live-two")
	if got := pagePanel(e.m); strings.Contains(got, "ls -la") || strings.Contains(got, askOldWords) || !strings.HasPrefix(got, "arbor-live-two · ") {
		t.Errorf("got %q", got)
	}
}

func foldedWorkerScene(t *testing.T, k programs.Kind) (*previewEnv, agentsview.Row) {
	t.Helper()
	e := newInboxPreviewEnv(t, treeIdleScreen)
	name := "arbor-live-two"
	if !k.IsClaudeCode() {
		name = "kid"
		e.setPanes(askPaneLine(k, name, e.a.Path))
		e.pollAndSettle(t)
	}
	in := e.m.agents.Inner()
	p := in.Projects[e.a.ID]
	p.Workers = []workspace.WorkerLink{{Name: name, Parent: "plain-terminal"}}
	in.Projects[e.a.ID] = p
	foldAndChoose(t, e, name)
	for _, r := range e.m.agents.InboxRows() {
		if r.TmuxName == name {
			return e, r
		}
	}
	t.Fatalf("no row for %s", name)
	return nil, agentsview.Row{}
}

func foldAndChoose(t *testing.T, e *previewEnv, name string) {
	t.Helper()
	for i := 0; i < 6 && e.m.one.overlay == ovPipeline; i++ {
		send(e.m, keyMsg("esc"))
	}
	if e.m.one.overlay != ovNone {
		t.Fatalf("page %d is still open: %s", e.m.one.overlay, screenOf(e.m))
	}
	e.m.agents.Inner().CrewOpen = nil
	for _, r := range e.m.agents.AgentRows() {
		if r.TmuxName == name {
			t.Fatalf("%s is not folded: %v", name, rowNames(e.m))
		}
	}
	feed(e.m, command(e.m, "pipeline"))
	diaChoose(t, e.m, name)
}

func TestThePipelinesKeysReachAWorkerWhoseLineIsFolded(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			e, row := foldedWorkerScene(t, k)
			for _, key := range []string{"r", "A", "w", "D", "b", "u", "P", "m", "a", "enter", "space enter"} {
				foldAndChoose(t, e, row.TmuxName)
				e.m.notice = ""
				last := key
				if key == "space enter" {
					send(e.m, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
					last = "enter"
				}
				_, cmd := e.m.Update(keyMsg(last))
				if strings.Contains(e.m.notice, "on the list any more") {
					t.Errorf("%s: %q", key, e.m.notice)
				}
				if cur, ok := e.m.agents.CursorRow(); !ok || cur.Key != row.Key {
					t.Errorf("%s: the cursor is on %q, want %q (notice %q)", key, cur.Key, row.Key, e.m.notice)
				}
				if key == "r" {
					feed(e.m, cmd)
				}
			}
		})
	}
}

func TestThePipelineStillSaysWhenAnAgentIsGone(t *testing.T) {
	e, row := foldedWorkerScene(t, programs.ByID(programs.IDCodex))
	if e.m.agents.PointAtPipelineAgent(row.Key+"-gone", "") {
		t.Error("an agent that is not there was pointed at")
	}
}

func TestThePipelineReadsNoMorePanesThanTheList(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			screen := treePermScreen
			if !k.IsClaudeCode() {
				screen = ocAppIdle
			}
			e, name := askScene(t, k, screen)
			reads := func() int {
				before := len(e.tmuxCallsNamed(t, "capture-pane"))
				e.pollAndSettle(t)
				return len(e.tmuxCallsNamed(t, "capture-pane")) - before
			}
			reads()
			open := reads()
			send(e.m, keyMsg("esc"))
			e.pollAndSettle(t)
			if e.m.pipe.look {
				t.Fatal("the page did not close")
			}
			for _, r := range e.m.agents.InboxRows() {
				if r.TmuxName == name && !e.m.agents.PointAtAgent(r.Key) {
					t.Fatal("the agent is not on the list")
				}
			}
			reads()
			if closed := reads(); open > closed {
				t.Errorf("%d reads a poll with the page open, %d on the list", open, closed)
			}
		})
	}
}

func TestAWorkerIsReachedWhenAnotherProjectHasALeadOfThatName(t *testing.T) {
	e := newInboxPreviewEnv(t, treeIdleScreen)
	e.listing(
		interactive("i0000001", "x", e.a.Path, 500, "working", "busy"),
		interactive("i0000002", "y", e.b.Path, 700, "working", "busy"),
		interactive("i0000003", "plain-terminal", e.a.Path, 900, "working", "busy"),
		interactive("i0000004", "plain-terminal", e.b.Path, 910, "working", "busy"),
	)
	e.pollAndSettle(t)
	in := e.m.agents.Inner()
	p := in.Projects[e.b.ID]
	p.Workers = []workspace.WorkerLink{{Name: "arbor-live-two", Parent: "plain-terminal"}}
	in.Projects[e.b.ID] = p
	if !e.m.agents.PointAtAgent("claude:i0000002") {
		t.Errorf("the worker was not reached: %v", rowNames(e.m))
	}
	if in.CrewOpen["claude:i0000003"] {
		t.Error("the other project's line was opened")
	}
}
