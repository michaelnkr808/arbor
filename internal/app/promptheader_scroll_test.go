package app

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

// A long header of the branch question (b) scrolls with Shift+Up and
// Shift+Down.
func TestShiftArrowsScrollALongBranchQuestionHeader(t *testing.T) {
	m := newProjectEnv(t).m
	goView(m, common.ViewAgents)
	send(m, tea.WindowSizeMsg{Width: 100, Height: 24})
	p := m.agents.Prompt()
	p.Stage = agentsview.StageBranchInstruction
	var b strings.Builder
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&b, "header line %02d\n", i)
	}
	p.Header = b.String()
	first := ansi.Strip(m.View())
	if !strings.Contains(first, "header line 01") || strings.Contains(first, "header line 60") {
		t.Fatalf("the header does not start at the top:\n%s", first)
	}
	for i := 0; i < 30; i++ {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
		m.View()
	}
	down := ansi.Strip(m.View())
	if strings.Contains(down, "header line 01") || !strings.Contains(down, "header line 60") {
		t.Errorf("Shift+Down did not reach the end of the header:\n%s", down)
	}
	for i := 0; i < 30; i++ {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftUp})
		m.View()
	}
	if up := ansi.Strip(m.View()); !strings.Contains(up, "header line 01") {
		t.Errorf("Shift+Up did not come back to the top:\n%s", up)
	}
}
