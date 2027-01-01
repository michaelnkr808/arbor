package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const grokReasonRunes = 200

func GrokScreen(screen string) (CodexState, string) {
	model := tmuxdesk.GrokModel(screen)
	switch tmuxdesk.GrokNotIdle(screen) {
	case tmuxdesk.GrokAsksWhy, tmuxdesk.GrokLimitWhy:
		return CodexNeedsYou, model
	case tmuxdesk.GrokWorkingWhy:
		return CodexWorking, model
	case "", tmuxdesk.GrokDraftWhy, tmuxdesk.GrokMenuWhy, tmuxdesk.GrokUnfocusedWhy:
		return CodexIdle, model
	}
	return CodexStarting, ""
}

func GrokAsks(screen string) string {
	if limit := tmuxdesk.GrokLimit(screen); limit != "" {
		return common.CleanLine(limit, grokReasonRunes)
	}
	if tmuxdesk.GrokNotIdle(screen) != tmuxdesk.GrokAsksWhy {
		return ""
	}
	return common.CleanLine(tmuxdesk.GrokAsking(screen), grokReasonRunes)
}
