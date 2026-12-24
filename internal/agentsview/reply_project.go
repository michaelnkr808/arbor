package agentsview

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type projectReply struct {
	id, name string
	count    int
	out      func(Row) string
	gen      int
	scanning bool
	text     string
	ask      *projectAsk
	run      *projectRun
	keptFor  string
	kept     string
	mixed    bool
	others   []string
	agents   []projectAgent
	keptBy   map[string]*keptReply
}

type projectAgent struct {
	name, program string
}

type projectPick struct {
	key  string
	t    answerTarget
	name string
	hold bool
	conv string
}

type projectSkip struct {
	name, why string
	who       answerTarget
}

func skipPick(p projectPick, why string) projectSkip {
	return projectSkip{name: p.name, why: why, who: p.t}
}

type projectAsk struct {
	id, name, text string
	picks          []projectPick
	skips          []projectSkip
}

type projectRun struct {
	id, name, text string
	queue          []projectPick
	total          int
	sent, held     []string
	skips          []projectSkip
}

type projectRead struct {
	reason tmuxdesk.NotReady
	why    string
	err    error
}

type ProjectReplyScanMsg struct {
	gen   int
	picks []projectPick
	skips []projectSkip
	reads []projectRead
}

type ProjectReplyStepMsg struct {
	run   *projectRun
	pick  projectPick
	inner tea.Msg
	read  *projectRead
	why   string
}

func (m *State) ProjectReplyOpen() bool {
	box := &m.agents.Answer.Reply
	return box.Open && box.Project != ""
}

func (m *State) ProjectAskOn() bool { return m.agents.Answer.Project.ask != nil }

func (m *State) ProjectReplyBusy() bool {
	pr := &m.agents.Answer.Project
	return pr.scanning || pr.ask != nil || pr.run != nil
}

func (m *State) ProjectAskProject() string {
	if ask := m.agents.Answer.Project.ask; ask != nil {
		return ask.id
	}
	return ""
}

func (m *State) BeginProjectReply(id, name string, out func(Row) string) {
	a := &m.agents.Answer
	pr := &a.Project
	switch {
	case pr.run != nil:
		m.host.SetNotice("Still sending the message to " + pr.run.name + "; r on a heading again once it is done")
		return
	case pr.scanning || pr.ask != nil:
		m.host.SetNotice("A message to " + pr.name + " is waiting for its answer")
		return
	case a.Reply.Open || a.Reply.Probing || a.Mode.On:
		m.host.SetNotice("Another reply is open; finish it first")
		return
	}
	pr.out = out
	picks, skips := m.projectPlan(id)
	if len(picks) == 0 {
		m.host.SetNotice(projectNobody(name, skips))
		return
	}
	pr.id, pr.name, pr.count = id, name, len(picks)
	limit := 0
	for _, p := range picks {
		l := replyLimit(p.t.Program, true)
		if limit == 0 || l < limit {
			limit = l
		}
	}
	program, others, mixed := projectKinds(picks)
	pr.others, pr.mixed, pr.agents = others, mixed, nil
	for _, p := range picks {
		pr.agents = append(pr.agents, projectAgent{name: p.name, program: p.t.Program})
	}
	a.Reply = replyBox{Open: true, Limit: max(1, limit), Project: id, Who: answerTarget{Program: program, Shown: name}}
	a.Reply.Input.ready()
	if pr.keptFor == id && pr.kept != "" {
		a.Reply.Input.SetValue(pr.kept)
		pr.keptFor, pr.kept = "", ""
		m.host.SetNotice("Your message is back in the box")
	}
}

func projectKinds(picks []projectPick) (program string, others []string, mixed bool) {
	program, lines := tmuxdesk.ProgramCodex, false
	for _, p := range picks {
		k := programs.ByProgram(p.t.Program)
		switch {
		case k.IsClaudeCode():
			program, lines = tmuxdesk.ProgramClaude, true
		case keepsLines(p.t.Program):
			if !lines {
				program = p.t.Program
			}
			lines = true
		case !slices.Contains(others, k.Name):
			others = append(others, k.Name)
		}
	}
	return program, others, lines && len(others) > 0
}

func (pr *projectReply) tooLongFor(text string) (first projectAgent, more int, ok bool) {
	for _, a := range pr.agents {
		if tmuxdesk.TooLong(a.program, text) == nil {
			continue
		}
		if !ok {
			first, ok = a, true
			continue
		}
		more++
		if tmuxdesk.MessageLimit(a.program) < tmuxdesk.MessageLimit(first.program) {
			first = a
		}
	}
	return first, more, ok
}

// tooLongWords are, for a text too long for one of the agents, who that is
// ("cx and 1 more"), the sizes, and the one agent to open; who is "" when
// every agent takes it whole.
func (pr *projectReply) tooLongWords(text string) (who, sizes, open string) {
	a, more, ok := pr.tooLongFor(text)
	if !ok {
		return "", "", ""
	}
	open = common.CleanLine(a.name, 40)
	who = open
	if more > 0 {
		who += " and " + strconv.Itoa(more) + " more"
	}
	return who, tmuxdesk.TooLong(a.program, text).Sizes(), open
}

func (pr *projectReply) namesOthers(fallback string) string {
	if len(pr.others) == 0 {
		return programs.ByProgram(fallback).Name
	}
	if len(pr.others) == 1 {
		return pr.others[0]
	}
	last := len(pr.others) - 1
	return strings.Join(pr.others[:last], ", ") + " and " + pr.others[last]
}

func projectNobody(name string, skips []projectSkip) string {
	s := "No agent of " + name + " can take a message now, so r opened nothing"
	if len(skips) == 0 {
		return s
	}
	return s + "; left out: " + projectGroups(skips, -1, 200)
}

func (m *State) projectPlan(id string) (picks []projectPick, skips []projectSkip) {
	seen, listed := map[string]bool{}, map[string]bool{}
	for _, r := range m.agentRowsWith(false) {
		if r.TmuxName != "" {
			listed[r.TmuxName] = true
		}
		if n := m.rowAgent(r).name; n != "" {
			listed[n] = true
		}
		if r.Head || r.Header || r.ProjectID != id || r.Worker || r.FinishedGroup || r.WorkersGroup ||
			r.Worktree != "" && r.TmuxName == "" && r.Session == nil {
			continue
		}
		name := common.CleanLine(firstText(r.Name, r.TmuxName), common.MaxTitleRunes)
		why, p := m.projectRowWhy(r)
		if why != "" {
			skips = append(skips, projectSkip{name: name, why: why})
			continue
		}
		if seen[p.t.Pane.PaneID] {
			continue
		}
		seen[p.t.Pane.PaneID] = true
		p.name = name
		picks = append(picks, p)
	}
	return picks, append(skips, m.projectEndedUnlisted(id, listed)...)
}

func (m *State) projectEndedUnlisted(id string, listed map[string]bool) []projectSkip {
	mapped := m.codexNames()
	for _, n := range m.agents.TmuxNames {
		mapped[n] = true
	}
	var out []projectSkip
	for _, n := range m.agents.startedNames() {
		st := m.agents.Started[n]
		if st.ProjectID != id || mapped[n] || listed[n] || !st.ShellOnly && !st.Ended {
			continue
		}
		out = append(out, projectSkip{name: common.CleanLine(n, common.MaxTitleRunes), why: "ended"})
	}
	return out
}

func (m *State) projectRowWhy(r Row) (string, projectPick) {
	switch {
	case r.Remote != nil:
		return "on another computer", projectPick{}
	case IsEndedRow(r):
		return "ended", projectPick{}
	case r.NodeID != "" && r.State == "paused":
		return "paused", projectPick{}
	case r.NodeID != "":
		return "not running", projectPick{}
	case r.State == "starting":
		return "still starting", projectPick{}
	}
	if out := m.agents.Answer.Project.out; out != nil {
		if why := out(r); why != "" {
			return lowerFirst(why), projectPick{}
		}
	}
	t, why := m.answerTargetFor(r)
	switch {
	case why != "":
		return lowerFirst(why), projectPick{}
	case m.shownBeside(t.Pane.PaneID):
		return "open beside Arbor", projectPick{}
	}
	if _, _, ok := m.heldFor(r.ProjectID, t.Name); ok {
		return "it has a held message", projectPick{}
	}
	p := projectPick{key: r.Key, t: t}
	if r.Session != nil {
		p.conv = r.Session.SessionID
	}
	return "", p
}

func (m *State) closeProjectBox() {
	m.closeReply()
	m.agents.Answer.Reply.Project = ""
}

func (m *State) keepProjectText(id, text string) {
	pr := &m.agents.Answer.Project
	pr.keptFor, pr.kept = id, text
}

func (m *State) ProjectReplyKey(msg tea.KeyMsg) tea.Cmd {
	box := &m.agents.Answer.Reply
	pr := &m.agents.Answer.Project
	switch msg.String() {
	case "esc":
		typed := strings.TrimSpace(box.Input.Value()) != ""
		m.closeProjectBox()
		if typed {
			m.host.SetNotice("Nothing sent")
		}
		return nil
	case "enter":
		text := strings.TrimSpace(box.Input.Value())
		if text == "" {
			m.closeProjectBox()
			m.host.SetNotice("Nothing sent: the box was empty")
			return nil
		}
		if why := tmuxdesk.ReplyPrefixProblem(text); why != "" {
			m.host.SetNotice("The reply " + why)
			return nil
		}
		if who, sizes, open := pr.tooLongWords(text); who != "" {
			m.host.SetNotice("Not sent to any of them: too long for " + who + " (" + sizes + "); shorten it, or open " + open + " and paste it there")
			return nil
		}
		id := box.Project
		m.closeProjectBox()
		pr.id = id
		return m.scanProject(text)
	}
	if msg.Type == tea.KeyRunes {
		msg.Runes = cleanBoxInput(msg.Runes)
		if len(msg.Runes) == 0 {
			return nil
		}
	}
	return m.updateReplyArea(msg)
}

func (m *State) UpdateProjectReplyInput(msg tea.Msg) tea.Cmd {
	if !m.ProjectReplyOpen() {
		return nil
	}
	if ui.IsShiftEnter(msg) {
		return m.ProjectReplyKey(tea.KeyMsg{Type: tea.KeyCtrlJ})
	}
	return m.updateReplyArea(msg)
}

func (m *State) ProjectReplyLines(width int) []string {
	box := &m.agents.Answer.Reply
	pr := &m.agents.Answer.Project
	if !m.ProjectReplyOpen() {
		return nil
	}
	box.Width = max(1, width)
	const keys = " (Enter asks first, Esc cancels):"
	head := "Message to " + common.Plural(pr.count, "agent") + " of "
	room := max(8, min(40, box.Width-utf8.RuneCountInString(head+keys)-1))
	more := "Ctrl+J or Alt+Enter: new line"
	switch {
	case !keepsLines(box.Who.Program):
		verb := " gets one line"
		if len(pr.others) > 1 {
			verb = " get one line"
		}
		more = pr.namesOthers(box.Who.Program) + verb + " (breaks become spaces)"
	case pr.mixed:
		more += " (" + pr.namesOthers(tmuxdesk.ProgramCodex) + " agents get one line)"
	}
	title := head + common.CleanLine(pr.name, room) + keys
	lines := []string{title, more}
	if utf8.RuneCountInString(title) > box.Width {
		lines = []string{head + common.CleanLine(pr.name, max(8, box.Width-utf8.RuneCountInString(head)-2)) + ":", "Enter asks first, Esc cancels", more}
	}
	in := box.Input.ready()
	li := in.LineInfo()
	rows, top, total := ui.RenderReplyBox(ui.ReplyBox{Text: in.Value(), Row: in.Line(), Col: li.StartColumn + li.ColumnOffset, Top: box.Top}, box.Width)
	box.Top = top
	if top > 0 {
		lines = append(lines, "  ↑ "+moreLines(top)+" above")
	}
	lines = append(lines, rows...)
	if below := total - top - len(rows); below > 0 {
		lines = append(lines, "  ↓ "+moreLines(below)+" below")
	}
	if who, sizes, open := pr.tooLongWords(in.Value()); who != "" {
		said := "Too long for " + who + ", so Enter sends nothing: " + sizes + ". Shorten it, or open " + open + " and paste it there."
		return append(lines, strings.Split(ansi.Wordwrap(said, box.Width, ""), "\n")...)
	}
	n := 0
	for _, a := range pr.agents {
		if tmuxdesk.MessageLimit(a.program) == box.Limit {
			n = max(n, tmuxdesk.MessageSize(a.program, in.Value()))
		}
	}
	if box.Limit > 0 && n*5 >= box.Limit*4 {
		lines = append(lines, groupDigits(n)+" of "+groupDigits(box.Limit)+" characters")
	}
	return lines
}

func (m *State) scanProject(text string) tea.Cmd {
	pr := &m.agents.Answer.Project
	picks, skips := m.projectPlan(pr.id)
	if len(picks) == 0 {
		m.keepProjectText(pr.id, text)
		m.host.SetNotice("Nothing sent: " + lowerFirst(projectNobodyNow(pr.name, skips)) + ". r on " + pr.name + " brings your message back")
		return nil
	}
	pr.gen++
	pr.scanning, pr.text = true, text
	gen, desk, ctx := pr.gen, m.desk, m.agents.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	m.host.SetNotice("Looking at the screens of " + common.Plural(len(picks), "agent") + " of " + pr.name + "...")
	return func() tea.Msg {
		reads := make([]projectRead, len(picks))
		for i, p := range picks {
			screen, err := desk.CapturePaneByID(ctx, p.t.Pane.PaneID, previewLines)
			if err != nil {
				reads[i].err = err
				continue
			}
			reads[i].reason, reads[i].why = tmuxdesk.ReplyReadiness(screen, p.t.Program)
		}
		return ProjectReplyScanMsg{gen: gen, picks: picks, skips: skips, reads: reads}
	}
}

func projectNobodyNow(name string, skips []projectSkip) string {
	s := "No agent of " + name + " can take it now"
	if len(skips) == 0 {
		return s
	}
	return s + " (" + projectGroups(skips, -1, 200) + ")"
}

func (m *State) HandleProjectReply(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case ProjectReplyScanMsg:
		return m.handleProjectScan(msg)
	case ProjectReplyStepMsg:
		return m.handleProjectStep(msg)
	}
	return nil
}

func (m *State) handleProjectScan(msg ProjectReplyScanMsg) tea.Cmd {
	pr := &m.agents.Answer.Project
	if msg.gen != pr.gen || !pr.scanning {
		return nil
	}
	pr.scanning = false
	ask := &projectAsk{id: pr.id, name: pr.name, text: pr.text, skips: append([]projectSkip{}, msg.skips...)}
	for i, p := range msg.picks {
		r := msg.reads[i]
		switch {
		case r.err != nil:
			ask.skips = append(ask.skips, skipPick(p, "Arbor couldn't read its screen"))
		case r.reason == tmuxdesk.Ready:
			ask.picks = append(ask.picks, p)
		case r.reason == tmuxdesk.NotReadyWorking:
			p.hold = true
			ask.picks = append(ask.picks, p)
		case r.reason == tmuxdesk.NotReadyAsking || r.reason == tmuxdesk.NotReadyMenu:
			ask.skips = append(ask.skips, skipPick(p, "asking a question"))
		default:
			ask.skips = append(ask.skips, skipPick(p, lowerFirst(r.why)))
		}
	}
	a := &m.agents.Answer
	switch {
	case len(ask.picks) == 0:
		m.keepProjectText(ask.id, ask.text)
		m.host.SetNotice("Nothing sent: " + lowerFirst(projectNobodyNow(ask.name, ask.skips)) + ". r on " + ask.name + " brings your message back")
	case !m.rowsViewActive() || a.Reply.Open || a.Reply.Probing || a.Mode.On || m.PromptOpen() || m.AnswerAllOn():
		m.keepProjectText(ask.id, ask.text)
		m.host.SetNotice("Nothing sent: something else opened meanwhile. r on " + ask.name + " brings your message back")
	default:
		pr.ask = ask
		m.host.SetNotice("")
	}
	return nil
}

func (m *State) ProjectAskQuestion(width int) string {
	ask := m.agents.Answer.Project.ask
	if ask == nil {
		return ""
	}
	fits := func(s string) bool { return width <= 0 || ansi.StringWidth(s) <= width }
	try := func(o askLine) (string, bool) {
		s := ask.line(o)
		return s, fits(s)
	}
	named := func(o askLine) (string, bool) {
		for left := o.k; left > 0; left-- {
			for _, cut := range []int{200, 40, 24} {
				o.left, o.cut = left, cut
				if s, ok := try(o); ok {
					return s, true
				}
			}
		}
		return "", false
	}
	for k := 6; k > 0; k-- {
		for _, pcut := range []int{200, 24, 12} {
			for _, heldNames := range []bool{true, false} {
				if s, ok := named(askLine{k: k, pcut: pcut, heldNames: heldNames}); ok {
					return s
				}
			}
		}
		if s, ok := named(askLine{k: k, compact: true}); ok {
			return s
		}
		for _, pcut := range []int{200, 24, 12} {
			for _, left := range []int{0, -2} {
				if s, ok := try(askLine{k: k, pcut: pcut, left: left, cut: 24}); ok {
					return s
				}
			}
		}
		if s, ok := try(askLine{k: k, compact: true, left: -2}); ok {
			return s
		}
	}
	if s, ok := try(askLine{compact: true, left: -2}); ok {
		return s
	}
	return ask.line(askLine{compact: true, left: -2, noHeld: true})
}

type askLine struct {
	k, left, cut, pcut         int
	heldNames, compact, noHeld bool
}

func (a *projectAsk) line(o askLine) string {
	var names, held []string
	for _, p := range a.picks {
		names = append(names, p.name)
		if p.hold {
			held = append(held, p.name)
		}
	}
	if o.compact {
		s := "Send to " + common.Plural(len(a.picks), "agent")
		if o.k > 0 {
			s = "Send to " + projectNameList(names, o.k)
		}
		if len(held) > 0 && !o.noHeld {
			s += " (" + strconv.Itoa(len(held)) + " held until at rest)"
		}
		s += "?"
		switch {
		case len(a.skips) > 0 && o.left == -2:
			s += " " + strconv.Itoa(len(a.skips)) + " left out."
		case len(a.skips) > 0:
			s += " Left out: " + projectGroups(a.skips, o.left, o.cut) + "."
		}
		return s + " y/n"
	}
	s := "Send to " + strconv.Itoa(len(a.picks)) + " of " + common.Plural(len(a.picks)+len(a.skips), "agent") + " of " + common.CleanLine(a.name, o.pcut)
	if o.k > 0 {
		s += ": " + projectNameList(names, o.k)
	}
	switch {
	case len(held) > 0 && o.k > 0 && o.heldNames:
		s += " (" + projectNameList(held, o.k) + " working: held until at rest)"
	case len(held) > 0:
		s += " (" + strconv.Itoa(len(held)) + " held until at rest)"
	}
	s += "?"
	switch {
	case len(a.skips) > 0 && o.left == -2:
		s += " Left out: " + common.Plural(len(a.skips), "agent") + "."
	case len(a.skips) > 0:
		s += " Left out: " + projectGroups(a.skips, o.left, o.cut) + "."
	}
	return s + " y/n"
}

func plainWhy(why string) string {
	why = strings.NewReplacer(" (", ", ", "(", "", ")", "").Replace(why)
	return strings.TrimRight(strings.TrimSpace(why), ".;:,")
}

func projectNameList(names []string, k int) string {
	if k < 0 || len(names) <= k {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:k], ", ") + " and " + strconv.Itoa(len(names)-k) + " more"
}

func projectGroups(skips []projectSkip, k, cut int) string {
	var order []string
	by := map[string][]string{}
	for _, s := range skips {
		if _, ok := by[s.why]; !ok {
			order = append(order, s.why)
		}
		by[s.why] = append(by[s.why], s.name)
	}
	parts := make([]string, 0, len(order))
	for _, why := range order {
		who := common.Plural(len(by[why]), "agent")
		if k != 0 {
			who = projectNameList(by[why], k)
		}
		parts = append(parts, who+" ("+common.CleanLine(plainWhy(why), cut)+")")
	}
	return strings.Join(parts, ", ")
}

func (m *State) ProjectAskKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	pr := &m.agents.Answer.Project
	ask := pr.ask
	if ask == nil {
		return nil, false
	}
	if msg.Paste {
		m.host.SetNotice("A paste does not answer a question: press y or n yourself")
		return nil, true
	}
	switch msg.String() {
	case "y":
		if m.agents.Answer.Busy {
			m.host.SetNotice("Still sending the last message; press y again in a moment")
			return nil, true
		}
		pr.ask = nil
		return m.startProjectRun(ask), true
	case "n", "esc":
		pr.ask = nil
		m.keepProjectText(ask.id, ask.text)
		m.host.SetNotice("Nothing sent; r on " + ask.name + " brings your message back")
		return nil, true
	}
	m.host.SetNotice("y sends the message, n or Esc cancels")
	return nil, true
}

func (m *State) startProjectRun(ask *projectAsk) tea.Cmd {
	run := &projectRun{id: ask.id, name: ask.name, text: ask.text, queue: ask.picks,
		total: len(ask.picks) + len(ask.skips), skips: append([]projectSkip{}, ask.skips...)}
	m.agents.Answer.Project.run = run
	m.host.SetNotice("Sending to " + common.Plural(len(ask.picks), "agent") + " of " + ask.name + ", one after another...")
	return m.projectStep(run)
}

func (m *State) projectRecheck(id string, p projectPick) (answerTarget, string) {
	for _, r := range m.agentRowsWith(false) {
		if r.Key != p.key || r.Head {
			continue
		}
		if r.ProjectID != id {
			return answerTarget{}, "it is under another heading now"
		}
		why, now := m.projectRowWhy(r)
		if why != "" {
			return answerTarget{}, why
		}
		if !now.t.Pane.SameAgent(p.t.Pane) {
			return answerTarget{}, "it is in another pane now"
		}
		if p.t.Pane.Start != "" {
			now.t.Pane.Start = p.t.Pane.Start
		}
		return now.t, ""
	}
	return answerTarget{}, "it is gone"
}

func (m *State) projectStep(run *projectRun) tea.Cmd {
	pr := &m.agents.Answer.Project
	for pr.run == run && len(run.queue) > 0 {
		p := run.queue[0]
		run.queue = run.queue[1:]
		t, why := m.projectRecheck(run.id, p)
		if why != "" {
			run.skips = append(run.skips, skipPick(p, why))
			continue
		}
		if p.hold {
			if cmd := m.projectHold(run, p, t); cmd != nil {
				return cmd
			}
			continue
		}
		return m.projectRead(run, p)
	}
	if pr.run == run {
		return m.finishProjectRun(run)
	}
	return nil
}

func (m *State) projectRead(run *projectRun, p projectPick) tea.Cmd {
	desk, ctx := m.desk, m.agents.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return func() tea.Msg {
		var r projectRead
		screen, err := desk.CapturePaneByID(ctx, p.t.Pane.PaneID, previewLines)
		if err != nil {
			r.err = err
		} else {
			r.reason, r.why = tmuxdesk.ReplyReadiness(screen, p.t.Program)
		}
		return ProjectReplyStepMsg{run: run, pick: p, read: &r}
	}
}

func (m *State) projectHold(run *projectRun, p projectPick, t answerTarget) tea.Cmd {
	e := workspace.HeldMessage{
		ID: workspace.NewHeldID(), State: workspace.HeldWaiting,
		Project: run.id, Agent: t.Name, Shown: t.Shown, Program: t.Program,
		Pane: t.Pane.PaneID, PID: t.Pane.PID, Conversation: p.conv,
		Text: run.text, At: m.now().UTC(),
	}
	cmd := m.saveHeld(e, false, "", t)
	if cmd == nil {
		run.skips = append(run.skips, skipPick(p, firstText(m.host.Notice(), "nothing was held")))
		return nil
	}
	return func() tea.Msg { return ProjectReplyStepMsg{run: run, pick: p, inner: cmd()} }
}

func (m *State) projectSend(run *projectRun, p projectPick, read projectRead) tea.Cmd {
	t, why := m.projectRecheck(run.id, p)
	switch {
	case why != "":
		run.skips = append(run.skips, skipPick(p, why))
		return nil
	case read.err != nil:
		run.skips = append(run.skips, skipPick(p, "Arbor couldn't read its screen"))
		return nil
	case read.reason == tmuxdesk.NotReadyWorking:
		p.hold = true
		return m.projectHold(run, p, t)
	case read.reason == tmuxdesk.NotReadyAsking || read.reason == tmuxdesk.NotReadyMenu:
		run.skips = append(run.skips, skipPick(p, projectAskingNow))
		return nil
	case read.reason != tmuxdesk.Ready:
		run.skips = append(run.skips, skipPick(p, lowerFirst(firstText(read.why, "it can't take a message now"))))
		return nil
	case m.agents.Answer.Busy:
		run.skips = append(run.skips, skipPick(p, "Arbor was sending another message"))
		return nil
	}
	key := p.key
	cmd := m.sendResolved(t, func() (answerTarget, string) { return m.projectRecheck(run.id, projectPick{key: key, t: t}) }, run.text, true)
	if cmd == nil {
		run.skips = append(run.skips, skipPick(p, firstText(m.host.Notice(), "nothing was sent")))
		return nil
	}
	desk, ctx := m.desk, m.agents.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return func() tea.Msg {
		inner := cmd()
		step := ProjectReplyStepMsg{run: run, pick: p, inner: inner}
		done, ok := inner.(ReplyDoneMsg)
		if !ok || !errors.Is(done.Err, tmuxdesk.ErrScreenChanged) || errors.Is(done.Err, tmuxdesk.ErrLeftInBox) {
			return step
		}
		if screen, err := desk.CapturePaneByID(ctx, p.t.Pane.PaneID, previewLines); err == nil {
			reason, _ := tmuxdesk.ReplyReadiness(screen, p.t.Program)
			if reason == tmuxdesk.NotReadyAsking || reason == tmuxdesk.NotReadyMenu {
				step.why = projectAskingNow
			} else if reason == tmuxdesk.NotReadyWorking {
				step.why = "it started working"
			}
		}
		return step
	}
}

const projectAskingNow = "it is asking a question now"

func projectTyped(err error) bool {
	return errors.Is(err, tmuxdesk.ErrLeftInBox) || errors.Is(err, tmuxdesk.ErrTypedAtShell) ||
		errors.Is(err, tmuxdesk.ErrEndedWhilePasting) || errors.Is(err, tmuxdesk.ErrPasteUnknown) || errors.Is(err, tmuxdesk.ErrPasteTried)
}

func (m *State) handleProjectStep(msg ProjectReplyStepMsg) tea.Cmd {
	run := msg.run
	if msg.read != nil {
		if m.agents.Answer.Project.run != run {
			return nil
		}
		if cmd := m.projectSend(run, msg.pick, *msg.read); cmd != nil {
			return cmd
		}
		return m.projectStep(run)
	}
	var cmd tea.Cmd
	switch in := msg.inner.(type) {
	case ReplyDoneMsg:
		cmd = m.handleAnswerMsg(in)
		switch {
		case in.Err == nil:
			run.sent = append(run.sent, msg.pick.name)
		case projectTyped(in.Err):
			run.skips = append(run.skips, projectSkip{name: msg.pick.name, why: firstText(m.host.Notice(), "nothing was sent")})
		default:
			why := firstText(msg.why, m.host.Notice(), "nothing was sent")
			run.skips = append(run.skips, skipPick(msg.pick, why))
			if msg.why != "" {
				m.host.SetNotice("Not sent to " + msg.pick.name + ": " + msg.why)
			}
		}
	case heldMsg:
		cmd = m.handleHeld(in)
		if in.err == nil && !in.clash && !in.gone {
			run.held = append(run.held, msg.pick.name)
		} else {
			run.skips = append(run.skips, skipPick(msg.pick, firstText(m.host.Notice(), "nothing was held")))
		}
	default:
		run.skips = append(run.skips, skipPick(msg.pick, "nothing was sent"))
	}
	if m.agents.Answer.Project.run != run {
		return cmd
	}
	return tea.Batch(cmd, m.projectStep(run))
}

func (m *State) finishProjectRun(run *projectRun) tea.Cmd {
	pr := &m.agents.Answer.Project
	pr.run = nil
	var kept []string
	for _, k := range run.skips {
		if k.who.Name == "" {
			continue
		}
		if pr.keptBy == nil {
			pr.keptBy = map[string]*keptReply{}
		}
		pr.keptBy[k.who.Name] = &keptReply{Who: k.who, Text: run.text}
		kept = append(kept, k.name)
	}
	line := projectDoneLine(run)
	switch {
	case len(kept) == 1:
		line += "; r on " + kept[0] + " brings your message back"
	case len(kept) > 1:
		line += "; r on any of them brings your message back"
	}
	m.host.SetNotice(line)
	if len(run.skips) > 0 {
		if err := m.host.LogEventIn(run.id, line); err != nil {
			m.host.SetNotice(line + " · Could not write the log: " + common.CleanLine(err.Error(), 80))
		}
	}
	return nil
}

func projectDoneLine(run *projectRun) string {
	s := "Sent to " + strconv.Itoa(len(run.sent)) + " of " + common.Plural(run.total, "agent") + " of " + run.name
	if len(run.sent) > 0 {
		s += " (" + strings.Join(run.sent, ", ") + ")"
	}
	if len(run.held) > 0 {
		s += "; held until at rest: " + strings.Join(run.held, ", ")
	}
	if len(run.skips) > 0 {
		var parts []string
		for _, k := range run.skips {
			parts = append(parts, k.name+" ("+common.CleanLine(plainWhy(k.why), 200)+")")
		}
		s += "; not sent: " + strings.Join(parts, ", ")
	}
	return s
}

func (m *State) ProjectKeptToReply() {
	pr := &m.agents.Answer.Project
	row, ok := m.CursorRow()
	if !ok || len(pr.keptBy) == 0 {
		return
	}
	t, why := m.answerTargetFor(row)
	k := pr.keptBy[t.Name]
	if why != "" || k == nil {
		return
	}
	if _, _, held := m.heldFor(row.ProjectID, t.Name); held {
		return
	}
	a := &m.agents.Answer
	if old := a.Kept; old != nil {
		if old.Who.Name == t.Name || old.LeadID != "" || old.Prefix != "" || pr.keptBy[old.Who.Name] != nil {
			return
		}
		pr.keptBy[old.Who.Name] = old
	}
	a.Kept = k
	delete(pr.keptBy, t.Name)
}
