package agentops

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

// This file lets another part of Arbor restart a chosen set of agents with
// :restart's own plan and steps: the MCP tab's offer to restart the agents
// that keep an old list of MCP servers (docs/reference/mcp.md).
//
// The idea in plain words: the caller asks its own y/n, which names the
// agents a restart would restart now (PlanRestartKeys: :restart's plan over
// those agents, with every refusal :restart has) and the ones it leaves alone
// with why. y restarts only the agents the question named for a restart
// (RestartKeysNow). It plans once more over just those, so it can only drop
// one that can't be restarted any more (it started working meanwhile, say);
// it never adds one, not even an agent the question left alone that is free
// by then. Each one dropped is named with its reason in the run's last line.

// RestartLeft is an agent a restart leaves alone, with the reason.
type RestartLeft struct{ Name, Why string }

// RestartPick is an agent a restart would restart: its row key and name.
type RestartPick struct{ Key, Name string }

// rowsFor are the listed agents with these row keys.
func (m *State) rowsFor(keys []string) []RestartRow {
	want := map[string]bool{}
	for _, k := range keys {
		want[k] = true
	}
	var rows []RestartRow
	for _, r := range m.host.RestartRows() {
		if want[r.Key] {
			rows = append(rows, r)
		}
	}
	return rows
}

// skippedOf are the agents a plan leaves alone that its last line does not
// name by itself (finalNotice names Refused and LeftRunning), with why.
func skippedOf(run *restartRun) []RestartLeft {
	named := map[string]bool{}
	for _, f := range run.Refused {
		named[f.Name] = true
	}
	for _, n := range run.LeftRunning {
		named[n] = true
	}
	for _, o := range run.Others {
		named[o.Name] = true
	}
	var out []RestartLeft
	for _, s := range run.Skipped {
		if named[s.Name] {
			continue
		}
		out = append(out, RestartLeft{Name: s.Name, Why: s.Why})
	}
	if run.Workers > 0 {
		out = append(out, RestartLeft{Name: common.Plural(run.Workers, "crew worker"), Why: "they belong to their leads"})
	}
	return out
}

// leftOf are all the agents a plan leaves alone, each with its reason.
func leftOf(run *restartRun) []RestartLeft {
	out := skippedOf(run)
	for _, f := range run.Refused {
		out = append(out, RestartLeft{Name: f.Name, Why: f.Why})
	}
	for _, n := range run.LeftRunning {
		out = append(out, RestartLeft{Name: n, Why: "another copy of its conversation is open"})
	}
	for _, o := range run.Others {
		out = append(out, RestartLeft{Name: o.Name, Why: otherSkipWhy(o.Why)})
	}
	return out
}

// restartKeysRefusal is why no restart can start now ("" when one can):
// another pane is open, or the agent list was not read yet. The caller says
// it before it asks anything.
func (m *State) restartKeysRefusal(keys []string) string {
	switch {
	case m.fold != nil:
		if why := m.paneRefusal(); why != paneOpenWords {
			return why + "; nothing was asked"
		}
		return paneOpenWords + " (Esc closes it); nothing was asked"
	case m.listNotReadFor(m.rowsFor(keys)):
		return agentListNotRead
	case m.newStartUnderWay():
		return startUnderWay + "; nothing was asked"
	}
	return ""
}

// PlanRestartKeys is what a restart of the agents with these row keys would
// do now: the ones it would restart, and the ones it leaves alone with the
// reason. refuse is why nothing can be restarted now at all (another pane is
// open): then the caller asks nothing. It changes nothing.
func (m *State) PlanRestartKeys(keys []string) (restart []RestartPick, left []RestartLeft, refuse string) {
	if why := m.restartKeysRefusal(keys); why != "" {
		return nil, nil, why
	}
	run := m.planRestartAll(m.rowsFor(keys))
	for _, it := range run.Items {
		restart = append(restart, RestartPick{Key: it.Row.Key, Name: it.Row.Name})
	}
	return restart, leftOf(run), ""
}

// RestartKeysNow restarts the agents a question named for a restart
// (PlanRestartKeys), now, in the :restart pane (the caller asked). gone are
// agents the caller already dropped, with why. Each agent that can't be
// restarted any more is left alone and named, with its reason, in the run's
// last line and in the pane; none is ever added. started is false when
// nothing started: another pane is open, or none of them can be restarted
// now; the status bar says why.
func (m *State) RestartKeysNow(picks []RestartPick, gone []RestartLeft) (cmd tea.Cmd, started bool) {
	keys := make([]string, len(picks))
	for i, p := range picks {
		keys[i] = p.Key
	}
	if why := m.restartKeysRefusal(keys); why != "" {
		m.host.SetNotice(strings.Replace(why, "nothing was asked", "nothing was restarted", 1))
		return nil, false
	}
	rows := m.rowsFor(keys)
	var dropped []restartFail
	for _, g := range gone {
		dropped = append(dropped, restartFail{Name: g.Name, Why: g.Why})
	}
	listed := map[string]bool{}
	for _, r := range rows {
		listed[r.Key] = true
	}
	for _, p := range picks {
		if !listed[p.Key] {
			dropped = append(dropped, restartFail{Name: p.Name, Why: "it is not on the agent list any more"})
		}
	}
	run := m.planRestartAll(rows)
	for _, l := range skippedOf(run) {
		dropped = append(dropped, restartFail{Name: l.Name, Why: l.Why})
	}
	if len(run.Items) == 0 {
		var parts []string
		for _, l := range leftOf(&restartRun{Refused: dropped, LeftRunning: run.LeftRunning}) {
			parts = append(parts, common.CleanLine(l.Name, 30)+" ("+common.CleanLine(l.Why, 120)+")")
		}
		for _, f := range run.Refused {
			parts = append(parts, common.CleanLine(f.Name, 30)+" ("+common.CleanLine(f.Why, 120)+")")
		}
		switch {
		case len(parts) == 0 && len(run.Others) > 0:
			m.host.SetNotice(run.finalNotice())
		case len(run.Others) > 0:
			m.host.SetNotice("Nothing was restarted: " + strings.Join(parts, "; ") + "; " + run.otherWords())
		default:
			m.host.SetNotice("Nothing was restarted: " + strings.Join(parts, "; "))
		}
		return nil, false
	}
	// The last line counts the dropped ones as not restarted and names them
	// (finalNotice); the pane lists the ones this plan skipped as well.
	run.Refused = append(run.Refused, dropped...)
	m.fold = &agentFold{Phase: foldWorking, Mode: modeRestartAll, Restart: run}
	run.Next = 0
	return m.restartFrom(0), true
}
