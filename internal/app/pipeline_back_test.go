package app

import (
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

type togglingShown struct{ *fakeShown }

func (f togglingShown) Toggle(context.Context, tmuxdesk.Target, string) (tmuxdesk.Outcome, error) {
	f.origins["%400"] = "arbor-live-one"
	return tmuxdesk.Shown, nil
}

func pipeShownScene(t *testing.T) *keyScene {
	t.Helper()
	sc := pipeScene(t)
	m := sc.m
	sc.inTmux(t, "arbor-main")
	sc.shown.origins = map[string]string{}
	m.agents.UseLiveSidebar(togglingShown{sc.shown})
	team, _, _, _ := m.pipelineTeam()
	for _, n := range team.Nodes {
		if n.Name == "arbor-live-one" {
			m.pipe.box, m.pipe.boxName, m.pipe.boxAt = n.ID, n.Name, team.Index(n.ID)
		}
	}
	m.View()
	feed(m, pressCmd(m, "enter"))
	m.View()
	if !m.agents.IsShown() || m.one.overlay != ovPipeline {
		t.Fatalf("Enter on the agent: shown %v, overlay %q", m.agents.IsShown(), m.one.overlay.name())
	}
	return sc
}

func TestPipelineEscFromAnAgentGoesBackToThePipeline(t *testing.T) {
	sc := pipeShownScene(t)
	m := sc.m
	box := m.pipe.box
	feed(m, pressCmd(m, "esc"))
	m.View()
	if m.agents.IsShown() {
		t.Error("Esc left the agent shown")
	}
	if m.one.overlay != ovPipeline || !m.pageOpen() {
		t.Errorf("Esc went to %q, want the Pipeline page", m.one.overlay.name())
	}
	if m.pipe.box != box {
		t.Errorf("the highlight moved from %q to %q", box, m.pipe.box)
	}
	feed(m, pressCmd(m, "esc"))
	m.View()
	if m.one.overlay != ovNone {
		t.Errorf("a second Esc left overlay %q open", m.one.overlay.name())
	}
}

func TestPipelineOtherKeysKeepThePageWhileAnAgentIsShown(t *testing.T) {
	for _, key := range []string{"q", "x"} {
		sc := pipeShownScene(t)
		m := sc.m
		pressCmd(m, key)
		m.View()
		if m.one.overlay != ovPipeline {
			t.Errorf("%q left the page: overlay %q", key, m.one.overlay.name())
		}
	}
}

func TestPipelineShownAgentNoticeNamesThePipeline(t *testing.T) {
	m := pipeShownScene(t).m
	if !strings.HasSuffix(m.notice, " back to the Pipeline") || strings.Contains(m.notice, "back to the list") {
		t.Errorf("notice after Enter: %q", m.notice)
	}
}
