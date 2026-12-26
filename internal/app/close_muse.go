package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/musecli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var museProgram = programs.ByID(programs.IDMuse).Program

func museInputBox(styled string) (string, bool) { return tmuxdesk.MuseInputText(ansi.Strip(styled)) }

func (m *Model) closeMuseSend() func(ctx context.Context, t autopilot.Target, text string) error {
	if m.leadSendFn != nil {
		return m.leadSendFn
	}
	if m.leadSend() == nil || m.autopilot.sender == nil {
		return nil
	}
	return m.autopilot.sender.SendMuse
}

func (s *autopilotSender) SendMuse(ctx context.Context, t autopilot.Target, text string) error {
	if n := utf8.RuneCountInString(text); n > closeCodexWrapUpMax {
		return fmt.Errorf("the message is %d characters, more than Arbor types into Muse Code at once (%d)", n, closeCodexWrapUpMax)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.readyMuse(ctx, t); err != nil {
		return err
	}
	_, err := s.d.Reply(ctx, tmuxdesk.Target{PaneID: t.Pane, Session: t.Session}, museProgram, text)
	return s.afterTypingIn(ctx, t, err, museInputBox)
}

func (s *autopilotSender) readyMuse(ctx context.Context, t autopilot.Target) error {
	if t.PanePID > 1 {
		p, err := s.d.PaneProcess(ctx, t.Pane)
		if err != nil {
			return errors.New("Arbor can't tell which program runs in its pane (" + common.CleanLine(err.Error(), 80) + ")")
		}
		if pid, _, _ := strings.Cut(p, "/"); pid != strconv.Itoa(t.PanePID) {
			return errors.New("its pane runs another program than the Muse Code Arbor started there")
		}
	}
	return s.readyIn(ctx, t, museProgram)
}

func (m *Model) closeMuseSummaryCmd(r *closeState) tea.Cmd {
	return m.closeScreenSummaryCmd(r, tmuxdesk.MuseAnswer)
}

var closeStartMuse = func(m *Model) func(ctx context.Context, dir, name string, skip bool, greeting string) (agentsview.AntigravityFresh, error) {
	return func(ctx context.Context, dir, name string, skip bool, greeting string) (agentsview.AntigravityFresh, error) {
		return m.agents.StartScreenFresh(ctx, programs.ByID(programs.IDMuse), dir, name, skip, greeting)
	}
}

func (m *Model) closeStartMuseCmd(r *closeState, n *tree.Node) tea.Cmd {
	start, dir, name, token, project, skip := closeStartMuse(m), r.dir, r.name, r.token, r.projectID, n.SkipPermissions && !r.left.Barred
	lead, brief := r.lead, r.briefPath
	old := ""
	if r.oldID != "" {
		old = musecli.SessionFile(musecli.DataDir(m.userHome), r.oldID)
	}
	identify := m.agents.Identifier()
	ws, key := m.ws, r.claimKey
	handover, ctx := m.closeHandover(r, old), closeIdentityContext(r)
	return func() tea.Msg {
		_ = ws.StageCloseJournal(key, token, workspace.CloseStarting, "")
		greeting, ctx := "", agentsview.WithHandover(ctx, handover())
		if lead {
			greeting = CloseFirstText(brief, newestDecisionsLog(dir), old)
		}
		fresh, err := start(ctx, dir, name, skip, greeting)
		var pstart, server string
		if err == nil {
			pstart, server = identify(context.Background(), fresh.Started.PID)
		}
		return closeStartedMsg{token: token, project: project, st: fresh.Started, agy: &fresh, start: pstart, server: server, err: err, told: cmp.Or(greeting, agentsview.ToldIn(ctx))}
	}
}

func (m *Model) closeStartedMuse(r *closeState, msg closeStartedMsg) tea.Cmd {
	return m.closeStartedFresh(r, msg, programs.ByID(programs.IDMuse), "session")
}
