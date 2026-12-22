package workspace

import (
	"os"
	"strings"
	"testing"
)

func TestLeadsAndSpecialistsAreToldHowToAskForAWorkerOnAnyProgram(t *testing.T) {
	line := WorkerAskLines("/Users/me/go/bin/arbor")
	for _, want := range []string{
		"/Users/me/go/bin/arbor worker request --program PROGRAM --name NAME --task",
		"with PROGRAM one of " + strings.Join(RoleBackends(), ", "),
		"arbor_request_worker",
		"reports back to you with arbor send",
		"an OpenCode worker always does",
		"/Users/me/go/bin/arbor worker status ID",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("the worker line lacks %q:\n%s", want, line)
		}
	}
	if strings.Contains(line, "subagent") {
		t.Errorf("the worker line is worded for one program:\n%s", line)
	}
	if WorkerAskLines("") != "" {
		t.Error("no binary path still gave the worker line")
	}
	if lead := LeadPositionLines("/t/team.md", nil, nil, true, "/Users/me/go/bin/arbor"); strings.Count(lead, line) != 1 {
		t.Errorf("the lead's lines hold the worker line %d times:\n%s", strings.Count(lead, line), lead)
	}
	if none := LeadPositionLines("/t/team.md", nil, nil, true, ""); strings.Contains(none, "worker request") {
		t.Error("no binary path still gave the lead the worker line")
	}

	w, p, _ := requestHome(t)
	if err := w.AddSpecialist(p.ID, "lit"); err != nil {
		t.Fatal(err)
	}
	ask := WorkerAskLines(arborExecutable())
	if ask == "" {
		t.Fatal("the test binary has no path of its own")
	}
	for _, agent := range []string{"boss", "lit"} {
		path, _, err := w.ComposeBriefPrompt(p.ID, agent, "")
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), ask) {
			t.Errorf("%s's prompt lacks the worker line:\n%s", agent, data)
		}
	}
	path, _, err := w.ComposeBriefPrompt(p.ID, "plain", "")
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "worker request") {
		t.Errorf("a plain agent was told how to ask for a worker:\n%s", data)
	}
}
