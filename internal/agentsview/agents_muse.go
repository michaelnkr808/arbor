package agentsview

import "github.com/michaelnkr808/arbor/internal/tmuxdesk"

func MuseScreen(screen string) (CodexState, string) {
	state, model := tmuxdesk.MuseScreen(screen)
	switch state {
	case tmuxdesk.MuseAsking:
		return CodexNeedsYou, model
	case tmuxdesk.MuseWorking:
		return CodexWorking, model
	case tmuxdesk.MuseIdle:
		return CodexIdle, model
	case tmuxdesk.MuseUnknown:
	}
	return CodexStarting, model
}

func MuseAsks(screen string) string { return tmuxdesk.MuseQuestion(screen) }
