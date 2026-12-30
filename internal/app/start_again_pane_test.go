package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestListAndReportSayWhereAnAgentThatAsksWhileItStartsRuns(t *testing.T) {
	realProcesses(t)
	wAndRestart(t, func(t *testing.T, r *cutRig, _ tea.Msg, start func() tea.Cmd) {
		r.startsAfter(start(), func() {
			r.polls(1)
			r.asksIn(r.pane())
			runs := strings.Fields(r.agents()[0])
			for _, command := range []string{"list", "report"} {
				h := r.commandReads(command)
				for range 2 {
					if !h.Poll() {
						t.Fatalf("%s did not look", command)
					}
				}
				entries := 0
				for _, row := range h.Rows() {
					a, ok := row.ListAgent()
					if !ok {
						continue
					}
					entries++
					if !a.NeedsYou || a.TmuxSession != runs[0] || a.TmuxPane != runs[1] || row.Pane != runs[1] {
						t.Errorf("%s: %q needs you %v, session %q, pane %q (row %q), want %q", command, a.State, a.NeedsYou, a.TmuxSession, a.TmuxPane, row.Pane, runs[:2])
					}
				}
				if entries != 1 {
					t.Errorf("%s: %d entries, want one", command, entries)
				}
			}
		})
	})
}
