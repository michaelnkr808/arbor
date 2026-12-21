package agentsview

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestADigitOnAnEndedRowSaysItDidNothing(t *testing.T) {
	r := endedRig(t, nil)
	r.agentGoneShellLeft(t)
	row := r.z4Row(t)
	r.s.PointAgentsAt(row.Key)
	for _, digit := range []string{"1", "2", "9"} {
		r.h.notice = ""
		r.s.handleAgentsKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(digit)})
		if !strings.Contains(r.h.notice, "z4 has ended") || !strings.Contains(r.h.notice, digit+" did nothing") {
			t.Errorf("%s on z4's ended row says %q", digit, r.h.notice)
		}
	}
}
