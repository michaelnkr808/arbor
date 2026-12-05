package agentsview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the Codex part of the desk: Codex CLI agents that live in tmux
// sessions.
//
// The idea in plain words: Claude Code can tell Arbor which agents exist and
// whether they need you; Codex cannot (its session list is a terminal screen,
// not data). But tmux knows which program runs in each pane, so a pane that
// runs "codex" is a Codex agent. To tell "working" from "waiting for your
// approval", Arbor looks at the bottom of that pane once per poll for the
// words Codex prints when it asks. Only the answer (yes or no) is kept; the
// screen text is thrown away at once.

const (
	// codexTailLines is how many lines of a Codex pane are read each poll.
	codexTailLines = 20
	// maxCodexPanes caps how many Codex panes are read per poll, so a pile of
	// sessions cannot make a poll slow.
	maxCodexPanes = 12

	// The two stable lines of Codex's approval prompt.
	codexApprovalQuestion = "Would you like to run the following command?"
	codexApprovalConfirm  = "Press enter to confirm"

	// Runtime names carried by a row.
	runtimeClaude = "claude"
	runtimeCodex  = "codex"

	// The states of a Codex agent, in the words the Agents view uses.
	CodexWorking CodexState = "working"
	// CodexStarting is a screen that shows no evidence of anything yet (a
	// fresh Codex, an update menu). The row says "working", but a change from
	// it to idle is not a finish: nothing was ever seen working.
	CodexStarting CodexState = "starting"
	CodexIdle     CodexState = "idle"
	CodexNeedsYou CodexState = "needs you"
)

// CodexState is what a Codex agent's screen shows: one of
// codexWorking, codexStarting, codexIdle or codexNeedsYou (above).
// It is a named type so a switch over it can be checked.
type CodexState string

// The lines that tell the states of a Codex screen apart. They were read from
// a real Codex (0.166) on a private tmux server: while it works, a status line
// "• Working (12s • esc to interrupt)" sits just above the composer; idle, the
// composer "› Ask Codex to do anything" is at the bottom with no such line.
const (
	codexWorkingMark = "esc to interrupt"
	codexComposer    = "›"
	// How far up from the bottom each mark is looked for.
	codexWorkingWindow  = 8
	codexComposerWindow = 6
	codexQuestionWindow = 10
	codexConfirmWindow  = 3
)

// nonBlankTail is the last n lines of a screen that have text, trimmed.
func nonBlankTail(screen string, n int) []string {
	var lines []string
	for _, line := range strings.Split(screen, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

// anyContains reports whether any of the last n lines holds text.
func anyContains(lines []string, n int, text string) bool {
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for _, line := range lines {
		if strings.Contains(line, text) {
			return true
		}
	}
	return false
}

// CodexNeedsApproval reports whether a Codex pane is waiting for an approval.
// The prompt is anchored to the bottom of the screen: Codex's confirm line is
// the last line with text. The same words further up (a command's output, or
// source code on screen with the composer below) do not count, and neither
// does a prompt that was answered and has output below it. The question line,
// within a few lines above, also counts when only a line or two of footer
// follows the confirm line.
func CodexNeedsApproval(screen string) bool {
	lines := nonBlankTail(screen, codexTailLines)
	if len(lines) == 0 {
		return false
	}
	if strings.Contains(lines[len(lines)-1], codexApprovalConfirm) {
		return true
	}
	return anyContains(lines, codexConfirmWindow, codexApprovalConfirm) &&
		anyContains(lines, codexQuestionWindow, codexApprovalQuestion)
}

// CodexScreenState works out a Codex agent's state from the bottom of its
// screen: "needs you" at an approval prompt, "working" while the status line
// "Working (...esc to interrupt)" is up, "idle" when the composer is at the
// bottom with no such line. A screen that shows none of these (an update
// notice, or a Codex that is starting) stays "working": there is no evidence
// it is waiting.
func CodexScreenState(screen string) CodexState {
	if CodexNeedsApproval(screen) {
		return CodexNeedsYou
	}
	lines := nonBlankTail(screen, codexTailLines)
	if anyContains(lines, codexWorkingWindow, codexWorkingMark) {
		return CodexWorking
	}
	for _, line := range lastLines(lines, codexComposerWindow) {
		if strings.HasPrefix(line, codexComposer) {
			return CodexIdle
		}
	}
	return CodexStarting
}

// lastLines is the last n of lines (all of them when there are fewer).
func lastLines(lines []string, n int) []string {
	if len(lines) > n {
		return lines[len(lines)-n:]
	}
	return lines
}

// CodexPane is one Codex agent found in tmux. It holds the session's name,
// project and state; never any of the screen text.
type CodexPane struct {
	Name        string     // the tmux session
	State       CodexState // codexWorking, codexIdle or codexNeedsYou
	Created     time.Time  // when its tmux session was created, for the age
	ProjectID   string     // the project the pane's folder belongs to
	ProjectName string
	Found       bool   // false means "Other"
	Path        string // the pane's folder, for R (review.go)
	PaneID      string // the tmux pane that runs codex, to read its screen for the quiet check
}

// CodexResult is what one poll learned about Codex agents.
type CodexResult struct {
	Ok    bool // false when tmux could not be asked: keep the old answer
	Panes []CodexPane
}

// AskCodex finds the Codex panes and works out each one's state. It runs in
// the poll command (a goroutine), never in Update. The captured text lives
// only inside this function.
func AskCodex(ctx context.Context, desk *tmuxdesk.Desk, ws *workspace.Workspace) CodexResult {
	if desk == nil || !desk.Available() {
		return CodexResult{}
	}
	found, err := desk.CodexPanes(ctx)
	if err != nil {
		return CodexResult{}
	}
	res := CodexResult{Ok: true}
	for _, p := range found {
		if len(res.Panes) == maxCodexPanes {
			break
		}
		pane := CodexPane{Name: p.Session, State: CodexStarting, Created: p.Created, Path: p.Path, PaneID: p.PaneID}
		// The codex pane itself is read (a session may have other panes). A
		// failed capture leaves the state at "working": no evidence of a prompt.
		if screen, err := desk.CapturePaneByID(ctx, p.PaneID, codexTailLines); err == nil {
			pane.State = CodexScreenState(screen)
		}
		if proj, ok, err := projectForDir(ws, p.Path); err == nil && ok {
			pane.ProjectID, pane.ProjectName, pane.Found = proj.ID, proj.Name, true
		}
		res.Panes = append(res.Panes, pane)
	}
	return res
}

// claudeTmuxNames is the set of tmux sessions that host a Claude Code agent.
// A session that hosts one is shown as that agent, never also as Codex.
func (m *State) claudeTmuxNames() map[string]bool {
	names := map[string]bool{}
	for _, name := range m.agents.TmuxNames {
		names[name] = true
	}
	return names
}

// addCodexRows adds a row for each Codex agent to the rows of its project
// (byGroup is keyed by project id, "" for Other; names maps project ids to
// their names for the heading).
func (m *State) addCodexRows(byGroup map[string][]Row, names map[string]string) {
	claude := m.claudeTmuxNames()
	for _, p := range m.agents.CodexPanes {
		if claude[p.Name] {
			continue
		}
		id := ""
		if p.Found {
			id = p.ProjectID
			names[id] = p.ProjectName
		}
		byGroup[id] = append(byGroup[id], m.codexRow(p))
	}
}

// codexNames is the set of tmux sessions found to run Codex.
func (m *State) codexNames() map[string]bool {
	names := map[string]bool{}
	for _, p := range m.agents.CodexPanes {
		names[p.Name] = true
	}
	return names
}

// codexRow is the row of one Codex agent. It is jumpable (enter, twice) like
// a Claude agent in tmux, and has no session, so s, d and x refuse it: Arbor
// never ends a Codex session.
func (m *State) codexRow(p CodexPane) Row {
	// Two different keys name this row. row.key ("codex:<name>") identifies the
	// row for the cursor and is different from a Claude row's key. The jump
	// confirmation id is "tmux:<name>" (see agentsEnter), the same one a tmux
	// session Claude has not listed uses, because the jump goes to a tmux
	// session whatever runs in it.
	row := Row{Key: "codex:" + p.Name, TmuxName: p.Name, Rank: RankWorking, PaneDir: p.Path}
	shown := p.State
	if shown == CodexStarting {
		shown = CodexWorking // the row has no word of its own for "no evidence yet"
	}
	row.AgentRow = ui.AgentRow{
		Name:    common.CleanLine(p.Name, common.MaxTitleRunes),
		State:   string(shown),
		Age:     common.ShortAge(p.Created),
		Runtime: runtimeCodex,
	}
	switch p.State {
	case CodexNeedsYou:
		row.Warn, row.Rank = true, RankNeedsYou
	case CodexIdle:
		row.Rank = RankIdle
	case CodexWorking, CodexStarting:
		// working and starting keep the working rank the row began with
	}
	if p.State == CodexWorking {
		m.markQuiet(&row, p.Name) // agents_quiet.go
	}
	if st, ok := m.agents.Started[p.Name]; ok && st.Skip {
		row.Tag = "skip"
	}
	m.decorateRow(&row)
	m.markTokens(&row) // context size and cold mark (agents_tokens.go)
	return row
}

// codexProjectName is the project a Codex agent's folder belongs to, or "Other".
func (m *State) codexProjectName(name string) string {
	for _, p := range m.agents.CodexPanes {
		if p.Name == name && p.Found {
			return p.ProjectName
		}
	}
	return "Other"
}

// CodexRowDetail is the right pane for a Codex agent.
func (m *State) CodexRowDetail(row Row) ui.ClaudeDetail {
	d := ui.ClaudeDetail{Name: row.Name, Project: m.codexProjectName(row.TmuxName), State: row.State}
	d.Hint = "A Codex agent. " + m.tmuxHint()
	if row.State == string(CodexNeedsYou) {
		d.Reason = "Codex is asking you to approve a command; press Enter to show it beside Arbor and answer"
	}
	m.addTitle(&d, row.TmuxName, "")
	return d
}

// ---- the role prompt as the first message ----

// MaxPromptFile is the most of a prompt file that is read.
const MaxPromptFile = 64 * 1024

// CodexComposerWait is how long Arbor waits for Codex's input line before it
// gives up on typing the role prompt (a variable so a test can shorten it).
var CodexComposerWait = 10 * time.Second

// codexPromptBlocked is what the bar says when Codex never showed its input
// line, so the role prompt was not typed.
const codexPromptBlocked = "Codex is showing a prompt; show it with Enter to answer it, then paste the role prompt yourself"

// takeCodexPrompt is for a Codex agent only. Codex has no system-prompt flag,
// so the prompt file is not passed to it. Instead the file is read here, the
// option is cleared (tmuxdesk refuses a prompt file for Codex), and the text
// comes back to be typed in as the first message. cut says the text was cut
// to fit. The last result is the reason the agent can't start, or "". A
// Claude agent is left alone.
func takeCodexPrompt(opts *tmuxdesk.StartOptions) (text string, cut bool, problem string) {
	if opts.Program != tmuxdesk.ProgramCodex || opts.PromptFile == "" {
		return "", false, ""
	}
	path := opts.PromptFile
	opts.PromptFile = ""
	text, cut, err := ReadPromptText(path)
	if err != nil {
		return "", false, "Could not read the prompt file " + common.CleanLine(path, 40) + ": " + common.CleanLine(err.Error(), 80)
	}
	return text, cut, ""
}

// ReadPromptText reads the start of a prompt file as a single cleaned line of
// text, ready for tmuxdesk.SendText. cut is true when the file or the text was
// longer than what is kept. A read error is returned as an error.
func ReadPromptText(path string) (text string, cut bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	// One byte more than the limit tells whether the file was longer.
	data, err := io.ReadAll(io.LimitReader(f, MaxPromptFile+1))
	if err != nil {
		return "", false, err
	}
	cut = len(data) > MaxPromptFile
	if cut {
		data = data[:MaxPromptFile]
	}
	text, textCut := tmuxdesk.CleanSendTextCut(string(data))
	if text == "" {
		return "", false, errors.New("the file has no text")
	}
	return text, cut || textCut, nil
}

// PromptSentMsg is the answer to typing a Codex agent's first message.
type PromptSentMsg struct {
	Name string // the tmux session
	Cut  bool   // the prompt was cut to fit
	Err  error
}

// sendFirstMessageCmd types the role prompt into a new Codex agent. It waits
// for Codex's input line first (SendFirstMessage), so it runs as a command,
// off the Update loop.
func (m *State) sendFirstMessageCmd(session, text string, cut bool) tea.Cmd {
	desk, ctx := m.desk, m.agents.Ctx
	return func() tea.Msg {
		callCtx, cancel := context.WithTimeout(ctx, CodexComposerWait+desk.SettleDelay+callTimeout)
		defer cancel()
		err := desk.SendFirstMessage(callCtx, session, text, CodexComposerWait)
		return PromptSentMsg{Name: session, Cut: cut, Err: err}
	}
}

// HandlePromptSent says how typing the role prompt went. The log gets nothing
// (the prompt is never logged).
func (m *State) HandlePromptSent(msg PromptSentMsg) tea.Cmd {
	name := common.CleanLine(msg.Name, noticeNameRunes)
	switch {
	case msg.Err == nil:
		m.host.SetNotice("Sent the role prompt to " + name + " as its first message")
		if msg.Cut {
			m.host.SetNotice(m.host.Notice() + fmt.Sprintf(" (cut at %d characters)", tmuxdesk.MaxSendBytes))
		}
	case errors.Is(msg.Err, tmuxdesk.ErrComposerNotShown):
		m.host.SetNotice(codexPromptBlocked)
	default:
		m.host.SetNotice("Could not send the role prompt to " + name + ": " + common.ClaudeErrorText(msg.Err))
	}
	return nil
}

// ---- who needs you ----
