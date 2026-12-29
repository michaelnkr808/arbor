package agentsview

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestThePageLooksForThePersonsOwnAgentsInEachProjectOnce(t *testing.T) {
	m := &State{}
	m.agents.Projects = map[string]workspace.Project{"a": {Path: "/w/two"}, "b": {Path: "/w/one"}, "c": {Path: "/w/two"}, "d": {}}
	if got := m.projectFolders(); !slices.Equal(got, []string{"/w/one", "/w/two"}) {
		t.Errorf("%q", got)
	}
}
