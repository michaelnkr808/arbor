package app

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

// A paused record of a program Arbor does not know shows its own (cleaned)
// word after its name on the screen, so it never looks like a paused Claude
// agent; a narrow screen cuts the word before the name, and a word written
// to the file with control characters in it is never drawn as written.
func TestAPausedUnknownRecordShowsItsWord(t *testing.T) {
	p := newPauseEnv(t)
	p.node("solo").AgentRuntime = "zzz"
	p.node("spec").AgentRuntime = "zz\x1b[31mred"
	p.pauseOf(t, "solo", "spec")
	p.m.showViewRaw(common.ViewAgents)

	p.m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	wide := oneScreenText(p.m)
	var solo, spec, boss string
	for _, l := range strings.Split(wide, "\n") {
		switch {
		case strings.Contains(l, "solo"):
			solo = l
		case strings.Contains(l, "spec") && !strings.Contains(l, "specialist"):
			spec = l
		case strings.Contains(l, "boss"):
			boss = l
		}
	}
	if !strings.Contains(solo, "solo zzz · unknown program") {
		t.Errorf("the paused unknown record's line does not show its word after the name: %q\n%s", solo, wide)
	}
	if !strings.Contains(spec, "spec unknown") || strings.Contains(wide, "zzred") || strings.Contains(wide, "zz[31m") {
		t.Errorf("a word with control characters is drawn as written: %q", spec)
	}
	if strings.Contains(boss, "unknown") || boss == "" {
		t.Errorf("a Claude agent's line carries the mark: %q", boss)
	}

	p.m.Update(tea.WindowSizeMsg{Width: 40, Height: 30})
	narrow := oneScreenText(p.m)
	if !strings.Contains(narrow, "solo zzz") || strings.Contains(narrow, "solo zzz · unknown program") {
		t.Errorf("a narrow screen does not cut the word (the name stays whole):\n%s", narrow)
	}
}

// Each line a person reads about a paused or restart-stopped record of a
// program other than Claude Code and Codex says so: its row shows its own
// word after the name, Enter on it gives the table's reason and the one key
// that works (d forgets it), and no Claude hint (w resumes it, P ships its
// branch, w or R restores it) shows on its row, on Enter or on the bottom
// line. Claude Code's paused row is the control.
func TestAnOtherProgramsRecordShowsNoClaudeHint(t *testing.T) {
	claudeHints := []string{"w resumes", "P ships", "w restores", "R restores"}
	for _, c := range []struct{ word, mark, reason string }{
		{"zzz", "zzz · unknown program", "Arbor doesn't know this program, so it does nothing with it"},
		{"opencode", "▢", "Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"},
		{"claude", "", ""},
	} {
		for _, stopped := range []bool{false, true} {
			p := newPauseEnv(t)
			n := p.node("solo")
			n.AgentRuntime = c.word
			if stopped {
				n.StoppedByRestart = true
				p.list(map[string]string{"solo": "gone"})
				p.poll(t)
			} else {
				p.pauseOf(t, "solo")
			}
			p.m.showViewRaw(common.ViewAgents)
			p.m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
			screen := oneScreenText(p.m)
			line := ""
			for _, l := range strings.Split(screen, "\n") {
				if strings.Contains(l, " solo") && (strings.Contains(l, "paused") || strings.Contains(l, "stopped")) {
					line = l
				}
			}
			state := "paused"
			if stopped {
				state = "stopped"
			}
			p.m.agents.SetCursorKey(agentsview.NodeRowKey(p.a.ID, n.ID))
			if row, _ := p.m.agents.CursorRow(); row.NodeID != n.ID {
				t.Fatalf("%s stopped %v: the cursor is not on its row: %+v", c.word, stopped, row.Key)
			}
			press(p.m, "enter")
			notice := p.m.notice
			if c.word == "claude" {
				if strings.Contains(line, "unknown") || stopped == false && notice != "Paused: w resumes it, P ships its branch" {
					t.Errorf("claude stopped %v: line %q, notice %q", stopped, line, notice)
				}
				continue
			}
			if !strings.Contains(line, "solo "+c.mark) || !strings.Contains(line, state) {
				t.Errorf("%s stopped %v: its line does not show its word: %q\n%s", c.word, stopped, line, screen)
			}
			if notice != c.reason+". d forgets it" {
				t.Errorf("%s stopped %v: Enter says %q", c.word, stopped, notice)
			}
			// A record with its own worktree: Enter says the worktree and branch stay.
			n.WorktreePath, n.WorktreeBranch = t.TempDir(), "arbor/solo"
			press(p.m, "enter")
			if want := c.reason + ". d forgets it; its worktree and branch are kept"; p.m.notice != want {
				t.Errorf("%s stopped %v, with a worktree: Enter says %q, want %q", c.word, stopped, p.m.notice, want)
			}
			for _, h := range claudeHints {
				if strings.Contains(notice, h) || strings.Contains(screen, h) {
					t.Errorf("%s stopped %v: a Claude hint %q shows (notice %q)\n%s", c.word, stopped, h, notice, screen)
				}
			}
		}
	}
}

// A running record of a program this build can't see alive outlives the
// app's polls unchanged, with its process listed and with it gone: it is a
// later Arbor's, and only d forgets it.
func TestARunningRecordThisBuildCantSeeOutlivesThePolls(t *testing.T) {
	for _, word := range []string{"zzz"} {
		p := newPauseEnv(t)
		n := p.node("solo")
		n.AgentRuntime = word
		before, _ := json.Marshal(n)
		for i := 0; i < 4; i++ {
			p.list(nil)
			p.poll(t)
		}
		p.list(map[string]string{"solo": "gone"})
		for i := 0; i < 8; i++ {
			p.poll(t)
		}
		got := p.m.tree.Get(n.ID)
		after, _ := json.Marshal(got)
		if got == nil || !bytes.Equal(before, after) {
			t.Errorf("%s: the record changed:\n%s\n%s", word, before, after)
		}
	}
}
