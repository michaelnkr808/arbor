package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func saysOfAgents(h *agentsview.Headless) []string {
	var said []string
	for _, row := range h.Rows() {
		if a, ok := row.ListAgent(); ok {
			said = append(said, strings.TrimSpace(a.Name+" "+a.State+" "+a.TmuxPane))
		}
	}
	return said
}

func (r *cutRig) answersDuring(cmd tea.Cmd, look func(answer func())) {
	r.t.Helper()
	answered := false
	for queue, steps := []tea.Cmd{cmd}, 0; len(queue) > 0 && steps < 50; steps++ {
		next := queue[0]
		queue = queue[1:]
		for _, msg := range messages(next) {
			if !strings.HasPrefix(fmt.Sprintf("%T", msg), "agentops.") {
				r.m.Update(msg)
				continue
			}
			answer := func() {
				_, then := r.m.Update(msg)
				queue = append(queue, then)
			}
			if answered || len(r.agents()) == 0 {
				answer()
				continue
			}
			look(func() {
				if !answered {
					answered = true
					answer()
				}
			})
			if !answered {
				r.t.Fatal("the look ended before the answer")
			}
		}
	}
	if n := agentNamed(r.m.tree, "keen"); !answered || n.Paused {
		r.t.Fatalf("it was not started again: %q", r.m.notice)
	}
}

func TestListAndReportSayAnAgentOnceWhileARestartStopsItsOldProcess(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.idleForARestart()
		old := r.agents()
		start := r.restartAsked()
		if n := agentNamed(onDisk(t, r.ws, r.a), "keen"); !n.Paused || !slices.Equal(r.agents(), old) {
			t.Fatalf("the record is paused: %v, and %q run, want the old process of a paused record: %q", n.Paused, r.agents(), old)
		}
		for _, command := range []string{"list", "report"} {
			r.commandSays(command+" before the old process ends", r.commandReads(command), agentsview.ListStarting)
		}
		answers := make(chan []tea.Msg, 1)
		go func() { answers <- messages(start) }()
		var got []tea.Msg
		var wrong []string
		for looks := 0; got == nil; looks++ {
			r.listClaude()
			h := r.commandReads([]string{"list", "report"}[looks%2])
			for range 2 {
				h.Poll()
			}
			if said := saysOfAgents(h); len(said) != 1 {
				wrong = append(wrong, fmt.Sprintf("look %d: %q", looks, said))
			}
			select {
			case got = <-answers:
			default:
			}
		}
		if len(wrong) > 0 {
			t.Errorf("%d answers while it is restarted do not have keen once, the first %s", len(wrong), wrong[0])
		}
		for _, msg := range got {
			r.m.Update(msg)
		}
		if n := agentNamed(r.m.tree, "keen"); n.Paused || slices.Equal(r.agents(), old) {
			t.Fatalf("it was not restarted: %q", r.m.notice)
		}
	})
}

func TestACommandThatLooksAsTheStartAnswersSaysTheAgentOnce(t *testing.T) {
	realProcesses(t)
	commands := map[string]string{"w": "list", "restart": "report"}
	wAndRestart(t, func(t *testing.T, r *cutRig, _ tea.Msg, start func() tea.Cmd) {
		command := commands["w"]
		if strings.Contains(t.Name(), "/restart/") {
			command = commands["restart"]
		}
		r.answersDuring(start(), func(answer func()) {
			if r.k.IsClaudeCode() {
				r.listing()
			}
			reads := 0
			h := r.commandReadsAfter(command, func() {
				if reads++; reads == 2 {
					answer()
				}
			})
			for range 2 {
				h.Poll()
			}
			if said := saysOfAgents(h); len(said) != 1 || r.k.IsClaudeCode() && said[0] != "keen "+agentsview.ListStarting {
				t.Errorf("%s says %q, want keen once", command, said)
			}
			r.listClaude()
			for range 2 {
				h.Poll()
			}
			if said := saysOfAgents(h); len(said) != 1 || strings.Contains(said[0], agentsview.ListStarting) {
				t.Errorf("%s then says %q, want the running keen once", command, said)
			}
		})
	})
}

func TestAnAgentWhoseRestartWasCutOffKeepsItsEntry(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.cutStop()
		r.arborGone()
		r.listClaude()
		for _, command := range []string{"list", "report"} {
			h := r.commandReads(command)
			for range 2 {
				h.Poll()
			}
			if said := saysOfAgents(h); !slices.ContainsFunc(said, func(s string) bool { return strings.HasSuffix(s, " "+r.pane()) }) {
				t.Errorf("%s says %q, want an entry of the agent that still runs in %s", command, said, r.pane())
			}
		}
	})
}
