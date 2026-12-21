package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/ui"
)

// listState says each state a row draws in one fixed word, and needs_you is
// the one test Row.NeedsYou (the status note's).
func TestListStateWordsFollowTheRows(t *testing.T) {
	row := func(state string, mod func(*Row)) Row {
		r := Row{Key: "claude:x", Rank: RankOther}
		r.AgentRow = ui.AgentRow{State: state}
		if mod != nil {
			mod(&r)
		}
		return r
	}
	for name, c := range map[string]struct {
		row   Row
		state string
		needs bool
	}{
		"needs you":      {row("needs you", func(r *Row) { r.Warn, r.Rank = true, RankNeedsYou }), ListNeedsYou, true},
		"blocked lead":   {row("needs you (x blocked)", func(r *Row) { r.Warn, r.Rank = true, RankNeedsYou }), ListNeedsYou, true},
		"trust folder":   {row("trust folder", func(r *Row) { r.Warn, r.Rank = true, RankNeedsYou }), ListNeedsYou, true},
		"quiet":          {row("quiet 23m", func(r *Row) { r.Warn, r.Rank = true, RankQuiet }), ListQuiet, false},
		"asked":          {row("asked?", func(r *Row) { r.Asked, r.Rank = true, RankIdle }), ListAsked, false},
		"working":        {row("working", nil), ListWorking, false},
		"idle":           {row("idle", nil), ListIdle, false},
		"starting":       {row("starting", nil), ListStarting, false},
		"paused":         {row("paused", func(r *Row) { r.Dim = true }), ListPaused, false},
		"restart":        {row(StoppedByRestartWords, func(r *Row) { r.Dim = true }), ListRestart, false},
		"done":           {row("done", nil), ListFinished, false},
		"failed":         {row("failed", nil), ListFailed, false},
		"stopped":        {row("stopped", nil), ListStopped, false},
		"terminal":       {row("terminal", func(r *Row) { r.Dim = true }), ListTerminal, false},
		"unknown":        {row("unknown", nil), ListUnknown, false},
		"worker blocked": {row("BLOCKED", func(r *Row) { r.Worker, r.Warn, r.Rank = true, true, RankNeedsYou }), ListBlocked, false},
		"worker done":    {row("DONE", func(r *Row) { r.Worker = true }), ListFinished, false},
		"worker runs":    {row("running", func(r *Row) { r.Worker = true }), ListWorking, false},
		"faint warning":  {row("needs you", func(r *Row) { r.Dim, r.Warn, r.Rank = true, true, RankNeedsYou }), "", false},
	} {
		if got := listState(c.row); got != c.state && c.state != "" { // a faint row never needs you; its word is not promised
			t.Errorf("%s: state %q, want %q", name, got, c.state)
		}
		if got := c.row.NeedsYou(); got != c.needs {
			t.Errorf("%s: NeedsYou %v, want %v", name, got, c.needs)
		}
	}
}
