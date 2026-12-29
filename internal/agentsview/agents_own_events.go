package agentsview

import (
	"context"
	"errors"
	"os"
	"slices"
	"time"

	"github.com/michaelnkr808/arbor/internal/ownevents"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var screenUnreported = map[string]func(string) bool{programs.IDOpenCode: openCodeLimitOffer}

func unreportedOnScreen(program, screen string) bool {
	shows := screenUnreported[programs.ByProgram(program).ID]
	return shows != nil && shows(screen)
}

func takeOwnEvents(ctx context.Context, desk *tmuxdesk.Desk, ws *workspace.Workspace, panes []CodexPane, conversationOf func(string) string, now func() time.Time) {
	if desk == nil || ws == nil {
		return
	}
	var parents map[int]int
	looked := false
	for i := range panes {
		p := &panes[i]
		if !programs.ByRuntime(p.Runtime).Reporter().Set() {
			continue
		}
		p.looked = now()
		l, err := ownevents.Read(ws.OwnEventsPath(p.Name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if !looked {
			looked = true
			parents, _ = desk.ParentTable(ctx)
		}
		session := conversationOf(p.Name)
		if p.shownFrom != "" {
			session = p.shown
		}
		said, screen := ownevents.Decide(l, err, ownevents.Seen{Session: session, Now: now(), Runs: runsIn(p.proc, parents), ScreenOnly: p.unreported})
		if screen == "" {
			p.takeSaid(said)
			p.ends = l.Ends(session)
		}
	}
}

func (m *State) OwnEventAgents() (names []string, known bool) {
	if m.desk == nil || m.readOnly || m.agents.PanesUnread || !m.agents.Polled {
		return nil, false
	}
	for _, p := range slices.Concat(m.agents.OpenCodePanes, m.agents.BasicPanes) {
		names = append(names, p.Name)
	}
	return names, true
}

func (p *CodexPane) takeSaid(said ownevents.Said) {
	switch said.State {
	case ownevents.Working:
		p.State = CodexWorking
	case ownevents.Asking:
		p.State = CodexNeedsYou
	case ownevents.Idle:
		p.State = CodexIdle
	default:
		return
	}
	p.Failed, p.told = said.Failed, !said.SecondLook
}
