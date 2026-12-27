package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestALeadThatWasAWorkerIsNobodysWorkerWhileItLeads(t *testing.T) {
	for _, open := range []bool{false, true} {
		s, h, alpha := underLeadState(t, "boss")
		if err := h.ws.AddWorker(alpha.ID, "aplain", "boss"); err != nil {
			t.Fatal(err)
		}
		if err := h.ws.SwapProjectLead(alpha.ID, "w2", "boss"); err != nil {
			t.Fatal(err)
		}
		s.reloadProjectInMemory(alpha.ID)
		if open {
			openCrew(s, "claude:boss")
		}
		var rows []Row
		for _, r := range s.AgentRows() {
			if r.ProjectID == alpha.ID && !r.Head {
				rows = append(rows, r)
			}
		}
		if rows[0].Key != "claude:w2" || !s.IsLead(rows[0]) || rows[0].Indent != "" {
			t.Fatalf("open %v: first is %+v", open, rows[0])
		}
		in := indentsOf(rows)
		for key, want := range map[string]string{"claude:boss": "  ", "arbor-workers:claude:boss": "    ↳ ", "claude:spec1": "  "} {
			if got, ok := in[key]; !ok || got != want {
				t.Errorf("open %v, %s: %q (listed %v), want %q", open, key, got, ok, want)
			}
		}
		if got, ok := in["claude:aplain"]; ok != open || open && got != "      " {
			t.Errorf("open %v: the old lead's other worker is listed %v at %q", open, ok, got)
		}
		if line := findRow(t, s, "arbor-workers:claude:boss"); !strings.Contains(line.Name, "1 Arbor worker") {
			t.Errorf("open %v: the old lead's line says %q", open, line.Name)
		}
		if err := h.ws.ClearProjectLead(alpha.ID); err != nil {
			t.Fatal(err)
		}
		s.reloadProjectInMemory(alpha.ID)
		if parent, ok := s.workerParentOf(Row{Key: "claude:w2", ProjectID: alpha.ID, TmuxName: "w2"}); !ok || parent != "boss" {
			t.Errorf("with the lead cleared w2 is the worker of %q (%v)", parent, ok)
		}
	}
}

func TestEveryProgramsLeadThatWasAWorkerIsToldItLeads(t *testing.T) {
	eachToldProgram(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		r.lead(t, "plan")
		if err := r.h.ws.AddWorker(r.alpha.ID, "plan", "boss"); err != nil {
			t.Fatal(err)
		}
		if text := r.handed(t, k, "plan", "", "", startPos{}); !strings.Contains(text, "You are this project's lead") || strings.Contains(text, "You are a worker in") {
			t.Errorf("handed %q", text)
		}
	})
}

func TestASubagentWithTheLeadsNameIsNotTheLead(t *testing.T) {
	s, _, _ := underLeadState(t, "gone")
	s.agents.Crews = map[string]crew.Lead{"aplain": {Workers: []crew.Worker{worker("c1", "gone", false, crew.Report{})}}}
	openCrew(s, "claude:aplain")
	rows := s.AgentRows()
	for _, r := range rows {
		if s.IsLead(r) {
			t.Errorf("%s counts as the lead", r.Key)
		}
	}
	if up := s.UnderLead(rows, nil); len(up) != 0 {
		t.Errorf("nested under a subagent: %v", up)
	}
	if r := findRow(t, s, "claude:boss"); r.Indent != "" {
		t.Errorf("boss is indented %q", r.Indent)
	}
}

func TestACircleOfBranchesStillHangsUnderTheLead(t *testing.T) {
	s, _, _ := underLeadState(t, "boss")
	openCrew(s, "claude:spec1")
	rows := s.AgentRows()
	done := make(chan map[string]string, 1)
	go func() {
		done <- s.UnderLead(rows, map[string]string{"claude:spec1": "claude:spec2", "claude:spec2": "claude:spec1"})
	}()
	select {
	case up := <-done:
		if up["claude:w1"] != "claude:spec1" {
			t.Errorf("w1 hangs under %q", up["claude:w1"])
		}
		for _, r := range rows {
			if !isAgentRow(r) || r.Worker {
				continue
			}
			k := r.Key
			for steps := 0; k != "claude:boss" && steps < len(rows); steps++ {
				k = up[k]
			}
			if k != "claude:boss" {
				t.Errorf("%s never reaches the lead: %v", r.Key, up)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a circle of branches never ends")
	}
}

func TestTheNoticeSaysUnderTheLeadOnlyWhenTheLeadIsListed(t *testing.T) {
	s, _, _ := underLeadState(t, "gone")
	s.agents.CursorKey = "claude:spec2"
	if got := s.SetProjectSpecialist(); got != "spec2 is no longer a specialist of alpha" {
		t.Errorf("notice %q", got)
	}
}
