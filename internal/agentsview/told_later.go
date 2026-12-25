package agentsview

import (
	"context"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	retellGap    = 30 * time.Second
	newStartWait = "waiting: Arbor's list doesn't show its new start yet"
)

func paneNumber(pane string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(pane, "%"))
	return n
}

func startUnlisted(ctx context.Context, desk *tmuxdesk.Desk, name, pane, listed string, runs func() (bool, error)) bool {
	if own, err := runs(); err != nil || !own {
		return err != nil
	}
	if agent, err := desk.PaneHasAgent(ctx, pane); err != nil || !agent {
		return err != nil
	}
	if listed == "" {
		return true
	}
	if _, err := desk.PanePID(ctx, listed); err != nil {
		return true
	}
	if paneNumber(listed) > paneNumber(pane) {
		return false
	}
	session, err := desk.PaneSession(ctx, pane)
	return err != nil || session == name
}

func (m *State) stopUnlessUnlisted(key string, e workspace.HeldMessage, listed string, stop tea.Cmd) tea.Cmd {
	if !heldByProcess(e.Program) || e.Process == "" {
		return stop
	}
	desk, ctx := m.desk, m.agents.Ctx
	m.agents.Answer.Held.tried[key] = m.now()
	return func() tea.Msg {
		runs := func() (bool, error) {
			process, err := desk.PaneProcess(ctx, e.Pane)
			if tmuxdesk.PaneGone(err) {
				return false, nil
			}
			return err == nil && process == e.Process, err
		}
		if startUnlisted(ctx, desk, e.Agent, e.Pane, listed, runs) {
			return heldMsg{kind: heldTried, key: key, name: e.Shown, agent: e.Agent, wait: newStartWait}
		}
		return stop()
	}
}

type tellAim struct {
	kind                programs.Kind
	project, name, pane string
}

func (m *State) tellAims() []tellAim {
	var out []tellAim
	for _, r := range m.agentRowsWith(false) {
		k := programs.ByRuntime(r.Runtime)
		if r.Head || r.Remote != nil || r.TmuxName == "" || r.ProjectID == "" || !handsLines(k) || m.listUnread(k.Program) != "" {
			continue
		}
		if t, why := m.answerTargetFor(r); why == "" && t.Pane.PaneID != "" {
			out = append(out, tellAim{kind: k, project: r.ProjectID, name: r.TmuxName, pane: t.Pane.PaneID})
		}
	}
	return out
}

func tellsProject(ws *workspace.Workspace, project, agent, text string) bool {
	return strings.Contains(text, againRead(ws.BriefPromptPath(project, agent)))
}

func (a tellAim) onItsWay(ws *workspace.Workspace, all map[string]workspace.HeldMessage, mail []workspace.MailMessage) bool {
	for _, h := range all {
		if h.Project == a.project && h.Agent == a.name && tellsProject(ws, h.Project, h.Agent, h.Text) {
			return true
		}
	}
	for _, e := range mail {
		if e.Project == a.project && e.To == a.name && tellsProject(ws, e.Project, e.To, e.Text) {
			return true
		}
	}
	return false
}

func (m *State) tellMissed(ctx context.Context, desk *tmuxdesk.Desk, ws *workspace.Workspace, aims []tellAim, all map[string]workspace.HeldMessage, mail []workspace.MailMessage) (told bool) {
	for _, a := range aims {
		now := m.now()
		at, waits := ws.Telling(a.project, a.name)
		if !waits || now.Sub(at) < retellGap && !at.After(now.Add(heldClockSlack)) || a.onItsWay(ws, all, mail) {
			continue
		}
		pid, err := desk.PanePID(ctx, a.pane)
		if err != nil {
			continue
		}
		ours := false
		_, err = ws.ChangeHeldMail(func(all map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) {
			if cur, waits := ws.Telling(a.project, a.name); waits && cur.Equal(at) && !a.onItsWay(ws, all, *mail) {
				ours = ws.KeepTelling(a.project, a.name, "", false, now) == nil
			}
		})
		if err == nil && ours {
			m.sendPlace(a.kind, tmuxdesk.Started{Name: a.name, Pane: a.pane, PID: pid}, a.project, workspace.Positions{})
			told = true
		}
	}
	return told
}

func missedTelling(ws *workspace.Workspace, project, name string, now time.Time) {
	at, waits := ws.Telling(project, name)
	if !waits {
		at = now
	}
	_ = ws.KeepTelling(project, name, "", false, at)
}
