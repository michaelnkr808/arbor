package agentsview

import (
	"cmp"
	"context"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

func ToldIn(ctx context.Context) string { return cmp.Or(HandoverIn(ctx), firstTurnIn(ctx)) }

func (m *State) handedAgain(ctx context.Context, k programs.Kind, id string, fresh bool) startPos {
	owed := tracking.HandoverIn(ctx)
	switch home := m.host.UserHome(); {
	case owed.Text == "":
		return startPos{}
	case fresh:
		if k.Unused == programs.UnusedWithoutTranscript && owed.Conv != "" && !transcriptNowhere(home, owed.Conv) {
			return startPos{}
		}
	case k.Unused != programs.UnusedInDatabase || id != owed.Conv || !tokens.OpenCodeUnused(tokens.OpenCodeDB(home), id):
		return startPos{}
	}
	return startPos{handover: owed.Text}
}

func (m *State) briefedAgain(opts tmuxdesk.StartOptions, pos startPos, before string) (tmuxdesk.StartOptions, string) {
	if pos.handover == "" {
		return m.briefedKeeping(opts, before)
	}
	return m.composed(opts, "", m.TeamOn(), keepFor{none: true, ids: []string{before}}, pos)
}

func toldAgain(ctx context.Context, pos startPos) {
	if pos.handover != "" {
		tracking.HandoverTold(ctx)
	}
}
