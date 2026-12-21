package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

// :restart with the cursor on a project's heading plans that project's
// agents only: the other project's agent is neither planned nor named.
func TestRestartOnAHeadingCoversOnlyThatProject(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e) // alpha in project a, beta in project b, both working
	e.m.agents.PointAgentsAt("head:" + e.b.ID)
	command(e.m, "restart")
	if !strings.Contains(e.m.notice, "of "+e.b.Name) || !strings.Contains(e.m.notice, "beta") || strings.Contains(e.m.notice, "alpha") {
		t.Errorf("on b's heading: notice %q, want b's agents only", e.m.notice)
	}
	if !strings.Contains(e.m.notice, "1 agent skipped") {
		t.Errorf("on b's heading: notice %q, want its one agent skipped", e.m.notice)
	}
}

// With the cursor on an agent row, :restart still covers every project.
func TestRestartOnAnAgentRowStillCoversEveryProject(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	e.m.agents.PointAgentsAt("claude:a0000001")
	if row, ok := e.m.agents.CursorRow(); !ok || row.Head {
		t.Fatalf("the cursor is not on alpha's row: %+v", row.AgentRow)
	}
	command(e.m, "restart")
	if !strings.Contains(e.m.notice, "2 agents skipped") || strings.Contains(e.m.notice, " of ") {
		t.Errorf("on an agent row: notice %q, want every project's agents", e.m.notice)
	}
}

// A machine's heading and Recent refuse :restart with the reason, and start
// nothing.
func TestRestartOnRemoteOrRecentHeadingRefuses(t *testing.T) {
	remote := agentsview.Row{Head: true, Remote: &agentsview.RemoteRef{Machine: "framework"}}
	if why := headingRefusal("restart", remote); !strings.Contains(why, "framework") || !strings.Contains(why, "this computer") {
		t.Errorf("remote heading: %q", why)
	}
	recent := agentsview.Row{Head: true, ProjectID: agentsview.RecentKey}
	if why := headingRefusal("restart", recent); !strings.Contains(why, "Recent") {
		t.Errorf("Recent heading: %q", why)
	}
	if why := headingRefusal("restart", agentsview.Row{Head: true, ProjectID: "p1"}); why != "" {
		t.Errorf("a project's heading is refused: %q", why)
	}

	e := newDeskEnv(t)
	seedHistory(t, e, 2)
	e.m.agents.History().Open = true
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt(recentRows(e.m)[0].Key)
	press(e.m, "z")
	pressC(e.m) // za folds Recent and puts the cursor on its heading
	if row, ok := e.m.agents.CursorRow(); !ok || !row.Head || row.ProjectID != agentsview.RecentKey {
		t.Fatalf("cursor = %+v, want the Recent heading", row.AgentRow)
	}
	command(e.m, "restart")
	if !strings.Contains(e.m.notice, "Recent lists past conversations") || e.m.tv.AgentFoldOpen() {
		t.Errorf("Recent heading: notice %q, pane open %v", e.m.notice, e.m.tv.AgentFoldOpen())
	}
}
