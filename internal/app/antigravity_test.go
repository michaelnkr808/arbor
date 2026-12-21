package app

import (
	"reflect"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestAnAntigravityRoleResolvesToAgyWithItsPromptFile(t *testing.T) {
	e, _ := roleEnv(t)
	e.writeRole(t, "ag.md", "---\nname: Ag\nkind: agent\nbackend: antigravity\n---\nYou are Ag.\n")
	got, problem := e.m.resolveAgentStart("Ag")
	if problem != "" {
		t.Fatal(problem)
	}
	want := tmuxdesk.StartOptions{Program: "agy", PromptFile: e.ws.RolePath(".prompts/ag.md")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %+v\nwant %+v", got, want)
	}
}

func TestAnAntigravityRowShowsItsScreenState(t *testing.T) {
	for state, want := range map[string]string{"idle": "idle", "working": "work", agentsview.OpenCodeRunning: "live"} {
		r := agentsview.Row{Key: "agy:ag", TmuxName: "ag"}
		r.AgentRow = ui.AgentRow{Name: "ag", State: state, Runtime: "agy"}
		if word, _ := oneStateOf(r); word != want {
			t.Errorf("%s: %q", state, word)
		}
		if mark, b := recordMarkOf(r), oneProgramOf(r); mark != "" || b.Mark != "✦" {
			t.Errorf("mark %q, program mark %+v", mark, b)
		}
	}
}
