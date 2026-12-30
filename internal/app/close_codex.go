package app

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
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
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// closeUsable is autopilotUsable for :close. A Codex or Antigravity agent,
// which the autopilot never drives, passes the checks of its row and pane all
// the same, and its target names the pane's own process (PanePID), the
// program Arbor started there.
func closeUsable(r agentsview.RestartRow, ownPane string) (autopilot.Target, string) {
	if k := programs.ByRuntime(r.Runtime); r.NodeRow || !closesByWrapUp(k) {
		return autopilotUsable(r, ownPane)
	}
	t, why := paneUsable(r, ownPane)
	t.PanePID = r.PID
	return t, why
}

// closeCodexFile is the file in which Codex keeps conversation id of an
// agent working in dir (codexcli.ThreadFile), "" when Arbor can't find it.
// Tests stand in for it.
var closeCodexFile = func(userHome, id, dir string) string {
	return codexcli.ThreadFile(codexcli.Home(userHome), id, dir)
}

// closeCodexSend is the checked path for Arbor's wrap-up into a Codex agent
// (autopilotSender.SendCodex), nil without a desk that may type. Tests put
// their own in leadSendFn.
func (m *Model) closeCodexSend() func(ctx context.Context, t autopilot.Target, text string) error {
	if m.leadSendFn != nil {
		return m.leadSendFn
	}
	if m.leadSend() == nil || m.autopilot.sender == nil {
		return nil
	}
	return m.autopilot.sender.SendCodex
}

// SendCodex types text into a Codex agent's pane as one pasted line, the way
// r replies to a Codex agent (Desk.Reply), or says why it typed nothing:
// first the pane's own process must still be the one Arbor started there
// (PanePID), and Codex must sit at its input line with no question on screen
// and nothing typed in its box (its dim placeholder does not count). A paste
// left in the box without its Enter blocks the pane as it does for Claude.
func (s *autopilotSender) SendCodex(ctx context.Context, t autopilot.Target, text string) error {
	return s.sendCodexUpTo(ctx, t, text, closeCodexWrapUpMax)
}

func (s *autopilotSender) sendCodexUpTo(ctx context.Context, t autopilot.Target, text string, most int) error {
	if n := utf8.RuneCountInString(text); n > most {
		return fmt.Errorf("the message is %d characters, more than Codex shows as typed in its box (%d)", n, most)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.readyCodex(ctx, t); err != nil {
		return err
	}
	_, err := s.d.Reply(ctx, tmuxdesk.Target{PaneID: t.Pane, Session: t.Session}, tmuxdesk.ProgramCodex, text)
	return s.afterTypingIn(ctx, t, err, tmuxdesk.CodexInputText)
}

// readyCodex is ready for a Codex agent: the same process in its pane, then
// idle at an empty input line.
func (s *autopilotSender) readyCodex(ctx context.Context, t autopilot.Target) error {
	if t.PanePID > 1 {
		p, err := s.d.PaneProcess(ctx, t.Pane)
		if err != nil {
			return errors.New("Arbor can't tell which program runs in its pane (" + common.CleanLine(err.Error(), 80) + ")")
		}
		if pid, _, _ := strings.Cut(p, "/"); pid != strconv.Itoa(t.PanePID) {
			return errors.New("its pane runs another program than the Codex Arbor started there")
		}
	}
	return s.readyIn(ctx, t, tmuxdesk.ProgramCodex)
}

// closeCodexReadyLook is the look :close's y way out makes at a Codex
// agent's pane (readyCodex), nil without a desk. Tests stand in for it.
var closeCodexReadyLook = func(m *Model) func(context.Context, autopilot.Target) error {
	if m.leadSend() == nil || m.autopilot.sender == nil {
		return nil
	}
	return m.autopilot.sender.readyCodex
}

// closeLookFor is the look the y way out makes before it forgets a note: a
// Codex or Antigravity agent's own (closeCodexReadyLook, closeAgyReadyLook),
// else closeReadyLook.
func closeLookFor(m *Model, c closeRitual) func(context.Context, autopilot.Target) error {
	if c.agy {
		return closeAgyReadyLook(m)
	}
	if c.oc {
		return closeOpenCodeReadyLook(m)
	}
	if c.gk {
		return closeGrokReadyLook(m)
	}
	if c.codex {
		return closeCodexReadyLook(m)
	}
	return closeReadyLook(m)
}

// closeStartCodex starts the stopped Codex agent again as a new conversation
// (agentsview.StartCodexFresh). Tests replace it: no test starts a real
// Codex.
var closeStartCodex = func(m *Model) func(ctx context.Context, dir, name string, skip bool, oldReport, greeting string) (agentsview.CodexFresh, error) {
	return m.agents.StartCodexFresh
}

// closeStartCodexCmd is closeStopped's start for a Codex agent, in a command:
// a new Codex conversation with no id of Arbor's (Codex reports it), and the
// report its last start gave it dropped once the new one runs. A lead's first
// message (CloseFirstText, with its old conversation's file) is its first
// message there, typed as a Codex identity's prompt is.
func (m *Model) closeStartCodexCmd(r *closeState, n *tree.Node) tea.Cmd {
	start, dir, name, token, project, skip, old := closeStartCodex(m), r.dir, r.name, r.token, r.projectID, n.SkipPermissions && !r.left.Barred, n.ReportAs
	lead, brief, transcript := r.lead, r.briefPath, r.transcript
	identify := m.agents.Identifier()
	ws, key := m.ws, r.claimKey
	handover, ctx := m.closeHandover(r, transcript), closeIdentityContext(r)
	return func() tea.Msg {
		_ = ws.StageCloseJournal(key, token, workspace.CloseStarting, "")
		greeting, ctx := "", agentsview.WithHandover(ctx, handover())
		if lead {
			greeting = CloseFirstText(brief, newestDecisionsLog(dir), transcript)
		}
		fresh, err := start(ctx, dir, name, skip, old, greeting)
		var pstart, server string
		if err == nil {
			pstart, server = identify(context.Background(), fresh.Started.PID)
		}
		return closeStartedMsg{token: token, project: project, st: fresh.Started, codex: &fresh, start: pstart, server: server, err: err, told: cmp.Or(greeting, agentsview.ToldIn(ctx))}
	}
}

// closeTakeReport keeps on record n the report a start of its Codex agent
// gave it (the zero Report, no word of a start, changes nothing), as
// :restart keeps one: one with no name (the person's own notify, or one that
// could not be set up) leaves the record reporting nothing.
func closeTakeReport(n *tree.Node, r tmuxdesk.Report) {
	if r == (tmuxdesk.Report{}) {
		return
	}
	n.ReportAs, n.ReportOwn, n.ReportUnread = r.Name, r.Own, r.Unread
	if r.Name == "" {
		n.ResumeReported = false
	}
}

// closeKeyAs is the key of record n of an agent that runs as tmux session
// session (restore.go startedAs): "tmux:" and the session for a Claude
// agent, the program's row key for one known by its tmux name (Codex).
func closeKeyAs(n *tree.Node, session string) {
	n.LiveKey, n.ClaudeID = "", "tmux:"+session
	if !tracking.BindsByProcess(n) {
		n.ClaudeID = session
	}
	n.LiveKey = tracking.RecordKey(n)
}

// closeStartedCodex is closeStarted for a Codex agent: the record follows the
// new process, keeps its old conversation among its earlier ones and holds
// no conversation until the agent reports its new one (the report its start
// gave it), and the close ends there. A lead's first message went with the
// start (closeStartCodexCmd).
func (m *Model) closeStartedCodex(r *closeState, msg closeStartedMsg) tea.Cmd {
	name, st := r.shown(), msg.st
	var fresh agentsview.CodexFresh
	if msg.codex != nil {
		fresh = *msg.codex
	}
	t, said := m.keyStore().tree, ""
	if n := t.Get(r.node); n != nil {
		n.Paused, n.StoppedByRestart = false, false
		if r.oldID != "" && !slices.Contains(n.PrevResumeIDs, r.oldID) {
			n.PrevResumeIDs = append(n.PrevResumeIDs, r.oldID)
		}
		n.ResumeID, n.ResumeSince, n.ResumeReported = "", "", false
		closeTakeReport(n, fresh.Report)
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: msg.server, Session: st.Name, ID: st.Pane, First: tracking.Proc{PID: st.PID, Start: msg.start}}, At: time.Now()})
		closeKeyAs(n, st.Name)
		_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
		lost := m.closeIdentitySaid(r, n)
		m.agents.NoteRestarted(agentsview.RestoreSpec{Runtime: tree.RuntimeCodex, Dir: r.dir, Name: r.name, Model: n.AgentModel, Skip: n.SkipPermissions,
			Role: n.AgentRole, Effort: n.AgentEffort, Permission: n.AgentPermission, Flags: n.AgentFlags, OwnerName: n.AgentName, AskedName: n.AskedName, ProjectID: r.projectID},
			agentsview.Restored{Name: st.Name, Pane: st.Pane, PID: st.PID})
		said = m.closeModelSaid(r, n) + lost
		m.persistKeys()
	}
	line := "Agent " + common.Quoted(name) + " closed: started again as a new Codex conversation" + said
	if r.oldID != "" {
		line += "; its old conversation " + r.oldID + " stays on disk (codex resume " + r.oldID + " in " + r.dir + ")"
	}
	if st.Note != "" {
		line += "; " + st.Note + " (" + st.Name + ")"
	}
	mayBeIn := agentsview.FirstMayBeIn(fresh.PromptErr)
	if r.lead && mayBeIn {
		line += "; its first message may have gone in (" + common.CleanLine(fresh.PromptErr.Error(), 100) + ")"
	} else if r.lead && fresh.PromptErr != nil {
		line += "; its first message was not typed (" + common.CleanLine(fresh.PromptErr.Error(), 100) + ")"
	} else if r.lead {
		line += "; its first message was typed"
	}
	if fresh.PromptErr == nil && fresh.LinesCut == "" {
		line += closeToldWords(r)
	}
	_ = m.closeLog(r, line)
	lead, path := r.lead, r.briefPath
	wayOut := r.left.WayOut(name)
	release := m.closeClear(r)
	m.notice = "Closed " + name + ": it starts again as a new conversation" + said
	if st.Note != "" {
		why := "the shell left in its pane " + leftWhy(st)
		if st.KeptOpen {
			why = "another pane keeps the tmux session " + common.CleanLine(st.Left, 30) + " open"
		}
		m.notice += ", as " + common.CleanLine(st.Name, 30) + " (" + why + ")"
	}
	switch {
	case agentsview.FirstHeld(fresh.PromptErr):
		m.notice += "; its first message waits: " + common.CleanLine(fresh.PromptErr.Error(), 200)
	case mayBeIn && lead:
		m.notice = "Closed " + name + ", but Arbor can't tell whether its first message went in (" + common.CleanLine(fresh.PromptErr.Error(), 80) + "): look at its pane; if it did not, " + closeBriefHint(path) + said
	case mayBeIn:
		what := "its project lines"
		if fresh.Prompted {
			what = "its identity prompt"
		} else if fresh.Handed {
			what = "its first message, which says where it left off,"
		}
		m.notice += "; Arbor can't tell whether " + what + " went in (" + common.CleanLine(fresh.PromptErr.Error(), 80) + "): look at its pane"
	case lead && fresh.PromptErr != nil:
		m.notice = "Closed " + name + ", but Arbor could not type its first message (" + common.CleanLine(fresh.PromptErr.Error(), 80) + "): " + closeBriefHint(path) + said
	case lead:
		m.notice = "Closed " + name + ": it starts again from its brief" + said
	case fresh.PromptErr != nil && fresh.Handed && !fresh.Prompted:
		m.notice += "; its first message, which says where it left off, was not typed (" + common.CleanLine(fresh.PromptErr.Error(), 80) + ")"
	case fresh.PromptErr != nil && !fresh.Prompted:
		m.notice += "; its project lines were not typed (" + common.CleanLine(fresh.PromptErr.Error(), 80) + ")"
	case fresh.Prompted && fresh.PromptErr != nil:
		m.notice += "; its identity prompt was not typed (" + common.CleanLine(fresh.PromptErr.Error(), 80) + "): paste it yourself"
	case fresh.Prompted:
		m.notice += ", its identity prompt typed as its first message"
	}
	if cut := agentsview.FirstMessageCut(fresh.PromptCut, fresh.LinesCut); cut != "" && fresh.PromptErr == nil {
		m.notice += "; in its first message " + cut
	}
	m.notice += wayOut
	return release
}

// codexItem reads one line of a Codex conversation's file when it is one of
// the conversation's items ("response_item": a message, a tool call and its
// output, the model's thinking): role and text are a message's ("user" or
// "assistant", its text parts joined by line breaks), "" for any other item.
// ok is false for a line that is no item: Codex's own events (each message
// also comes as one, a copy), the turn's settings and the file's first line.
func codexItem(line []byte) (role, text string, ok bool) {
	if !bytes.Contains(line, []byte(`"response_item"`)) {
		return "", "", false
	}
	var rec struct {
		Type    string `json:"type"`
		Payload struct {
			Type    string          `json:"type"`
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &rec) != nil || rec.Type != "response_item" {
		return "", "", false
	}
	if rec.Payload.Type != "message" {
		return "", "", true
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(rec.Payload.Content, &parts)
	var texts []string
	for _, p := range parts {
		if (p.Type == "input_text" || p.Type == "output_text") && strings.TrimSpace(p.Text) != "" {
			texts = append(texts, p.Text)
		}
	}
	return rec.Payload.Role, strings.Join(texts, "\n"), true
}

// closePastedUnseen reports whether a typing's error says the text was
// pasted but Arbor could not see it in the box (the screen was not the one
// Enter may go to, or the pane went into copy mode), so Enter was never
// pressed: tmux did not fail.
func closePastedUnseen(err error) bool {
	return errors.Is(err, tmuxdesk.ErrLeftInBox) && (errors.Is(err, tmuxdesk.ErrScreenChanged) || errors.Is(err, tmuxdesk.ErrPaneInMode))
}

func closeLeftWhy(name, what string, err error, otherwise string) string {
	if why, first := tmuxdesk.WhyInBox(name, err); why != "" {
		return why + "; " + first + ", then send " + what + ", which waits in its input box, or clear the box"
	}
	return otherwise
}

func closeMaybeWhy(err error) string {
	const running = "may be running there: "
	var failed *tmuxdesk.Error
	pressed := errors.Is(err, tmuxdesk.ErrEnterPressed)
	left, first := tmuxdesk.WhyInBox("the agent", err)
	switch {
	case pressed && errors.Is(err, tmuxdesk.ErrStoppedAtShell):
		return "Arbor pressed Enter, but the agent was stopped, and it is on the shell's line in its pane"
	case pressed && errors.Is(err, tmuxdesk.ErrTypedAtShell):
		return "Arbor pressed Enter, but the agent ended, and it is on the shell's line in its pane"
	case pressed && errors.Is(err, tmuxdesk.ErrEndedWhilePasting):
		return "Arbor pressed Enter, but the agent ended before the screen showed whether it ran"
	case pressed && left != "":
		return "Arbor pressed Enter, but could not see whether it ran: " + left + "; " + first
	case pressed && errors.Is(err, tmuxdesk.ErrPasteUnknown):
		return "Arbor pressed Enter, but could not tell whether the agent still ran after that"
	case errors.Is(err, tmuxdesk.ErrStoppedAtShell):
		return "the agent was stopped as it went in, so it is on the shell's line in its pane"
	case errors.Is(err, tmuxdesk.ErrTypedAtShell):
		return "the agent ended as it went in, so it is on the shell's line in its pane"
	case errors.Is(err, tmuxdesk.ErrEndedInBox):
		return "the agent ended with it in its input box, before Arbor pressed Enter"
	case errors.Is(err, tmuxdesk.ErrStoppedWhileTyping):
		return "the agent was stopped as it went in, so the shell in its pane may have it"
	case errors.Is(err, tmuxdesk.ErrEndedWhilePasting):
		return "the agent ended as it went in, so the shell in its pane may have it"
	case errors.Is(err, tmuxdesk.ErrPasteUnknown):
		return "Arbor could not tell whether the agent still ran after it went in"
	case errors.As(err, &failed):
		return running + "tmux failed after it went in (" + common.CleanLine(failed.Error(), 120) + ")"
	case pressed && errors.Is(err, tmuxdesk.ErrScreenChanged):
		return running + "Arbor pressed Enter, but the screen did not show whether it ran"
	case pressed && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)):
		return running + "Arbor pressed Enter, and was cut short before the screen showed whether it ran"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return running + "Arbor's typing was cut short after it went in"
	}
	return running + "Arbor could not see what became of it after it went in"
}
