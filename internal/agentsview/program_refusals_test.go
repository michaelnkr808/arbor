package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestTheFlagsBoxStaysShutOnEveryProgramThatTakesNone(t *testing.T) {
	for _, k := range programs.All() {
		if k.Has(programs.ExtraFlags) {
			continue
		}
		t.Run(k.ID, func(t *testing.T) {
			r, _ := everyProgramRig(t)
			openPicker(t, r)
			toProgram(t, r.s, k.Name)
			r.s.agents.Picker.Cursor = lineIndex(t, r.s, "Command")
			press(r.s, "enter")
			if why := k.Lacks(programs.ExtraFlags); r.s.agents.Picker.Menu != nil || r.h.notice != why {
				t.Errorf("menu %v, notice %q, want %q", r.s.agents.Picker.Menu != nil, r.h.notice, why)
			}
		})
	}
}

func TestDOnAnAgentStartedByHandGivesTheTablesWordsOnEveryProgram(t *testing.T) {
	for _, k := range programs.All() {
		if k.Has(programs.HandStartedDiff) {
			continue
		}
		s, h := paneOfProgram(t, k.Runtime)
		s.cycleDiff(k.RowKey("ag"))
		if why := k.Lacks(programs.HandStartedDiff); h.notice != why {
			t.Errorf("%s: %q, want %q", k.Name, h.notice, why)
		}
	}
}

func TestALeadGetsASpecialistOnEveryProgramTheTableAllows(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			r, _, prompt := specialistRig(t)
			programsOnPath(t, k.Program)
			withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{k.ID: {Program: k.Program, PromptFile: prompt}})
			cmd, why := r.s.StartSpecialist(SpecialistStart{ProjectID: r.alpha.ID, Craft: "Lit", Name: "lit", Program: k.ID})
			if !k.Has(programs.LeadAsksSpecialist) {
				if cmd != nil || why == "" || len(r.opts) != 0 {
					t.Errorf("cmd %v why %q starts %+v", cmd != nil, why, r.opts)
				}
				return
			}
			if cmd == nil || why != "" {
				t.Fatalf("why %q", why)
			}
			cmd()
			if len(r.opts) != 1 || programs.ByProgram(r.opts[0].Program).ID != k.ID {
				t.Errorf("starts %+v", r.opts)
			}
		})
	}
}

func TestAWorkerStartsWithoutAYOnlyWhereTheTableSaysSo(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			r, _ := workerRig(t)
			s := approvedWorker(t, r, k.ID, "")
			s.Auto = true
			cmd, why := r.s.StartWorker(s)
			if !k.Has(programs.WorkersWithoutAsking) {
				if cmd != nil || why == "" || len(r.opts) != 0 {
					t.Errorf("cmd %v why %q starts %+v", cmd != nil, why, r.opts)
				}
				return
			}
			if cmd == nil || why != "" {
				t.Fatalf("why %q", why)
			}
			if msg, _ := cmd().(AgentStartedMsg); msg.Err != nil || len(r.opts) != 1 {
				t.Errorf("%v, starts %+v", msg.Err, r.opts)
			}
		})
	}
}
