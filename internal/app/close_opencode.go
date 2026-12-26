package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

var openCodeProgram = programs.ByID(programs.IDOpenCode).Program

func (m *Model) closeOpenCodeSend() func(ctx context.Context, t autopilot.Target, text string) error {
	if m.leadSendFn != nil {
		return m.leadSendFn
	}
	if m.leadSend() == nil || m.autopilot.sender == nil {
		return nil
	}
	return m.autopilot.sender.SendOpenCode
}

func (s *autopilotSender) SendOpenCode(ctx context.Context, t autopilot.Target, text string) error {
	return s.sendOpenCodeUpTo(ctx, t, text, closeCodexWrapUpMax)
}

func (s *autopilotSender) sendOpenCodeUpTo(ctx context.Context, t autopilot.Target, text string, most int) error {
	if n := utf8.RuneCountInString(text); n > most {
		return fmt.Errorf("the message is %d characters, more than Arbor types into OpenCode at once (%d)", n, most)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.readyOpenCode(ctx, t); err != nil {
		return err
	}
	_, err := s.d.Reply(ctx, tmuxdesk.Target{PaneID: t.Pane, Session: t.Session}, openCodeProgram, text)
	return s.afterTypingIn(ctx, t, err, tmuxdesk.OpenCodeInputText)
}

func (s *autopilotSender) readyOpenCode(ctx context.Context, t autopilot.Target) error {
	if t.PanePID > 1 {
		p, err := s.d.PaneProcess(ctx, t.Pane)
		if err != nil {
			return errors.New("Arbor can't tell which program runs in its pane (" + common.CleanLine(err.Error(), 80) + ")")
		}
		if pid, _, _ := strings.Cut(p, "/"); pid != strconv.Itoa(t.PanePID) {
			return errors.New("its pane runs another program than the OpenCode Arbor started there")
		}
	}
	return s.readyIn(ctx, t, openCodeProgram)
}

var closeOpenCodeReadyLook = func(m *Model) func(context.Context, autopilot.Target) error {
	if m.leadSend() == nil || m.autopilot.sender == nil {
		return nil
	}
	return m.autopilot.sender.readyOpenCode
}

var closeOpenCodeScreen = func(m *Model) func(ctx context.Context, pane string) (string, error) {
	if m.autopilot.sender == nil || m.autopilot.sender.d == nil {
		return nil
	}
	d := m.autopilot.sender.d
	return func(ctx context.Context, pane string) (string, error) {
		return d.CapturePaneByID(ctx, pane, closeAgyScreenLines)
	}
}

func (m *Model) closeOpenCodeSummaryCmd(r *closeState) tea.Cmd {
	read, pane, token, project := closeOpenCodeScreen(m), r.target.Pane, r.token, r.projectID
	return func() tea.Msg {
		msg := closeSummaryMsg{token: token, project: project, size: -1}
		if read == nil {
			return msg
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		screen, err := read(ctx, pane)
		if err == nil {
			msg.said, msg.done = closeAgyEnding(tmuxdesk.OpenCodeAnswer(screen))
			msg.done = msg.done && tmuxdesk.OpenCodeIdleAtEmptyBox(screen)
		}
		return msg
	}
}

var closeStartOpenCode = func(m *Model) func(ctx context.Context, dir, name, id string) (tmuxdesk.Started, error) {
	return m.agents.StartOpenCodeFresh
}

func (m *Model) closeStartOpenCodeCmd(r *closeState) tea.Cmd {
	start, dir, name, token, project := closeStartOpenCode(m), r.dir, r.name, r.token, r.projectID
	identify := m.agents.Identifier()
	firstTurn := m.closeFirstTurn(r, programs.ByID(programs.IDOpenCode))
	return func() tea.Msg {
		id, err := tmuxdesk.NewOpenCodeSessionID()
		if err != nil {
			return closeStartedMsg{token: token, project: project, err: tmuxdesk.NothingStarted(err)}
		}
		ctx := firstTurn(id)
		st, err := start(ctx, dir, name, id)
		var pstart, server string
		if err == nil {
			pstart, server = identify(context.Background(), st.PID)
		}
		return closeStartedMsg{token: token, project: project, st: st, id: id, start: pstart, server: server, err: err, told: agentsview.ToldIn(ctx)}
	}
}

func (m *Model) closeStartedOpenCode(r *closeState, msg closeStartedMsg) tea.Cmd {
	name, st := r.shown(), msg.st
	t, said := m.keyStore().tree, ""
	if n := t.Get(r.node); n != nil {
		n.Paused, n.StoppedByRestart = false, false
		if r.oldID != "" && r.oldID != msg.id && !slices.Contains(n.PrevResumeIDs, r.oldID) {
			n.PrevResumeIDs = append(n.PrevResumeIDs, r.oldID)
		}
		n.LeftResumeIDs = nil
		n.ResumeID, n.ResumeSince, n.ResumeReported = msg.id, "", false
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: msg.server, Session: st.Name, ID: st.Pane, First: tracking.Proc{PID: st.PID, Start: msg.start}}, At: time.Now()})
		closeKeyAs(n, st.Name)
		_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
		lost := m.closeIdentitySaid(r, n)
		m.agents.NoteRestarted(agentsview.RestoreSpec{Runtime: n.AgentRuntime, Dir: r.dir, Name: r.name, Model: n.AgentModel, Skip: n.SkipPermissions,
			Role: n.AgentRole, Effort: n.AgentEffort, Permission: n.AgentPermission, Flags: n.AgentFlags, OwnerName: n.AgentName, AskedName: n.AskedName, ProjectID: r.projectID},
			agentsview.Restored{Name: st.Name, Pane: st.Pane, PID: st.PID})
		said = m.closeModelSaid(r, n) + lost
		m.persistKeys()
	}
	line := "Agent " + common.Quoted(name) + " closed: started again as a new OpenCode session " + msg.id + said
	if r.oldID != "" {
		line += "; its old session " + r.oldID + " stays in OpenCode (opencode --session " + r.oldID + " in " + r.dir + ")"
	}
	if st.Note != "" {
		line += "; " + st.Note + " (" + st.Name + ")"
	}
	if r.lead {
		line += "; its first message went with its start"
	}
	_ = m.closeLog(r, line+closeToldWords(r))
	lead := r.lead
	wayOut := r.left.WayOut(name)
	release := m.closeClear(r)
	m.notice = "Closed " + name + ": it starts again as a new session" + said
	if st.Note != "" {
		why := "the shell left in its pane " + leftWhy(st)
		if st.KeptOpen {
			why = "another pane keeps the tmux session " + common.CleanLine(st.Left, 30) + " open"
		}
		m.notice += ", as " + common.CleanLine(st.Name, 30) + " (" + why + ")"
	}
	if lead {
		m.notice = "Closed " + name + ": it starts again from its brief" + said
	}
	m.notice += wayOut
	return release
}
