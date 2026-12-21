package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestOneDetailShowsWhatTheAgentUsed(t *testing.T) {
	lines := RenderOneDetail(OneDetail{Name: "oc", Model: "opencode/big-pickle", Usage: "9k in · 410 out", Note: "An OpenCode agent."}, 60, 12)
	text := ansi.Strip(strings.Join(lines, "\n"))
	model, used := strings.Index(text, "Model: opencode/big-pickle"), strings.Index(text, "Used: 9k in · 410 out")
	if model < 0 || used < model || strings.Index(text, "An OpenCode agent.") < used {
		t.Errorf("detail:\n%s", text)
	}
	if strings.Contains(ansi.Strip(strings.Join(RenderOneDetail(OneDetail{Name: "oc"}, 60, 12), "\n")), "Used:") {
		t.Error("an agent with no usage shows a Used line")
	}
}
