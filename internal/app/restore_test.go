package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Restoring agents a restart stopped, on the one screen: the dim row, the
// bottom line's count, R's y/n (which, like every confirm, takes no answer
// before it was drawn), and a y that reaches the restore.
func TestOneScreenRAsksOnceAndYOnlyCountsOnceTheQuestionWasDrawn(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	n, err := m.tree.AddAgentNode(tree.RootID, "bright-moss", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime = "term-a", true, tree.RuntimeClaude
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "bright-moss", "%1", 100
	n.ResumeID, n.ClaudeCwd, n.StoppedByRestart = "conv-a", t.TempDir(), true
	// tmux and claude "found" (any program on PATH), and a stand-in for the
	// tmux step, so the restore can be asked for without a real tmux.
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin = "sh", "sh"
	m.agents.EnableDesk(d)
	// The conversation belongs to the agent's folder, and ps answers cleanly
	// that nothing runs it.
	m.userHome = t.TempDir()
	real, err := filepath.EvalSymlinks(n.ClaudeCwd)
	if err != nil {
		t.Fatal(err)
	}
	transcripts := filepath.Join(m.userHome, ".claude", "projects", crew.Slug(real))
	if err := os.MkdirAll(transcripts, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(transcripts, "conv-a.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.agents.SetOutsideOps(t.TempDir(), func(pid int) (string, error) {
		if pid == os.Getpid() {
			return "Sat Nov 14 09:00:00 2026", nil
		}
		return "", errors.New("not running")
	}, nil)
	var asked []tmuxdesk.StartOptions
	m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		asked = append(asked, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%9", PID: 9}, true, nil
	})

	screen := screenOf(m)
	if !strings.Contains(screen, "bright-moss") || !strings.Contains(screen, "restart") {
		t.Fatalf("no dim row for the stopped agent:\n%s", screen)
	}
	press(m, "R")
	if !m.tv.RestorePending() {
		t.Fatalf("R did not ask; notice %q", m.notice)
	}
	press(m, "y") // typed before the question was ever drawn
	if !m.tv.RestorePending() {
		t.Fatal("y answered a question that was never on screen")
	}
	if bottom := bottomLine(m); !strings.Contains(bottom, "Restore 1 agent? y/n") {
		t.Fatalf("bottom line = %q", bottom)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if m.tv.RestorePending() || cmd == nil {
		t.Fatalf("y after the draw: pending %v, no command %v, notice %q", m.tv.RestorePending(), cmd == nil, m.notice)
	}
	runRestoreCmds(m, cmd)
	if len(asked) != 1 || asked[0].Resume != "conv-a" || asked[0].Name != "bright-moss" || asked[0].Dir != n.ClaudeCwd {
		t.Fatalf("the restore asked tmux for %+v; notice %q", asked, m.notice)
	}
	if n.StoppedByRestart || n.Process.TmuxPane != "%9" || n.Process.TmuxPID != 9 {
		t.Errorf("node after the restore: %+v", n)
	}
}

// The bug as a user hit it: an agent started and never spoken to has no
// transcript, and a restart stopped it. R then y used to fail with "no
// transcript ... can't be resumed" and leave its row on "restart" for good.
// Now it starts fresh (no --resume), its row leaves "restart", and its empty
// conversation id is set aside so a second restart can't start it fresh again.
func TestOneScreenRStartsASilentAgentFresh(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	sc := oneScene(t, 120, 30)
	m := sc.m
	n, err := m.tree.AddAgentNode(tree.RootID, "silent", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime, n.AgentModel = "term-s", true, tree.RuntimeClaude, "haiku"
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "silent", "%1", 100
	n.ResumeID, n.ClaudeCwd, n.StoppedByRestart = "conv-silent", t.TempDir(), true
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin = "sh", "sh"
	m.agents.EnableDesk(d)
	// Claude Code has session folders (another agent spoke), but none holds
	// this conversation: it was never written.
	m.userHome = t.TempDir()
	if err := os.MkdirAll(filepath.Join(m.userHome, ".claude", "projects", "someone-else"), 0o755); err != nil {
		t.Fatal(err)
	}
	m.agents.SetOutsideOps(t.TempDir(), func(pid int) (string, error) {
		if pid == os.Getpid() {
			return "Sat Nov 14 09:00:00 2026", nil
		}
		return "", errors.New("not running")
	}, nil)
	var asked []tmuxdesk.StartOptions
	m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		asked = append(asked, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%9", PID: 9}, false, nil
	})
	if screen := screenOf(m); !strings.Contains(screen, "silent") || !strings.Contains(screen, "restart") {
		t.Fatalf("no dim row for the stopped agent:\n%s", screen)
	}
	press(m, "R")
	if !m.tv.RestorePending() {
		t.Fatalf("R did not ask; notice %q", m.notice)
	}
	screenOf(m) // the question is drawn before y counts
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	runRestoreCmds(m, cmd)
	if len(asked) != 1 || asked[0].Resume != "" || asked[0].Name != "silent" || asked[0].Dir != n.ClaudeCwd || asked[0].Model != "haiku" || asked[0].SessionID == "" || asked[0].SessionID == "conv-silent" {
		t.Fatalf("the restore asked tmux for %+v; notice %q", asked, m.notice)
	}
	if n.StoppedByRestart || n.Process.TmuxPane != "%9" || n.Process.TmuxPID != 9 {
		t.Errorf("node after the restore: %+v; notice %q", n, m.notice)
	}
	// The empty conversation is set aside, and the new one is known at once
	// by the new id the start gave it.
	if n.ResumeID != asked[0].SessionID || n.GivenID != asked[0].SessionID || !slices.Contains(n.PrevResumeIDs, "conv-silent") {
		t.Errorf("the empty conversation was not set aside for the new one: %q %q %q", n.ResumeID, n.GivenID, n.PrevResumeIDs)
	}
	if !strings.Contains(m.notice, "started fresh") {
		t.Errorf("notice %q", m.notice)
	}
	for _, line := range strings.Split(screenOf(m), "\n") {
		if strings.Contains(line, "silent") && strings.Contains(line, "restart") {
			t.Errorf("its row is still on restart: %q", line)
		}
	}
}

// runRestoreCmds runs a command and every command its messages lead to, feeding each
// message back into Update like Bubbletea does (a batch's and a sequence's
// commands included).
func runRestoreCmds(m *Model, cmd tea.Cmd) {
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0 && steps < 200; steps++ {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		msg := c()
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		// tea.Sequence's message is an unexported list of commands.
		if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeOf(tea.Cmd(nil)) {
			for i := 0; i < v.Len(); i++ {
				queue = append(queue, v.Index(i).Interface().(tea.Cmd))
			}
			continue
		}
		if _, isTick := msg.(agentsview.ClaudeTickMsg); isTick {
			continue // the poll loop is not part of this test
		}
		_, next := m.Update(msg)
		queue = append(queue, next)
	}
}
