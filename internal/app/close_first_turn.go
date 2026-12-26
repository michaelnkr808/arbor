package app

import (
	"context"
	"strings"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (m *Model) closeFirstTurn(r *closeState, k programs.Kind) func(id string) context.Context {
	ws, key, token, dir := m.ws, r.claimKey, r.token, r.dir
	lead, brief, old := r.lead, r.briefPath, closeOldSession(k, r.oldID)
	handover, start := m.closeHandover(r, old), closeIdentityContext(r)
	return func(id string) context.Context {
		_ = ws.UpdateCloseJournal(key, token, func(e *workspace.CloseJournalEntry) {
			e.Stage, e.NewID, e.Lead = workspace.CloseStarting, id, false
		})
		if !lead {
			return agentsview.WithHandover(start, handover())
		}
		return agentsview.WithFirstTurn(start, CloseFirstText(brief, newestDecisionsLog(dir), old))
	}
}

func closeOldSession(k programs.Kind, id string) string {
	words := k.Launch().Export
	if id == "" || len(words) == 0 {
		return ""
	}
	return k.Name + "'s session " + id + ", which \"" + strings.Join(append([]string{k.Program}, programs.Filled(words, id, "")...), " ") + "\" prints,"
}
