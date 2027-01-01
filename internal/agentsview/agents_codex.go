package agentsview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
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
// words Codex prints when it asks. Only the answer (yes or no) is kept,
// and in memory the last answer of a program whose own file is read beside
// its screen; the rest of the screen text is thrown away at once.

const (
	// codexTailLines is how many lines of a Codex pane are read each poll.
	codexTailLines = 20
	screenNotRead  = "its screen was not read at the last poll, so Arbor can't tell that it is still idle; try again in a moment"

	// The two stable lines of Codex's approval prompt.
	codexApprovalQuestion = "Would you like to run the following command?"
	codexApprovalConfirm  = "Press enter to confirm"

	// Runtime names carried by a row.
	runtimeClaude = "claude"
	runtimeCodex  = "codex"

	// The states of a Codex agent, in the words the Agents view uses.
	CodexWorking CodexState = "working"
	// CodexStarting is a screen that shows no evidence of anything yet (a
	// fresh Codex). The row says "working", but a change from
	// it to idle is not a finish: nothing was ever seen working.
	CodexStarting CodexState = "starting"
	CodexIdle     CodexState = "idle"
	CodexNeedsYou CodexState = "needs you"

	OpenCodeRunning = "running"
	OpenCodeUnknown = "unknown"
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
	codexBootsOne    = "Booting MCP server"
	codexBootsMany   = "Starting MCP servers"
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

const (
	codexTrustAsks  = "Codex asks whether you trust this folder"
	codexUpdateAsks = "Codex is offering an update"
	codexSignInAsks = "Codex is asking you to sign in"
)

func codexStartAsks(screen string) string {
	switch tmuxdesk.CodexStartRefusal(screen) {
	case tmuxdesk.RefusalTrust:
		return codexTrustAsks
	case tmuxdesk.RefusalUpdate:
		return codexUpdateAsks
	case tmuxdesk.RefusalSignIn:
		return codexSignInAsks
	}
	return ""
}

// CodexScreenState works out a Codex agent's state from the bottom of its
// screen: "needs you" at an approval prompt, the folder trust screen, the
// update screen or the sign-in screen, "working" while the status line
// "Working (...esc to interrupt)" is up, "idle" when the composer is at the
// bottom with no such line. A screen that shows none of these (a Codex that is
// starting) stays "working": there is no evidence it is waiting.
func CodexScreenState(screen string) CodexState {
	if CodexNeedsApproval(screen) || codexStartAsks(screen) != "" {
		return CodexNeedsYou
	}
	lines := nonBlankTail(screen, codexTailLines)
	if anyContains(lines, codexWorkingWindow, codexWorkingMark) {
		if codexBoots(lastLines(lines, codexWorkingWindow)) {
			return CodexStarting
		}
		return CodexWorking
	}
	for _, line := range lastLines(lines, codexComposerWindow) {
		if strings.HasPrefix(line, codexComposer) {
			return CodexIdle
		}
	}
	return CodexStarting
}

func codexBoots(lines []string) bool {
	boots := false
	for _, line := range lines {
		if !strings.Contains(line, codexWorkingMark) {
			continue
		}
		if !strings.Contains(line, codexBootsOne) && !strings.Contains(line, codexBootsMany) {
			return false
		}
		boots = true
	}
	return boots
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
	Runtime     string
	Model       string
	Asks        string
	Question    tmuxdesk.Question
	NotIdle     string
	Asked       bool
	said        string
	size        string
	turn        time.Time
	Unread      bool
	PanePID     int
	PaneStart   string
	PaneArgv    []string
	Failed      bool
	Size        string
	Active      int64
	proc        int
	began       time.Time
	line        []string
	resumes     bool
	resumed     string
	level       string
	unsettled   int
	kept        bool
	byHand      bool
	shown       string
	shownFrom   string
	unreported  bool
	told        bool
	looked      time.Time
	ends        []common.TurnEnd
	report      string
	proven      bool
	runsConv    string
	runs        int
	below       tracking.Pane
}

func (p CodexPane) who() string { return p.PaneID + " " + strconv.Itoa(p.proc) }

// CodexResult is what one poll learned about Codex agents.
type CodexResult struct {
	Ok    bool // false when tmux could not be asked: keep the old answer
	Panes []CodexPane
}

// AskCodex finds the Codex panes and works out each one's state. It runs in
// the poll command (a goroutine), never in Update. The captured text lives
// only inside this function.
func AskCodex(ctx context.Context, desk *tmuxdesk.Desk, ws *workspace.Workspace) CodexResult {
	codex, _ := AskAgentPanes(ctx, desk, ws)
	return codex
}

func AskAgentPanes(ctx context.Context, desk *tmuxdesk.Desk, ws *workspace.Workspace) (codex, openCode CodexResult) {
	codex, openCode, _ = askAllPanes(ctx, desk, ws)
	return codex, openCode
}

func askAllPanes(ctx context.Context, desk *tmuxdesk.Desk, ws *workspace.Workspace) (codex, openCode, basic CodexResult) {
	if desk == nil || !desk.Available() {
		return CodexResult{}, CodexResult{}, CodexResult{}
	}
	cx, oc, bs, err := desk.AllAgentPanes(ctx)
	if err != nil {
		return CodexResult{}, CodexResult{}, CodexResult{}
	}
	for i := range cx {
		cx[i].Program = tmuxdesk.ProgramCodex
	}
	for i := range oc {
		oc[i].Program = programs.ByID(programs.IDOpenCode).Program
	}
	all := paneResult(ctx, desk, ws, slices.Concat(cx, oc, bs), true).Panes
	closed := func(CodexPane) bool { return false }
	if len(all) > 0 {
		if sizes, pids, err := desk.PaneSizesAndPIDs(ctx); err == nil {
			for i := range all {
				all[i].Size, all[i].proc = sizes[all[i].PaneID], pids[all[i].PaneID]
			}
			closed = func(p CodexPane) bool { return len(pids) > 0 && pids[p.PaneID] == 0 }
		}
	}
	part := func(from, n int) CodexResult {
		return CodexResult{Ok: true, Panes: slices.DeleteFunc(slices.Clone(all[from:from+n]), closed)}
	}
	return part(0, len(cx)), part(len(cx), len(oc)), part(len(cx)+len(oc), len(bs))
}

func paneResult(ctx context.Context, desk *tmuxdesk.Desk, ws *workspace.Workspace, found []tmuxdesk.CodexPane, screens bool) CodexResult {
	res := CodexResult{Ok: true}
	notes := make([]tmuxdesk.ScreenNote, len(found))
	if screens {
		notes = desk.ReadScreens(ctx, found, codexTailLines, screenLook)
	}
	for i, p := range found {
		pane := CodexPane{Name: p.Session, Created: p.Created, Path: p.Path, PaneID: p.PaneID, Active: p.Active, byHand: p.ByHand}
		pane.Runtime = programs.ByProgram(p.Program).Runtime
		if screenLook(p.Program) != nil {
			pane.takeNote(p.Program, notes[i])
		}
		if proj, ok, err := projectForDir(ws, p.Path); err == nil && ok {
			pane.ProjectID, pane.ProjectName, pane.Found = proj.ID, proj.Name, true
		}
		res.Panes = append(res.Panes, pane)
	}
	return res
}

func (p *CodexPane) takeNote(program string, note tmuxdesk.ScreenNote) {
	p.State, p.Model, p.Asks, p.NotIdle, p.Failed, p.Unread = CodexState(note.State), note.Model, note.Asks, note.NotIdle, note.Failed, note.Unread
	p.Question = note.Question
	p.Asked, p.said, p.level, p.unreported = note.Asked, note.Said, note.Level, note.Unreported
	p.size = note.Context
	switch {
	case note.State == "":
		p.State, p.NotIdle = CodexStarting, unreadNotIdle(program)
	case !note.Unread || p.State != CodexIdle:
	case note.Unsettled && !programs.ByProgram(program).IsCodex():
		p.State, p.NotIdle = CodexStarting, unreadNotIdle(program)
	default:
		p.NotIdle = screenNotRead
	}
}

func screenLook(program string) func(text string) tmuxdesk.ScreenNote {
	if programs.ByProgram(program).IsCodex() {
		return func(text string) tmuxdesk.ScreenNote {
			state := CodexScreenState(text)
			note := tmuxdesk.ScreenNote{State: string(state), Model: codexScreenModel(text), Asks: codexStartAsks(text), Rests: state == CodexIdle}
			if state == CodexNeedsYou {
				note.Question = ScreenQuestion(program, text)
			}
			return note
		}
	}
	read := screenReaderOf(program)
	if read == nil {
		return nil
	}
	return func(text string) tmuxdesk.ScreenNote {
		state, model := read(text)
		if own := screenModels[programs.ByProgram(program).ID]; own != nil {
			model = own(text)
		}
		note := tmuxdesk.ScreenNote{State: string(state), Model: model, Level: screenLevel(program, model, text), Rests: state == CodexIdle, NotIdle: screenNotIdle(program, text), Failed: screenFailed(program, state, text), Unreported: unreportedOnScreen(program, text)}
		if k := programs.ByProgram(program); k.ScreenSize {
			note.Context = screenSizes[k.ID](text)
		}
		if asks := screenAsksOf(program); asks != nil && state == CodexNeedsYou {
			note.Asks = asks(text)
		}
		if state == CodexNeedsYou {
			note.Question = ScreenQuestion(program, text)
		}
		if state == CodexIdle {
			id := programs.ByProgram(program).ID
			said := answerOnScreen(id, text)
			note.Asked = askedIn(id, said, "")
			if fileAnswers[id] != nil {
				note.Said = said
			}
		}
		return note
	}
}

func unreadNotIdle(program string) string {
	switch k := programs.ByProgram(program); {
	case k.IsOpenCode():
		return tmuxdesk.OpenCodeUnreadWhy
	case k.IsMuse():
		return museNotIdleWords + tmuxdesk.MuseUnreadWhy
	case k.IsGrok():
		return tmuxdesk.GrokUnreadWhy
	}
	return ""
}

func screenNotIdle(program, text string) string {
	k := programs.ByProgram(program)
	why, _ := tmuxdesk.NotIdle(k, text)
	if why != "" && k.IsMuse() {
		return museNotIdleWords + why
	}
	return why
}

const museNotIdleWords = "not idle: "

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
func (m *State) addCodexRows(byGroup map[string][]Row, names map[string]string, again startsAgain) {
	claude := m.claudeTmuxNames()
	add := func(panes []CodexPane, rowOf func(CodexPane) Row) {
		for _, p := range panes {
			if claude[p.Name] {
				continue
			}
			if again.standsForPane(p) {
				again.hear(p.PaneID, rowOf(p))
				continue
			}
			id := ""
			if p.Found {
				id = p.ProjectID
				names[id] = p.ProjectName
			}
			byGroup[id] = append(byGroup[id], rowOf(p))
		}
	}
	add(m.agents.CodexPanes, m.codexRow)
	add(m.agents.OpenCodePanes, m.openCodeRow)
	add(m.agents.BasicPanes, m.basicRow)
}

func (m *State) basicDetail(row Row) ui.ClaudeDetail {
	k := programs.ByRuntime(row.Runtime)
	d := ui.ClaudeDetail{Name: row.Name, Project: m.codexProjectName(row.TmuxName), State: row.State}
	d.Reason = m.AskingWords(row)
	d.Hint = k.Article() + " " + k.Name + " agent" + m.identityWords(row) + ". " + k.SupportNote() + ". " + k.StartNote + m.tmuxHint()
	return d
}

func (m *State) AskingWords(row Row) string {
	if limit := m.LimitWords(row); limit != "" {
		return limit
	}
	if !row.NeedsYou() || row.Asks == "" {
		return ""
	}
	return "It asks \"" + row.Asks + "\"; answer it in its pane"
}

func (m *State) LimitWords(row Row) string {
	k := programs.ByRuntime(row.Runtime)
	if !row.NeedsYou() || row.Asks == "" || !slices.ContainsFunc(m.panesOf(k), func(p CodexPane) bool {
		return p.Name == row.TmuxName && tmuxdesk.StopClears(k, p.NotIdle)
	}) {
		return ""
	}
	return strings.TrimSuffix(row.Asks, ".") + "; " + tmuxdesk.StopClearsWayOn(row.Name)
}

func (m *State) IdentityOf(row Row) string {
	return common.CleanLine(m.agents.Started[row.TmuxName].Role, 40)
}

func (m *State) identityWords(row Row) string {
	if id := m.IdentityOf(row); id != "" {
		return ", started as the identity " + id
	}
	return ""
}

func (m *State) basicRow(p CodexPane) Row {
	k := programs.ByRuntime(p.Runtime)
	row := Row{Key: k.RowKey(p.Name), TmuxName: p.Name, Rank: RankWorking, PaneDir: p.Path, ShownModel: p.Model, Since: p.Created}
	row.AgentRow = ui.AgentRow{Name: common.CleanLine(p.Name, common.MaxTitleRunes), State: OpenCodeRunning, Age: common.ShortAge(p.Created), Runtime: k.Runtime}
	if k.IsMuse() {
		row.State = OpenCodeUnknown
	}
	switch {
	case k.State != programs.StateFromScreen:
	case p.State == CodexIdle:
		row.State, row.Rank = string(CodexIdle), RankIdle
	case p.State == CodexWorking:
		row.State = string(CodexWorking)
	}
	screenState(&row, k, p.State)
	if p.State == CodexWorking {
		m.markQuiet(&row, p.Name)
	}
	if row.NeedsYou() {
		row.Asks = p.Asks
	}
	tagSkip(&row, m.paneSkips(k, p))
	m.markTokens(&row)
	m.markScreenModel(&row, p)
	markAsked(&row, p.Asked)
	return row
}

func (m *State) openCodeDetail(row Row) ui.ClaudeDetail {
	k := programs.ByID(programs.IDOpenCode)
	d := ui.ClaudeDetail{Name: row.Name, Project: m.codexProjectName(row.TmuxName), State: row.State}
	d.Hint = "An " + k.Name + " agent: " + k.Warning + ". " + m.tmuxHint()
	if row.Warn && row.Rank == RankNeedsYou {
		d.Reason = k.Name + " is asking for a permission or an answer; answer it in its pane"
	}
	return d
}

// startedModel is the model an agent was started with: this
// window's own start record, else the model its saved record keeps, which
// every other window and a restarted Arbor read. "" when neither knows it.
func (m *State) startedModel(name string) string {
	if model := m.agents.Started[name].Model; model != "" {
		return model
	}
	r, _ := m.roles.get(name)
	return r.Model
}

func (m *State) openCodeRow(p CodexPane) Row {
	k := programs.ByID(programs.IDOpenCode)
	row := Row{Key: k.RowKey(p.Name), TmuxName: p.Name, Rank: RankWorking, PaneDir: p.Path, ShownModel: m.startedModel(p.Name), Since: p.Created}
	row.AgentRow = ui.AgentRow{Name: common.CleanLine(p.Name, common.MaxTitleRunes), State: OpenCodeUnknown, Age: common.ShortAge(p.Created), Runtime: k.Runtime}
	screenState(&row, k, p.State)
	if p.State == CodexWorking {
		m.markQuiet(&row, p.Name)
	}
	m.markTokens(&row)
	p.Runtime = k.Runtime
	m.markScreenModel(&row, p)
	return row
}

// codexNames is the set of tmux sessions found to run Codex.
func (m *State) codexNames() map[string]bool {
	names := map[string]bool{}
	for _, p := range slices.Concat(m.agents.CodexPanes, m.agents.OpenCodePanes, m.agents.BasicPanes) {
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
	row := Row{Key: programs.CodexKey(p.Name), TmuxName: p.Name, Rank: RankWorking, PaneDir: p.Path, Since: p.Created}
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
		row.Warn, row.Rank, row.Asks = true, RankNeedsYou, p.Asks
	case CodexIdle:
		row.Rank = RankIdle
	case CodexWorking, CodexStarting:
		// working and starting keep the working rank the row began with
	}
	if p.State == CodexWorking {
		m.markQuiet(&row, p.Name) // agents_quiet.go
	}
	tagSkip(&row, m.paneSkips(codexKind(), p))
	m.decorateRow(&row)
	m.markTokens(&row) // context size and cold mark (agents_tokens.go)
	return row
}

// codexProjectName is the project a Codex agent's folder belongs to, or "Other".
func (m *State) codexProjectName(name string) string {
	for _, p := range slices.Concat(m.agents.CodexPanes, m.agents.OpenCodePanes, m.agents.BasicPanes) {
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
	switch {
	case row.State != string(CodexNeedsYou):
	case row.Asks != "":
		d.Reason = row.Asks + "; press Enter to show it beside Arbor and answer"
	default:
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
const codexPromptBlocked = "Codex is showing a prompt; show it with Enter to answer it, then paste the identity prompt yourself"

func takeCodexPrompt(opts *tmuxdesk.StartOptions) (text string, cut bool, problem string) {
	arg := programs.ByProgram(opts.Program).FirstPrompt == programs.PromptArg
	if opts.Program != tmuxdesk.ProgramCodex && !arg || opts.PromptFile == "" {
		return "", false, ""
	}
	path := opts.PromptFile
	opts.PromptFile = ""
	text, cut, err := readPromptFor(opts.Program, path)
	if err != nil {
		return "", false, "Could not read the prompt file " + common.CleanLine(path, 40) + ": " + common.CleanLine(err.Error(), 80)
	}
	if arg {
		opts.Args = []string{text}
		return "", cut, ""
	}
	return text, cut, ""
}

// ReadPromptText reads the start of a prompt file as a single cleaned line of
// text, ready for tmuxdesk.SendText. cut is true when the file or the text was
// longer than what is kept. A read error is returned as an error.
func ReadPromptText(path string) (text string, cut bool, err error) {
	return readPromptWith(path, tmuxdesk.CleanSendTextCut)
}

func readPromptFor(program, path string) (string, bool, error) {
	if programs.ByProgram(program).FirstPrompt == programs.PromptTyped {
		return readPromptWith(path, cleanTyped)
	}
	if programs.ByProgram(program).Launch().PromptLines {
		return readPromptWith(path, tmuxdesk.CleanPromptLinesCut)
	}
	return ReadPromptText(path)
}

// cleanTyped cleans a text that is typed in as a first message and keeps all
// of it: cut says that one typing carries only its start.
func cleanTyped(text string) (whole string, cut bool) {
	whole = tmuxdesk.CleanSendTextWhole(text)
	return whole, len(whole) > tmuxdesk.MaxSendBytes
}

func readPromptWith(path string, clean func(string) (string, bool)) (text string, cut bool, err error) {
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
	text, textCut := clean(string(data))
	if text == "" {
		return "", false, errors.New("the file has no text")
	}
	return text, cut || textCut, nil
}

// PromptSentMsg is the answer to typing a Codex agent's first message.
type PromptSentMsg struct {
	Own      bool
	Name     string // the tmux session
	Cut      bool   // the prompt was cut to fit
	LinesCut string
	Err      error
	Task     bool
	Lines    bool
	PickNote string
}

// sendFirstMessageCmd types the role prompt into a new Codex agent. It waits
// for Codex's input line first (SendFirstMessage), so it runs as a command,
// off the Update loop.
func (m *State) sendFirstMessageCmd(session, text string, cut bool, linesCut string, task, lines bool, first *FirstMessage) tea.Cmd {
	desk, ctx := m.desk, m.agents.Ctx
	return func() tea.Msg {
		callCtx, cancel := context.WithTimeout(ctx, CodexComposerWait+desk.SettleDelay+callTimeout)
		defer cancel()
		err := m.firstEnded(ctx, first, text, desk.SendFirstMessage(first.Before(callCtx), session, text, CodexComposerWait))
		return PromptSentMsg{Name: session, Cut: cut, LinesCut: linesCut, Err: err, Task: task, Lines: lines}
	}
}

// HandlePromptSent says how typing the role prompt went. The log gets nothing
// (the prompt is never logged).
func (m *State) HandlePromptSent(msg PromptSentMsg) tea.Cmd {
	delete(m.agents.typingFirst, msg.Name)
	defer func() {
		m.addToNotice(msg.PickNote)
		m.checkHelpers(msg.Name)
	}()
	name := common.CleanLine(msg.Name, noticeNameRunes)
	what := "the identity prompt"
	if msg.Task {
		what = "its task"
	}
	if msg.Lines {
		what = "its project lines"
	}
	if msg.Own {
		what = "its first message"
	}
	switch {
	case msg.Err == nil && msg.Own:
		m.host.SetNotice("Sent " + name + " its first message")
	case msg.Err == nil && msg.Lines && msg.LinesCut != "":
		m.host.SetNotice("Sent " + name + " its first message, but " + cutWords(msg.LinesCut) + " did not fit")
	case msg.Err == nil:
		m.host.SetNotice("Sent " + what + " to " + name + " as its first message")
		switch {
		case msg.Cut && msg.LinesCut != "":
			m.host.SetNotice(m.host.Notice() + fmt.Sprintf(" (cut at %d characters), without its %s", tmuxdesk.MaxSendBytes, msg.LinesCut))
		case msg.Cut:
			m.host.SetNotice(m.host.Notice() + fmt.Sprintf(" (cut at %d characters)", tmuxdesk.MaxSendBytes))
		case msg.LinesCut != "":
			m.host.SetNotice(m.host.Notice() + ", but " + cutWords(msg.LinesCut) + " did not fit")
		}
	case FirstHeld(msg.Err):
		m.host.SetNotice(name + " can't take " + what + " yet: " + common.CleanLine(msg.Err.Error(), 200))
	case FirstMayBeIn(msg.Err):
		m.host.SetNotice(name + " started, but " + MayBeInSays(what, msg.Err))
	case errors.Is(msg.Err, tmuxdesk.ErrComposerNotShown):
		m.host.SetNotice(strings.Replace(codexPromptBlocked, "the identity prompt", what, 1))
	default:
		m.host.SetNotice("Could not send " + what + " to " + name + ": " + common.ClaudeErrorText(msg.Err))
	}
	return nil
}

// ---- who needs you ----
