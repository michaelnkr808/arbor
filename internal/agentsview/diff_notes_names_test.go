package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestNoteBoxNamesItsProgramForOneLine(t *testing.T) {
	cases := []struct {
		program string
		want    string
	}{
		{"agy", "(Antigravity gets one line)"},
		{tmuxdesk.ProgramCodex, "(Codex gets one line)"},
		{tmuxdesk.ProgramClaude, ""},
	}
	for _, c := range cases {
		s, _, _, _ := newState(t)
		s.agents.Notes.Box = noteBox{Open: true, Program: c.program}
		more := s.noteBoxLines(80)[1]
		if c.want == "" {
			if strings.Contains(more, "one line)") {
				t.Errorf("%q: a Claude note says %q", c.program, more)
			}
			continue
		}
		if !strings.HasSuffix(more, c.want) {
			t.Errorf("%q: got %q, want it to end in %q", c.program, more, c.want)
		}
	}
}
