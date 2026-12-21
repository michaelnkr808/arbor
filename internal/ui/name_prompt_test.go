package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTheNamePromptIsABoxWithTheInputTheWarningAndTheKeys(t *testing.T) {
	p := NamePrompt{
		Where:   "Start in: Notes  ~/Notes",
		Input:   "Name: sunny-oak",
		Hints:   Hints("Esc cancel", "↵ new worktree", "^F project folder"),
		Warning: "OpenCode does not ask before it edits files or runs commands",
	}
	for _, size := range [][2]int{{80, 24}, {120, 40}, {220, 60}} {
		out := ansi.Strip(RenderNamePrompt(p, size[0], size[1]))
		if rows := strings.Split(out, "\n"); len(rows) != size[1] {
			t.Errorf("%v: %d rows", size, len(rows))
		}
		for _, want := range []string{"Name the agent", "Start in: Notes", "Name: sunny-oak", "OpenCode does not ask", "↵ new worktree", "^F project folder", "Esc cancel"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v: %q is missing:\n%s", size, want, out)
			}
		}
		if !NamePromptFits(p, size[0], size[1]) {
			t.Errorf("%v: the warning does not fit", size)
		}
	}
	if NamePromptFits(p, 80, 4) {
		t.Error("a window too short for the warning said it fits")
	}
	if out := ansi.Strip(RenderNamePrompt(p, 80, 3)); !strings.Contains(out, "Name: sunny-oak") {
		t.Errorf("a three row window lost the typed name:\n%s", out)
	}
}

func TestAFloatingMessageNeverHidesTheCursorRow(t *testing.T) {
	var rows []OneRow
	for i := 0; i < 40; i++ {
		rows = append(rows, OneRow{Kind: OneAgent, Letter: "a", Name: fmt.Sprintf("agent-%02d", i), State: "idle", Selected: i == 39})
	}
	s := OneScreen{Rows: rows, Title: "arbor", Width: 80, Height: 24, Bottom: "one\ntwo\nthree", Float: 2}
	out := strings.Split(ansi.Strip(RenderOneScreen(s)), "\n")
	if len(out) != 24 {
		t.Fatalf("%d rows", len(out))
	}
	found := -1
	for i, r := range out[:24-1-s.Float] {
		if strings.Contains(r, "agent-39") {
			found = i
		}
	}
	if found < 0 {
		t.Errorf("the cursor row is hidden under the message:\n%s", strings.Join(out, "\n"))
	}
}

func TestAMessageThatFloatsLeavesTheListsHeightAlone(t *testing.T) {
	var rows []OneRow
	for i := 0; i < 40; i++ {
		rows = append(rows, OneRow{Kind: OneAgent, Letter: "a", Name: fmt.Sprintf("agent-%02d", i), State: "idle"})
	}
	one := OneScreen{Rows: rows, Title: "arbor", Width: 80, Height: 24, Bottom: "Closed the agent."}
	long := one
	long.Bottom = "Could not close it.\nThe session is still running because tmux did not answer.\nTry again in a moment."
	long.Float = 2
	a := strings.Split(ansi.Strip(RenderOneScreen(one)), "\n")
	b := strings.Split(ansi.Strip(RenderOneScreen(long)), "\n")
	if len(a) != 24 || len(b) != 24 {
		t.Fatalf("rows %d and %d", len(a), len(b))
	}
	for i := 0; i < 24-1-2; i++ {
		if a[i] != b[i] {
			t.Errorf("row %d changed: %q became %q", i, a[i], b[i])
		}
	}
	whole := strings.Join(b[21:], " ")
	for _, word := range strings.Fields(long.Bottom) {
		if !strings.Contains(whole, word) {
			t.Errorf("the word %q of the message is not on screen:\n%s", word, strings.Join(b, "\n"))
		}
	}
}
