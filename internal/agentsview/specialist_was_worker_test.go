package agentsview

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestASpecialistWithAWorkerLinkIsNobodysWorker(t *testing.T) {
	ways := map[string]func(*testing.T, *State, *fakeHost, workspace.Project){
		"the old lead takes the lead back": func(t *testing.T, s *State, h *fakeHost, alpha workspace.Project) {
			if err := h.ws.SwapProjectLead(alpha.ID, "w2", "boss"); err != nil {
				t.Fatal(err)
			}
			if err := h.ws.SwapProjectLead(alpha.ID, "boss", "w2"); err != nil {
				t.Fatal(err)
			}
			s.reloadProjectInMemory(alpha.ID)
		},
		":specialist on the worker": func(t *testing.T, s *State, h *fakeHost, alpha workspace.Project) {
			openCrew(s, "claude:boss")
			s.agents.CursorKey = "claude:w2"
			s.SetProjectSpecialist()
		},
	}
	for way, mark := range ways {
		for _, open := range []bool{false, true} {
			s, h, alpha := underLeadState(t, "boss")
			if err := h.ws.AddWorker(alpha.ID, "aplain", "w2"); err != nil {
				t.Fatal(err)
			}
			mark(t, s, h, alpha)
			if p := s.agents.Projects[alpha.ID]; p.Lead != "boss" || !p.IsSpecialist("w2") {
				t.Fatalf("%s: %+v", way, p)
			}
			s.agents.CrewOpen = map[string]bool{"claude:boss": open, "claude:w2": open}
			rows := slices.DeleteFunc(s.AgentRows(), func(r Row) bool { return r.ProjectID != alpha.ID || r.Head })
			in := indentsOf(rows)
			for key, want := range map[string]string{"claude:boss": "", "claude:w2": "  ", "arbor-workers:claude:w2": "    ↳ "} {
				if got, ok := in[key]; !ok || got != want {
					t.Errorf("%s, open %v, %s: %q (listed %v), want %q", way, open, key, got, ok, want)
				}
			}
			if _, ok := in["arbor-workers:claude:boss"]; ok {
				t.Errorf("%s, open %v: the lead still has a workers line", way, open)
			}
			if got, ok := in["claude:aplain"]; ok != open || open && got != "      " {
				t.Errorf("%s, open %v: its own worker is listed %v at %q", way, open, ok, got)
			}
			up := s.UnderLead(s.agentRowsWith(false), nil)
			if up["claude:w2"] != "claude:boss" || up["claude:aplain"] != "claude:w2" {
				t.Errorf("%s, open %v: w2 hangs under %q, its worker under %q", way, open, up["claude:w2"], up["claude:aplain"])
			}
			_, agents := s.PipelineFacts()
			for _, a := range agents {
				if want, ok := map[string]string{"claude:w2": "", "claude:aplain": "claude:w2"}[a.Row.Key]; ok && a.StartedBy != want {
					t.Errorf("%s, open %v: the Pipeline page has %s started by %q, want %q", way, open, a.Row.Key, a.StartedBy, want)
				}
			}
			s.agents.CursorKey = "claude:w2"
			s.SetProjectSpecialist()
			if parent, ok := s.workerParentOf(Row{Key: "claude:w2", ProjectID: alpha.ID, TmuxName: "w2"}); !ok || parent != "boss" {
				t.Errorf("%s: with :specialist off w2 is the worker of %q (%v)", way, parent, ok)
			}
		}
	}
}
