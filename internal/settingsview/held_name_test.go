package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestATakenNameSaysWhichIdentityHasIt(t *testing.T) {
	for want, err := range map[string]workspace.RoleNameError{
		"An identity is already called Books (slides.md). Pick another name":                                         {Name: "Books", By: "books", File: "slides.md"},
		"An agent with the name Crew worker gets the identity Worker, already in roles/worker.md. Pick another name": {Name: "Crew worker", By: "Worker", File: "worker.md"},
	} {
		if got := nameTaken(err, err.Name); got != want {
			t.Errorf("%q", got)
		}
	}
}

func TestARefusedNameSaysWhichAgentHasItAndWhatToDo(t *testing.T) {
	for want, err := range map[string]workspace.FormerNameError{
		"No identity is called slides any more, but the agent keen still has that name. Pick another name, or give that agent another identity (:close it, then i)":                                           {Agent: "keen", Held: "slides"},
		"The agent keen has the name Slides. on its record and gets the identity talks today, and Arbor would take slides for it. Pick another name, or give that agent another identity (:close it, then i)": {Agent: "keen", Held: "Slides.", Now: "talks"},
	} {
		if err.Name = "slides"; nameTaken(err, "slides") != want {
			t.Errorf("%q", nameTaken(err, "slides"))
		}
	}
}
