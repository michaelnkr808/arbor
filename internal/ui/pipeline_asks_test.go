package ui

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func TestLinesOfACommandAreNeverGluedTogether(t *testing.T) {
	s := pipeline.Said{Kind: pipeline.SaidAsks, Exact: true, Choices: 2, Text: "Bash command\nPush it\ncd /tmp/x\ngit  push --force\nDo you want to proceed?\n1. Yes\n2. No"}
	for room := 1; room <= 7; room++ {
		got := strings.Join(askLines(s, 90, room), "\n")
		if strings.Contains(got, "/tmp/x git") || strings.Contains(got, "/tmp/xgit") {
			t.Errorf("room %d glues two lines:\n%s", room, got)
		}
		if whole := strings.Contains(got, "git  push --force") && strings.Contains(got, "2. No"); !whole && !strings.Contains(got, "…") {
			t.Errorf("room %d leaves something out and does not say so:\n%s", room, got)
		}
	}
}
