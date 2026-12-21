package app

import (
	"strings"
	"testing"
)

func TestTheRefusedPastesTailNoteReadsAsASentence(t *testing.T) {
	m := oneScene(t, 120, 30).m
	m.View()
	upd(m, burst("pleaseupdatethedocs"))
	m.Update(burst("jj"))
	if !strings.HasSuffix(m.notice, "r first). The keys that came right after them were not taken either") || strings.Contains(m.notice, "(nor") {
		t.Errorf("notice %q", m.notice)
	}
}
