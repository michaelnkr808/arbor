package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/crew"
)

// Regression: :close on a lead said "Not closed: lead: 2 workers
// still running" with no worker process running. Both workers had ended on a
// BLOCKED report (meta.json says finished) and the lead had answered by
// starting new ones. A worker that ended is not a process that dies with its
// lead; only a worker whose meta is not finished refuses the close.
func TestCloseIgnoresWorkersThatEndedAndRefusesRunningOnes(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	id := closeIDs["spec"]
	worker := func(id string, finished bool, report crew.Report) crew.Worker {
		// Handled: the lead already answered the BLOCKED report (it started new
		// workers), so the worker no longer makes the lead need the owner.
		return crew.Worker{ID: id, Description: "job " + id, AgentType: "general-purpose", Finished: finished, SpawnDepth: 1, Report: report, Handled: report.Status == crew.ReportBlocked}
	}
	blocked := crew.Report{Status: crew.ReportBlocked, Question: "which color?", ID: "r1"}
	done := crew.Report{Status: crew.ReportDone, ID: "r2"}

	// A running worker (meta not finished): refused, with the old reason.
	m.agents.Inner().Crews = map[string]crew.Lead{id: {Workers: []crew.Worker{
		worker("w1", true, blocked), worker("w2", false, crew.Report{}),
	}}}
	selectAgent(t, m, "spec")
	colon(m, "close")
	if m.closing.phase != closeNone || !strings.Contains(m.notice, "Not closed: spec: 1 worker still running") {
		t.Fatalf("a running worker: phase %v, notice %q", m.closing.phase, m.notice)
	}

	// One worker ended BLOCKED and one ended DONE: nothing runs, so the close asks.
	m.agents.Inner().Crews = map[string]crew.Lead{id: {Workers: []crew.Worker{
		worker("w1", true, blocked), worker("w2", true, done),
	}}}
	m.notice = ""
	colon(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf("workers that ended: phase %v, notice %q", m.closing.phase, m.notice)
	}
	press(m, "n")
	if m.closing.phase != closeNone {
		t.Errorf("n did not cancel: %v", m.closing.phase)
	}
}
