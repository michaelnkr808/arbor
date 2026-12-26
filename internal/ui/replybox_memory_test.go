package ui

import (
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func liveHeap() int64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

func TestTypingALongReplyKeepsLittleMemory(t *testing.T) {
	in := NewReplyArea()
	in.Focus()
	before := liveHeap()
	for range 1200 {
		UpdateReplyArea(&in, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	}
	if grown := liveHeap() - before; grown > 2<<20 {
		t.Errorf("1200 typed characters hold %d KB", grown>>10)
	}
	if in.Value() != strings.Repeat("a", 1200) {
		t.Error("the typed text changed")
	}
}

func TestTheReplyEditorStillTakesManyLines(t *testing.T) {
	in := NewReplyArea()
	if in.Focused() {
		t.Error("a new editor has the keyboard")
	}
	in.Focus()
	for range 700 {
		UpdateReplyArea(&in, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
		UpdateReplyArea(&in, tea.KeyMsg{Type: tea.KeyCtrlJ})
	}
	if n := in.LineCount(); n != 701 {
		t.Errorf("%d lines after 700 new lines", n)
	}
}

func TestTypingUnderALongPasteWrapsOnlyItsOwnLine(t *testing.T) {
	for _, lines := range []int{100, 1000, 3000} {
		in := NewReplyArea()
		in.Focus()
		in.SetWidth(80)
		var paste strings.Builder
		for i := range lines {
			paste.WriteString(strings.Repeat("word ", 12))
			paste.WriteString(strings.Repeat("x", i%40))
			paste.WriteString(string(rune('a'+i%26)) + string(rune('a'+i/26%26)) + string(rune('a'+i/676)) + "\n")
		}
		UpdateReplyArea(&in, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(paste.String()), Paste: true})
		key := func() { UpdateReplyArea(&in, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}}) }
		key()
		perLine := testing.AllocsPerRun(20, key) / float64(lines)
		t.Logf("%d lines: %.1f allocations per line and key", lines, perLine)
		if perLine > 40 {
			t.Errorf("%d lines: a key makes %.0f allocations per line, so every line is wrapped again", lines, perLine)
		}
	}
}
