package agentsview

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func underLeadState(t *testing.T, lead string) (*State, *fakeHost, workspace.Project) {
	t.Helper()
	s, h, alpha := positionsState(t, lead, "aplain", "boss", "spec1", "spec2", "w1", "w2")
	pane := func(name string, k programs.Kind) CodexPane {
		return CodexPane{Name: name, State: CodexIdle, PaneID: "%9" + name, Path: alpha.Path, Runtime: k.Runtime, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true}
	}
	for _, k := range programs.All() {
		p := pane("x-"+k.ID, k)
		switch {
		case k.IsClaudeCode():
		case k.IsOpenCode():
			s.agents.OpenCodePanes = append(s.agents.OpenCodePanes, p)
		case k.Limited():
			s.agents.BasicPanes = append(s.agents.BasicPanes, p)
		default:
			s.agents.CodexPanes = append(s.agents.CodexPanes, p)
		}
	}
	s.agents.Crews = map[string]crew.Lead{
		"aplain": {Workers: []crew.Worker{worker("c1", "other", false, crew.Report{})}},
	}
	if lead == "" {
		return s, h, alpha
	}
	for _, n := range []string{"spec1", "spec2"} {
		if err := h.ws.AddSpecialist(alpha.ID, n); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.ws.AddWorker(alpha.ID, "w1", "spec1"); err != nil {
		t.Fatal(err)
	}
	if err := h.ws.AddWorker(alpha.ID, "w2", "boss"); err != nil {
		t.Fatal(err)
	}
	s.reloadProjectInMemory(alpha.ID)
	return s, h, alpha
}

func indentsOf(rows []Row) map[string]string {
	out := map[string]string{}
	for _, r := range rows {
		if !r.Head && r.Key != "" {
			out[r.Key] = r.Indent
		}
	}
	return out
}

func TestEveryAgentOfALedProjectIsOneStepInUnderTheLead(t *testing.T) {
	s, _, alpha := underLeadState(t, "boss")
	openCrew(s, "claude:aplain")
	openCrew(s, "claude:spec1")
	openCrew(s, "claude:boss")
	var rows []Row
	for _, r := range s.AgentRows() {
		if r.ProjectID == alpha.ID && !r.Head {
			rows = append(rows, r)
		}
	}
	if rows[0].Key != "claude:boss" {
		t.Fatalf("first is %s", rows[0].Key)
	}
	got := indentsOf(rows)
	want := map[string]string{
		"claude:boss": "", "arbor-workers:claude:boss": "  ↳ ", "claude:w2": "    ",
		"claude:spec1": "  ", "arbor-workers:claude:spec1": "    ↳ ", "claude:w1": "      ",
		"claude:spec2": "  ", "claude:aplain": "  ", workersKey("claude:aplain"): "    ↳ ", "worker:aplain:c1": "    ↳ ",
	}
	for key, indent := range want {
		if in, ok := got[key]; !ok || in != indent {
			t.Errorf("%s: %q (listed %v), want %q", key, in, ok, indent)
		}
	}
	for _, r := range rows {
		if strings.HasPrefix(r.Name, "x-") && r.Indent != "  " {
			t.Errorf("%s stands outside: %q", r.Name, r.Indent)
		}
	}
	at := func(key string) int { return slices.IndexFunc(rows, func(r Row) bool { return r.Key == key }) }
	if !(at("claude:spec1") < at("claude:w1") && at("claude:w1") < at("claude:spec2") && at("claude:spec2") < at("claude:aplain")) {
		t.Errorf("order: %v", rows)
	}
	up := s.UnderLead(rows, map[string]string{"claude:spec2": "claude:gone", "claude:boss": "claude:aplain"})
	for key, parent := range map[string]string{"claude:boss": "", "claude:w1": "claude:spec1", "claude:w2": "claude:boss", "claude:spec2": "claude:boss", "claude:aplain": "claude:boss"} {
		if up[key] != parent {
			t.Errorf("%s hangs under %q, want %q", key, up[key], parent)
		}
	}
	for _, r := range rows {
		if strings.HasPrefix(r.Name, "x-") && up[r.Key] != "claude:boss" {
			t.Errorf("%s hangs under %q", r.Name, up[r.Key])
		}
	}
}

func TestTakingTheSpecialistMarkOffLeavesTheAgentUnderTheLead(t *testing.T) {
	s, _, _ := underLeadState(t, "boss")
	s.agents.CursorKey = "claude:spec2"
	if got := s.SetProjectSpecialist(); got != "spec2 is no longer a specialist of alpha. It stays under boss" {
		t.Errorf("notice %q", got)
	}
	r := findRow(t, s, "claude:spec2")
	if s.IsSpecialist(r) || r.Indent != "  " {
		t.Errorf("specialist %v, indent %q", s.IsSpecialist(r), r.Indent)
	}
	s.agents.CursorKey = "claude:spec2"
	s.SetProjectSpecialist()
	if r = findRow(t, s, "claude:spec2"); !s.IsSpecialist(r) || r.Indent != "  " {
		t.Errorf("again: specialist %v, indent %q", s.IsSpecialist(r), r.Indent)
	}
}

func TestWithoutALeadNobodyIsIndented(t *testing.T) {
	check := func(s *State) {
		t.Helper()
		for key, in := range indentsOf(s.AgentRows()) {
			if strings.HasPrefix(key, "workers:") && in == "  ↳ " {
				continue
			}
			if in != "" {
				t.Errorf("%s: %q", key, in)
			}
		}
	}
	s, _, _ := underLeadState(t, "")
	check(s)
	s, h, alpha := underLeadState(t, "boss")
	if err := h.ws.ClearProjectLead(alpha.ID); err != nil {
		t.Fatal(err)
	}
	s.reloadProjectInMemory(alpha.ID)
	for _, n := range []string{"spec1", "spec2", "aplain"} {
		if r := findRow(t, s, "claude:"+n); r.Indent != "" || s.IsSpecialist(r) {
			t.Errorf("%s after the lead was cleared: %q", n, r.Indent)
		}
	}
	branched := map[string]string{"claude:spec1": "claude:aplain"}
	if up := s.UnderLead(s.AgentRows(), branched); len(up) != 1 || up["claude:spec1"] != "claude:aplain" {
		t.Errorf("without a lead the nesting changed: %v", up)
	}
}

func TestEveryProgramsPlainAgentIsToldWhoItReportsTo(t *testing.T) {
	const line = "Your lead is plan: report your results to it"
	eachToldProgram(t, func(t *testing.T, r *branchRig, k programs.Kind) {
		r.lead(t, "plan")
		if text := r.handed(t, k, "reader", "", "", startPos{}); strings.Count(text, line) != 1 {
			t.Errorf("a plain agent was handed %q", text)
		}
		if text := r.handed(t, k, "plan", "", "", startPos{}); strings.Contains(text, line) {
			t.Errorf("the lead was handed %q", text)
		}
	})
}
