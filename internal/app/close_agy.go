package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// agyProgram is the program word of an Antigravity agent's pane.
var agyProgram = programs.ByID(programs.IDAntigravity).Program

// closeAgySend is the checked path for Arbor's wrap-up into an Antigravity
// agent (autopilotSender.SendAntigravity), nil without a desk that may type.
// Tests put their own in leadSendFn.
func (m *Model) closeAgySend() func(ctx context.Context, t autopilot.Target, text string) error {
	if m.leadSendFn != nil {
		return m.leadSendFn
	}
	if m.leadSend() == nil || m.autopilot.sender == nil {
		return nil
	}
	return m.autopilot.sender.SendAntigravity
}

// SendAntigravity types text into an Antigravity agent's pane as one pasted
// line, the way r replies to one (Desk.Reply: Enter only once the box shows
// the text), or says why it typed nothing: the pane's own process must still
// be the one Arbor started there (PanePID), and Antigravity must sit idle at
// its box with no question on screen and nothing typed in it (its
// placeholder does not count).
func (s *autopilotSender) SendAntigravity(ctx context.Context, t autopilot.Target, text string) error {
	if n := utf8.RuneCountInString(text); n > closeCodexWrapUpMax {
		return fmt.Errorf("the message is %d characters, more than Arbor types into Antigravity at once (%d)", n, closeCodexWrapUpMax)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.readyAgy(ctx, t); err != nil {
		return err
	}
	_, err := s.d.Reply(ctx, tmuxdesk.Target{PaneID: t.Pane, Session: t.Session}, agyProgram, text)
	return s.afterTypingIn(ctx, t, err, tmuxdesk.AntigravityInputText)
}

// readyAgy is ready for an Antigravity agent: the same process in its pane,
// then idle at an empty box.
func (s *autopilotSender) readyAgy(ctx context.Context, t autopilot.Target) error {
	if t.PanePID > 1 {
		p, err := s.d.PaneProcess(ctx, t.Pane)
		if err != nil {
			return errors.New("Arbor can't tell which program runs in its pane (" + common.CleanLine(err.Error(), 80) + ")")
		}
		if pid, _, _ := strings.Cut(p, "/"); pid != strconv.Itoa(t.PanePID) {
			return errors.New("its pane runs another program than the Antigravity Arbor started there")
		}
	}
	return s.readyIn(ctx, t, agyProgram)
}

// closeAgyReadyLook is the look :close's y way out makes at an Antigravity
// agent's pane (readyAgy), nil without a desk. Tests stand in for it.
var closeAgyReadyLook = func(m *Model) func(context.Context, autopilot.Target) error {
	if m.leadSend() == nil || m.autopilot.sender == nil {
		return nil
	}
	return m.autopilot.sender.readyAgy
}

// closeAgyScreenLines is how much of an Antigravity agent's pane the wait
// for its wrap-up reads.
const closeAgyScreenLines = 200

// closeAgyScreen reads an Antigravity agent's pane for the wait for its
// wrap-up, nil without a desk. Tests stand in for it.
var closeAgyScreen = func(m *Model) func(ctx context.Context, pane string) (string, error) {
	if m.autopilot.sender == nil || m.autopilot.sender.d == nil {
		return nil
	}
	d := m.autopilot.sender.d
	return func(ctx context.Context, pane string) (string, error) {
		return d.CapturePaneByID(ctx, pane, closeAgyScreenLines)
	}
}

// closeAgySummaryCmd is the wait's look at an idle Antigravity agent, in a
// command: done when its answer to the wrap-up on screen
// (tmuxdesk.AntigravityAnswer) ends in the wrap-up's labelled last lines
// (closeAgyDone). Antigravity keeps its conversation where Arbor can't read
// it, so its screen is what is read.
func (m *Model) closeAgySummaryCmd(r *closeState) tea.Cmd {
	return m.closeScreenSummaryCmd(r, tmuxdesk.AntigravityAnswer)
}

func (m *Model) closeScreenSummaryCmd(r *closeState, answer func(string) string) tea.Cmd {
	read, pane, token, project := closeAgyScreen(m), r.target.Pane, r.token, r.projectID
	return func() tea.Msg {
		msg := closeSummaryMsg{token: token, project: project, size: -1}
		if read == nil {
			return msg
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		screen, err := read(ctx, pane)
		if err == nil {
			msg.said, msg.done = closeAgyEnding(answer(screen))
		}
		return msg
	}
}

// closeStartAgy starts the stopped Antigravity agent again in a new
// conversation (agentsview.StartAntigravityFresh). Tests replace it: no test
// starts a real Antigravity.
var closeStartAgy = func(m *Model) func(ctx context.Context, dir, name string, skip bool, greeting string) (agentsview.AntigravityFresh, error) {
	return m.agents.StartAntigravityFresh
}

// closeStartAgyCmd is closeStopped's start for an Antigravity agent, in a
// command: a new conversation, no --conversation of the old one. A lead's
// first message (CloseFirstText) goes with the start, after its identity's
// prompt.
func (m *Model) closeStartAgyCmd(r *closeState, n *tree.Node) tea.Cmd {
	start, dir, name, token, project, skip := closeStartAgy(m), r.dir, r.name, r.token, r.projectID, n.SkipPermissions && !r.left.Barred
	lead, brief := r.lead, r.briefPath
	old := ""
	if r.oldID != "" {
		old = filepath.Join(agycli.Home(m.userHome), "conversations", r.oldID+".db")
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

// closeStartedAgy is closeStarted for an Antigravity agent: the record
// follows the new process, keeps its old conversation among its earlier
// ones, so it is never learned again, and holds no conversation until the
// new one is learned from Antigravity's own files (agentops
// learnConversations), and the close ends there.
func (m *Model) closeStartedAgy(r *closeState, msg closeStartedMsg) tea.Cmd {
	return m.closeStartedFresh(r, msg, programs.ByID(programs.IDAntigravity), "conversation")
}

func (m *Model) closeStartedFresh(r *closeState, msg closeStartedMsg, k programs.Kind, word string) tea.Cmd {
	name, st := r.shown(), msg.st
	var fresh agentsview.AntigravityFresh
	if msg.agy != nil {
		fresh = *msg.agy
	}
	t, said := m.keyStore().tree, ""
	if n := t.Get(r.node); n != nil {
		n.Paused, n.StoppedByRestart = false, false
		if r.oldID != "" && !slices.Contains(n.PrevResumeIDs, r.oldID) {
			n.PrevResumeIDs = append(n.PrevResumeIDs, r.oldID)
		}
		n.ResumeID, n.ResumeSince, n.ResumeReported = "", "", false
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
	line := "Agent " + common.Quoted(name) + " closed: started again as a new " + k.Name + " " + word + said
	if r.oldID != "" {
		line += "; its old " + word + " " + r.oldID + " stays on disk (" + strings.Join(append([]string{k.Program}, programs.Filled(k.Launch().Resume, r.oldID, r.dir)...), " ") + " in " + r.dir + ")"
	}
	if st.Note != "" {
		line += "; " + st.Note + " (" + st.Name + ")"
	}
	if r.lead {
		line += "; its first message went with its start"
	}
	if fresh.LinesCut == "" {
		line += closeToldWords(r)
	}
	_ = m.closeLog(r, line)
	lead := r.lead
	wayOut := r.left.WayOut(name)
	release := m.closeClear(r)
	m.notice = "Closed " + name + ": it starts again as a new " + word + said
	if st.Note != "" {
		why := "the shell left in its pane " + leftWhy(st)
		if st.KeptOpen {
			why = "another pane keeps the tmux session " + common.CleanLine(st.Left, 30) + " open"
		}
		m.notice += ", as " + common.CleanLine(st.Name, 30) + " (" + why + ")"
	}
	switch {
	case lead:
		m.notice = "Closed " + name + ": it starts again from its brief" + said
	case fresh.Prompted && !fresh.PromptCut:
		m.notice += ", its identity prompt given with its start"
	}
	if cut := agentsview.FirstMessageCut(fresh.PromptCut, fresh.LinesCut); cut != "" {
		m.notice += "; " + cut
	}
	m.notice += wayOut
	return release
}

// closeAgyDone reports whether an answer on Antigravity's screen ends in the
// wrap-up's labelled lines, in their order (closeWrapUpEnding): the last
// label starts one of the answer's last lines, and each label before it
// starts a line a little above the next one (a long line wraps on screen).
// The wrap-up's own words name the labels too, but never at the start of its
// last lines.
func closeAgyDone(answer string) bool {
	_, done := closeAgyEnding(answer)
	return done
}

func closeAgyEnding(answer string) (string, bool) {
	lines := strings.Split(strings.TrimSpace(answer), "\n")
	at := len(lines)
	for i := len(closeWrapUpEnding) - 1; i >= 0; i-- {
		label := strings.ToLower(closeWrapUpEnding[i].label)
		found := -1
		for j := at - 1; j >= 0 && j >= at-closeAgyWrapRows; j-- {
			t := strings.ToLower(strings.NewReplacer("*", "", "`", "", "_", "").Replace(lines[j]))
			if strings.HasPrefix(strings.TrimLeft(t, " \t->#●"), label) {
				found = j
				break
			}
		}
		if found < 0 {
			return "", false
		}
		at = found
	}
	return strings.Join(lines[at:], "\n"), true
}

// closeAgyWrapRows is how many screen lines one labelled line of the wrap-up
// may take in Antigravity's pane.
const closeAgyWrapRows = 4
