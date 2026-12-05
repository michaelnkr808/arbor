package app

import (
	"strings"
	"testing"
)

// The one key that adds the folder of an agent under Other as a project:
// a session you started yourself in a folder that is no project's stays under
// Other until you adopt its folder, and then moves under the new project.
func TestTheAKeyAddsTheFolderOfAnAgentUnderOtherAsAProject(t *testing.T) {
	e := newDeskEnv(t)
	dir := realDir(t)
	otherAgent(t, e, dir)
	if got := headingBefore(e.m, "stray"); got != "Other" {
		t.Fatalf("before the key, stray is under %q", got)
	}
	cmd := pressCmd(e.m, "a")
	if _, ok, _ := e.ws.FindProject(dir); !ok {
		t.Fatalf("a did not add the folder; notice %q", e.m.notice)
	}
	if !strings.Contains(e.m.notice, "Added project") {
		t.Errorf("notice = %q", e.m.notice)
	}
	if cmd == nil {
		t.Error("the key did not ask for a refresh")
	}
}
