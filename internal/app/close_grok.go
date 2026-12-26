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

var grokProgram = programs.ByID(programs.IDGrok).Program

func (m *Model) closeGrokSend() func(ctx context.Context, t autopilot.Target, text string) error {
	if m.leadSendFn != nil {
		return m.leadSendFn
	}
	if m.leadSend() == nil || m.autopilot.sender == nil {
		return nil
	}
	return m.autopilot.sender.SendGrok
}

func (s *autopilotSender) SendGrok(ctx context.Context, t autopilot.Target, text string) error {
	if n := utf8.RuneCountInString(text); n > closeCodexWrapUpMax {
		return fmt.Errorf("the message is %d characters, more than Arbor types into Grok Build at once (%d)", n, closeCodexWrapUpMax)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.readyGrok(ctx, t); err != nil {
		return err
	}
	_, err := s.d.Reply(ctx, tmuxdesk.Target{PaneID: t.Pane, Session: t.Session}, grokProgram, text)
	return s.afterTypingIn(ctx, t, err, tmuxdesk.GrokInputText)
}

func (s *autopilotSender) readyGrok(ctx context.Context, t autopilot.Target) error {
	if t.PanePID > 1 {
		p, err := s.d.PaneProcess(ctx, t.Pane)
		if err != nil {
			return errors.New("Arbor can't tell which program runs in its pane (" + common.CleanLine(err.Error(), 80) + ")")
		}
		if pid, _, _ := strings.Cut(p, "/"); pid != strconv.Itoa(t.PanePID) {
			return errors.New("its pane runs another program than the Grok Build Arbor started there")
		}
	}
	return s.readyIn(ctx, t, grokProgram)
}

var closeGrokReadyLook = func(m *Model) func(context.Context, autopilot.Target) error {
	if m.leadSend() == nil || m.autopilot.sender == nil {
		return nil
	}
	return m.autopilot.sender.readyGrok
}

var closeGrokScreen = func(m *Model) func(ctx context.Context, pane string) (string, error) {
	if m.autopilot.sender == nil || m.autopilot.sender.d == nil {
		return nil
	}
	d := m.autopilot.sender.d
	return func(ctx context.Context, pane string) (string, error) {
		return d.CapturePaneByID(ctx, pane, closeAgyScreenLines)
	}
}

func (m *Model) closeGrokSummaryCmd(r *closeState) tea.Cmd {
	read, pane, token, project := closeGrokScreen(m), r.target.Pane, r.token, r.projectID
	return func() tea.Msg {
		msg := closeSummaryMsg{token: token, project: project, size: -1}
		if read == nil {
			return msg
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		screen, err := read(ctx, pane)
		if err == nil {
			msg.said, msg.done = closeAgyEnding(tmuxdesk.GrokAnswer(screen))
			msg.done = msg.done && tmuxdesk.GrokIdleAtEmptyBox(screen)
		}
		return msg
	}
}

var closeStartGrok = func(m *Model) func(ctx context.Context, dir, name, id string) (tmuxdesk.Started, error) {
	return m.agents.StartGrokFresh
}

func (m *Model) closeStartGrokCmd(r *closeState) tea.Cmd {
	start, dir, name, token, project := closeStartGrok(m), r.dir, r.name, r.token, r.projectID
	identify := m.agents.Identifier()
	firstTurn, skip := m.closeFirstTurn(r, programs.ByID(programs.IDGrok)), false
	if n := m.keyStore().tree.Get(r.node); n != nil {
		skip = n.SkipPermissions && !r.left.Barred
	}
	return func() tea.Msg {
		id, err := tmuxdesk.NewNamedSessionID(programs.ByID(programs.IDGrok))
		if err != nil {
			return closeStartedMsg{token: token, project: project, err: tmuxdesk.NothingStarted(err)}
		}
		cut := ""
		st, err := start(agentsview.WithSkip(agentsview.WithStartCut(firstTurn(id), &cut), skip), dir, name, id)
		var pstart, server string
		if err == nil {
			pstart, server = identify(context.Background(), st.PID)
		}
		return closeStartedMsg{token: token, project: project, st: st, id: id, start: pstart, server: server, err: err, cut: cut}
	}
}

func (m *Model) closeStartedGrok(r *closeState, msg closeStartedMsg) tea.Cmd {
	name, st := r.shown(), msg.st
	t, said := m.keyStore().tree, ""
	if n := t.Get(r.node); n != nil {
		n.Paused, n.StoppedByRestart = false, false
		if r.oldID != "" && r.oldID != msg.id && !slices.Contains(n.PrevResumeIDs, r.oldID) {
			n.PrevResumeIDs = append(n.PrevResumeIDs, r.oldID)
		}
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
	line := "Agent " + common.Quoted(name) + " closed: started again as a new Grok Build session " + msg.id + said
	if r.oldID != "" {
		line += "; its old session " + r.oldID + " stays in Grok Build (grok --resume " + r.oldID + " in " + r.dir + ")"
	}
	if st.Note != "" {
		line += "; " + st.Note + " (" + st.Name + ")"
	}
	if r.lead {
		line += "; its first message went with its start"
	}
	if msg.cut == "" {
		line += closeToldWords(r)
	}
	_ = m.closeLog(r, line)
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
	if msg.cut != "" {
		m.notice += "; " + msg.cut
	}
	m.notice += wayOut
	return release
}
