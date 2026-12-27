package agentsview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/flagwords"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The project lead and the shared brief (see workspace/brief.go for the idea).
// This file is the view's part: marking the lead's row, setting and clearing
// the lead from the row under the cursor, and adding the brief lines to the
// prompt of every Claude agent Arbor starts, resumes or restores.

// leadAgentName is the name a row is the lead under: the tmux session it was
// started in when there is one (that name survives a restart), else its name.
func leadAgentName(r Row) string {
	if r.TmuxName != "" {
		return r.TmuxName
	}
	return r.Name
}

// LeadOf is the name of a project's lead, "" when it has none.
func (m *State) LeadOf(projectID string) string {
	return m.agents.Projects[projectID].Lead
}

// IsLead reports whether the row is the lead of the project it is listed in.
func (m *State) IsLead(r Row) bool {
	lead := m.LeadOf(r.ProjectID)
	if lead == "" || r.Head || r.Header || r.WorkersGroup || r.FinishedGroup || r.Worker || r.Key == "" {
		return false
	}
	return workspace.SameAgentName(lead, leadAgentName(r)) || workspace.SameAgentName(lead, r.Name)
}

// IsSpecialist reports whether the row is one of the specialists of the
// project it is listed in (only while the project has a lead). A worker is
// never one.
func (m *State) IsSpecialist(r Row) bool {
	if r.Head || r.Header || r.WorkersGroup || r.FinishedGroup || r.Worker || r.Key == "" || r.Remote != nil {
		return false
	}
	p := m.agents.Projects[r.ProjectID]
	if p.Lead == "" || m.IsLead(r) {
		return false
	}
	return p.IsSpecialist(leadAgentName(r)) || p.IsSpecialist(r.Name)
}

// leadRow is the agent row a lead can be set from, or the reason it can't be.
func (m *State) leadRow() (Row, string) {
	r, ok := m.CursorRow()
	switch {
	case !ok || r.Head || r.Header || r.WorkersGroup || r.FinishedGroup || r.Key == "":
		return Row{}, "Put the cursor on an agent first"
	case r.ProjectID == "" || r.ProjectID == RecentKey || r.ProjectID == workspace.PersonalID:
		return Row{}, "Only an agent in a project can be its lead"
	case !programs.ByRuntime(firstText(r.RecordRuntime, r.Runtime)).Known() && !m.IsLead(r):
		return Row{}, programs.ByRuntime(firstText(r.RecordRuntime, r.Runtime)).Rule(programs.Lead).Reason
	}
	return r, ""
}

// SetProjectLead makes the agent under the cursor the lead of its project and
// creates the project's brief if it has none; on the agent that already leads
// it takes the lead off instead. The result is the notice. A
// project has one lead: when it has another already, nothing changes yet and
// the question "make this one the lead and the old one a specialist?" opens
// (answerLeadSwap); the result is then "".
func (m *State) SetProjectLead() string {
	r, why := m.leadRow()
	if why != "" {
		return why
	}
	if k := programs.ByRuntime(firstText(r.RecordRuntime, r.Runtime)); !m.IsLead(r) && !k.Allows(programs.Lead) {
		return "It can't lead: " + k.Rule(programs.Lead).Reason
	}
	name := leadAgentName(r)
	project := common.CleanLine(m.projectNameOf(r.ProjectID), 30)
	if old := m.LeadOf(r.ProjectID); old != "" {
		if m.IsLead(r) { // :lead on the lead asks to take the lead off
			m.agents.Prompt.swap = &leadSwap{ProjectID: r.ProjectID, Name: name, Old: old, Clear: true, Row: r}
			m.openQuestion(StageLeadSwap, "Take the lead off "+common.CleanLine(name, 30)+"? Its specialists stop counting until a lead is set. y yes, n or Esc cancels")
			return ""
		}
		m.agents.Prompt.swap = &leadSwap{ProjectID: r.ProjectID, Name: name, Old: old, Note: m.sharedFolderNote(r)}
		m.openQuestion(StageLeadSwap, common.CleanLine(old, 30)+" leads "+project+" now. Make "+common.CleanLine(name, 30)+
			" the lead and "+common.CleanLine(old, 30)+" a specialist? y yes, n or Esc cancels")
		return ""
	}
	if err := m.host.Workspace().SetProjectLead(r.ProjectID, name); err != nil {
		return "Could not set the lead: " + err.Error()
	}
	m.reloadProjectInMemory(r.ProjectID)
	return common.CleanLine(name, 30) + " is now the lead of " + project + ". " + m.sharedFolderNote(r) + "It keeps the brief; " + programs.With(programs.PlainStart) + " agents started from now on read it." + spaced(programs.Without(programs.PlainStart))
}

func spaced(s string) string {
	if s == "" {
		return ""
	}
	return " " + s
}

// leadSwap is a lead change waiting for the owner's y.
type leadSwap struct {
	ProjectID, Name, Old string
	Clear                bool // the question is "take the lead off Name?", not a swap
	Note                 string
	Row                  Row
}

func (m *State) sharedFolderNote(r Row) string {
	k := rowKind(r)
	n := m.recordOfRow(r)
	if n == nil {
		if !samePath(r.PaneDir, m.agents.Projects[r.ProjectID].Path) {
			return ""
		}
		n = &tree.Node{AgentRuntime: k.Runtime}
	}
	if tracking.SharedFolderRefusal(n) == "" {
		return ""
	}
	return "Arbor can't close or restart " + strings.ToLower(k.Article()) + " " + k.Name + " agent in the shared project folder yet. "
}

func (m *State) recordOfRow(r Row) *tree.Node {
	if n := m.rowRecord(r); n != nil {
		return n
	}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range p.Tree.State().Nodes {
			if n.Type == tree.NodeAgent && tracking.Current(n) && tracking.RecordKey(n) == r.Key {
				return n
			}
		}
	}
	return nil
}

// answerLeadSwap takes the answer to SetProjectLead's question: y makes the
// new agent the lead and the old lead a specialist, any other key (n, Esc)
// leaves both as they were.
func (m *State) answerLeadSwap(key string) tea.Cmd {
	swap := m.agents.Prompt.swap
	m.host.CloseClaudePrompt()
	m.ClosePrompt() // the question is answered whatever the host's close does
	m.agents.Prompt.Question, m.agents.Prompt.swap = "", nil
	if swap == nil {
		return nil
	}
	project := common.CleanLine(m.projectNameOf(swap.ProjectID), 30)
	if swap.Clear {
		return m.answerLeadClear(swap, key)
	}
	if key != "y" && key != "Y" {
		m.host.SetNotice("Nothing changed: " + common.CleanLine(swap.Old, 30) + " still leads " + project)
		return nil
	}
	ws := m.host.Workspace()
	if err := ws.SwapProjectLead(swap.ProjectID, swap.Name, swap.Old); errors.Is(err, workspace.ErrLeadChanged) {
		m.reloadProjectInMemory(swap.ProjectID)
		now := "it has no lead now"
		if lead := m.LeadOf(swap.ProjectID); lead != "" {
			now = common.CleanLine(lead, 30) + " leads it now"
		}
		m.host.SetNotice("Nothing changed: the lead of " + project + " changed since you were asked (" + now + "). Run :lead again")
		return nil
	} else if err != nil {
		m.host.SetNotice("Could not change the lead: " + common.CleanLine(err.Error(), 80))
		return nil
	}
	m.reloadProjectInMemory(swap.ProjectID)
	newKind, oldKind := m.kindOfAgentIn(swap.ProjectID, swap.Name), m.kindOfAgentIn(swap.ProjectID, swap.Old)
	newCloses, oldCloses := !newKind.Has(programs.AgainOnResume), !oldKind.Has(programs.AgainOnResume)
	gap := ""
	for _, k := range []programs.Kind{newKind, oldKind} {
		if why := k.Lacks(programs.PlainStart); why != "" && !strings.Contains(gap, why) {
			gap += why + ". "
		}
	}
	when := "Each gets its new position's lines on its next start or :restart."
	switch {
	case newCloses && oldCloses:
		when = "Each gets its new position's lines on its next :close or start."
	case newCloses:
		when = common.CleanLine(swap.Name, 30) + " gets its new position's lines on its next :close or start, " + common.CleanLine(swap.Old, 30) + " on its next start or :restart."
	case oldCloses:
		when = common.CleanLine(swap.Name, 30) + " gets its new position's lines on its next start or :restart, " + common.CleanLine(swap.Old, 30) + " on its next :close or start."
	}
	m.host.SetNotice(common.CleanLine(swap.Name, 30) + " is now the lead of " + project + " and " + common.CleanLine(swap.Old, 30) +
		" a specialist under it. " + swap.Note + gap + when)
	return nil
}

func (m *State) kindOfAgentIn(projectID, name string) programs.Kind {
	for _, r := range m.agentRowsWith(false) {
		if r.ProjectID == projectID && !r.Head && workspace.SameAgentName(leadAgentName(r), name) {
			return rowKind(r)
		}
	}
	return programs.ByRuntime("")
}

// answerLeadClear takes the answer to "take the lead off NAME?": y removes
// the lead (the brief file stays), anything else leaves it.
func (m *State) answerLeadClear(swap *leadSwap, key string) tea.Cmd {
	project := common.CleanLine(m.projectNameOf(swap.ProjectID), 30)
	if key != "y" && key != "Y" {
		m.host.SetNotice("Nothing changed: " + common.CleanLine(swap.Name, 30) + " still leads " + project)
		return nil
	}
	if m.LeadOf(swap.ProjectID) != swap.Old {
		m.host.SetNotice("Nothing changed: the lead of " + project + " changed since you were asked")
		return nil
	}
	if err := m.host.Workspace().ClearProjectLead(swap.ProjectID); err != nil {
		m.host.SetNotice("Could not clear the lead: " + err.Error())
		return nil
	}
	m.reloadProjectInMemory(swap.ProjectID)
	m.openWorkersLineOf(swap.Row)
	m.host.SetNotice(project + " has no lead now")
	return nil
}

// SetProjectSpecialist marks the agent under the cursor a specialist of its
// project; on a specialist already it takes it back. It is refused, with the reason as the notice, when the project has
// no lead, the agent is the lead, or the row is a worker.
func (m *State) SetProjectSpecialist() string {
	r, why := m.leadRow()
	if why != "" {
		return strings.Replace(why, "be its lead", "be its specialist", 1)
	}
	name := leadAgentName(r)
	project := common.CleanLine(m.projectNameOf(r.ProjectID), 30)
	lead := m.LeadOf(r.ProjectID)
	switch {
	case r.Worker:
		return "A worker belongs to the agent that started it; put the cursor on a top-level agent"
	case lead == "":
		return project + " has no lead yet. Make one agent its lead first (:lead), then mark specialists under it"
	case m.IsLead(r):
		return common.CleanLine(name, 30) + " is the lead of " + project + "; a lead can't also be a specialist"
	case m.IsSpecialist(r): // :specialist on a specialist takes it back
		return m.clearProjectSpecialist()
	}
	if err := m.host.Workspace().AddSpecialist(r.ProjectID, name); err != nil {
		return "Could not mark the specialist: " + common.CleanLine(err.Error(), 80)
	}
	m.reloadProjectInMemory(r.ProjectID)
	k := rowKind(r)
	when := "on its next start or :restart"
	if !k.Has(programs.AgainOnResume) {
		when = "on its next :close or start"
	}
	gap := ""
	if !k.Has(programs.PlainStart) {
		gap = k.Lacks(programs.PlainStart) + ". With one: "
	}
	return common.CleanLine(name, 30) + " is now a specialist of " + project + " under " + common.CleanLine(lead, 30) +
		". " + gap + "It gets its position's lines " + when + "."
}

// clearProjectSpecialist takes the agent under the cursor off its project's
// specialists (SetProjectSpecialist on a specialist). The result is the notice.
func (m *State) clearProjectSpecialist() string {
	r, why := m.leadRow()
	if why != "" {
		return strings.Replace(why, "be its lead", "be its specialist", 1)
	}
	name := leadAgentName(r)
	project := common.CleanLine(m.projectNameOf(r.ProjectID), 30)
	p := m.agents.Projects[r.ProjectID]
	stored := name // the name it was marked under, which may be its row name
	if !p.IsSpecialist(name) {
		stored = r.Name
	}
	if err := m.host.Workspace().RemoveSpecialist(r.ProjectID, stored); err != nil {
		return "Could not take the specialist back: " + common.CleanLine(err.Error(), 80)
	}
	m.reloadProjectInMemory(r.ProjectID)
	parent := m.openWorkersLineOf(r)
	note := common.CleanLine(name, 30) + " is no longer a specialist of " + project
	switch {
	case parent != "" && !workspace.SameAgentName(parent, p.Lead):
		note += ". It goes back under " + common.CleanLine(parent, 30)
	case slices.ContainsFunc(m.agentRowsWith(false), func(l Row) bool { return l.ProjectID == r.ProjectID && m.IsLead(l) }):
		note += ". It stays under " + common.CleanLine(p.Lead, 30)
	}
	return note
}

// reloadProjectInMemory reads one project from projects.json again, so the
// list sees a change of lead or specialists at once.
func (m *State) reloadProjectInMemory(projectID string) {
	p, ok, err := m.host.Workspace().ProjectByID(projectID)
	if err != nil || !ok {
		return
	}
	if m.agents.Projects == nil {
		m.agents.Projects = map[string]workspace.Project{}
	}
	m.agents.Projects[projectID] = p
}

func (m *State) setLeadInMemory(projectID, lead string) {
	if m.agents.Projects == nil {
		m.agents.Projects = map[string]workspace.Project{}
	}
	p, ok := m.agents.Projects[projectID]
	if !ok {
		p, _, _ = m.host.Workspace().ProjectByID(projectID)
	}
	p.Lead = lead
	m.agents.Projects[projectID] = p
}

// BriefInfo is what the right pane shows for a project: the project's name, its
// lead, and its brief. Lead is "" when the project has none; the brief file
// may exist all the same (an owner can write it), and Mod is zero when it does
// not.
type BriefInfo struct {
	Project, Lead string
	Age           string // how long ago the brief last changed ("3h"); "" when it does not exist
	// Group says where the project sits among the others (agents_groups.go):
	// the project it is inside, and how many projects are inside it. "" for
	// a project with neither.
	Group string
	workspace.Brief
}

// groupLine is the brief's one line about the project's group: "inside api,
// whose brief agents here are also told to read", "2 projects inside it".
func (m *State) groupLine(projectID string) string {
	var parts []string
	if up := m.parentOf(projectID); up != "" {
		name := m.projectNameOf(up)
		led := "" // the nearest project around this one with a lead, whose brief its agents read
		for _, a := range m.ancestorsOf(projectID) {
			if m.LeadOf(a) != "" {
				led = a
				break
			}
		}
		switch led {
		case up:
			parts = append(parts, "inside "+name+", whose brief agents here are also told to read")
		case "":
			parts = append(parts, "inside "+name+", which has no lead, so no brief is passed on from it")
		default:
			parts = append(parts, "inside "+name+"; agents here are also told to read "+m.projectNameOf(led)+"'s brief")
		}
	}
	if kids := m.childrenOf(projectID); len(kids) > 0 {
		parts = append(parts, common.Plural(len(kids), "project")+" inside it")
	}
	return strings.Join(parts, " · ")
}

// BriefOf reads the brief of a project for its heading's pane and the :brief
// panel. The bool is false for a row that is not a real project (Other,
// Recent, Personal).
func (m *State) BriefOf(projectID string) (BriefInfo, bool) {
	ws := m.host.Workspace()
	if projectID == "" || projectID == RecentKey || projectID == workspace.PersonalID {
		return BriefInfo{}, false
	}
	info := BriefInfo{Project: m.projectNameOf(projectID), Lead: m.LeadOf(projectID), Group: m.groupLine(projectID)}
	info.Brief, _ = ws.ReadBrief(projectID)
	if !info.Mod.IsZero() {
		info.Age = catchAge(max(0, m.QuietNow(time.Time{}).Sub(info.Mod)))
	}
	return info, true
}

// briefed adds the brief lines to the prompt of a Claude agent about to start
// (fresh, resumed or restored) in a project that has a lead, and the team
// lines (agents_team.go) to every one in a project while the Team file setting
// is on: the role's prompt file, if any, plus the lines, in one file in
// Arbor's home. projectID may be "" when the caller only knows the folder. A
// project without a lead (and the team off), a Codex agent, a fork and any
// failure leave the options as they were: an agent must never fail to start
// because of its brief.
func (m *State) briefed(opts tmuxdesk.StartOptions, projectID string) (tmuxdesk.StartOptions, string) {
	return m.composed(opts, projectID, m.TeamOn(), keepFor{}, startPos{})
}

func (m *State) briefedFresh(ctx context.Context, opts tmuxdesk.StartOptions) (tmuxdesk.StartOptions, string) {
	return m.composed(opts, "", m.TeamOn(), keepFor{}, startPos{handover: HandoverIn(ctx)})
}

// briefedAsSpecialist is briefed for the first start of an approved
// specialist: the project does not list it as one yet (that is written once
// the start worked), so it is told here that it is.
func (m *State) briefedAsSpecialist(opts tmuxdesk.StartOptions, projectID string) (tmuxdesk.StartOptions, string) {
	return m.composed(opts, projectID, m.TeamOn(), keepFor{}, startPos{specialist: true})
}

// briefedKeeping is briefed for a resume, restore or :restart of an agent
// Arbor started: handed no prompt file (no usable identity on record), it
// takes the identity its conversation was last started with (keepFor).
// before are the conversation ids it may have had before (the one a /clear
// went on from).
func (m *State) briefedKeeping(opts tmuxdesk.StartOptions, before ...string) (tmuxdesk.StartOptions, string) {
	return m.composed(opts, "", m.TeamOn(), keepFor{none: true, ids: before}, startPos{})
}

type startPos struct {
	specialist bool
	workerOf   string
	request    string
	attempt    string
	worker     *WorkerStarted
	named      bool
	shown      bool
	handover   string
}

func (p startPos) positions() workspace.Positions {
	return workspace.Positions{Specialist: p.specialist, WorkerOf: p.workerOf, Handover: p.handover}
}

func (m *State) argBriefed(opts tmuxdesk.StartOptions, projectID string, team bool, pos startPos) (tmuxdesk.StartOptions, string, string, bool) {
	k := programs.ByProgram(opts.Program)
	if k.FirstPrompt != programs.PromptArg || len(opts.Args) > 1 || opts.Resume != "" || opts.Fork != nil {
		return opts, "", "", false
	}
	keep, plain := k.Launch().PromptLines, len(opts.Args) == 0
	rules, lines, left, ok := m.projectParts(opts, projectID, team, pos)
	if !ok || plain && lines == "" {
		return opts, left, "", false
	}
	if plain {
		if k.FirstPromptIsTurn() && pos.handover == "" {
			lines += " " + thenWait
		}
		opts.Args = []string{""}
	}
	text, cut := joinPromptParts(opts.Args[0], rules, lines)
	if keep {
		text, cut = joinPromptWith(opts.Args[0], rules, lines, "\n\n", tmuxdesk.CleanPromptLinesCut)
	}
	opts.Args = []string{text}
	return opts, left, handoverCut(cut, lines, pos.handover), true
}

func handoverCut(cut, lines, handover string) string {
	switch {
	case handover == "" || lines != handover:
	case cut == cutLines:
		return cutHandover
	case cut == cutRulesAndLines:
		return cutRules
	}
	return cut
}

func (m *State) typedBriefed(opts tmuxdesk.StartOptions, first, projectID string, asSpecialist, always bool) (text, left, cut string) {
	return m.typedBriefedAt(opts, first, projectID, startPos{specialist: asSpecialist}, always)
}

func (m *State) typedBriefedAt(opts tmuxdesk.StartOptions, first, projectID string, pos startPos, always bool) (text, left, cut string) {
	if programs.ByProgram(opts.Program).FirstPrompt != programs.PromptTyped || first == "" && !always {
		return first, "", ""
	}
	rules, lines, left, ok := m.projectParts(opts, projectID, m.TeamOn(), pos)
	if !ok || first == "" && lines == "" {
		return first, left, ""
	}
	if first == "" && pos.handover == "" {
		lines += " " + thenWait
	}
	_, cut = joinPromptParts(first, rules, lines)
	return joinWhole(" ", first, rules, lines), left, cut
}

func (m *State) projectParts(opts tmuxdesk.StartOptions, projectID string, team bool, pos startPos) (rules, lines, left string, ok bool) {
	ws := m.host.Workspace()
	clean := tmuxdesk.CleanSendTextCut
	if programs.ByProgram(opts.Program).Launch().PromptLines {
		clean = tmuxdesk.CleanPromptLinesCut
	}
	if programs.ByProgram(opts.Program).FirstPrompt == programs.PromptTyped {
		clean = cleanTyped
	}
	if projectID == "" {
		p, found, err := projectForDir(ws, opts.Dir)
		if (err != nil || !found) && pos.handover == "" {
			return "", "", "", false
		}
		if projectID = p.ID; projectID == "" {
			projectID = workspace.PersonalID
		}
	}
	if projectID != workspace.PersonalID {
		read := ws.ReadRules()
		left = read.Left
		if strings.TrimSpace(read.Text) != "" {
			rules, _ = clean(workspace.RulesHeading + "\n" + read.Text)
		}
	}
	at := pos.positions()
	at.BriefTool = programs.ByProgram(opts.Program).BriefTool
	if path, changed, err := ws.ComposeAgentPromptWith(projectID, opts.Name, "", team, at); err == nil && changed {
		lines, _, _ = readPromptFor(opts.Program, path)
	}
	if place, err := ws.PlaceOf(projectID, opts.Name, team, at); err == nil && place == workspace.PlaceLead && lines != "" {
		lines = joinWhole(" ", m.leadPromptNote(opts.Name), lines)
	}
	return rules, lines, left, rules != "" || lines != ""
}

func joinPromptParts(identity, rules, lines string) (string, string) {
	return joinPromptWith(identity, rules, lines, " ", tmuxdesk.CleanSendTextCut)
}

func joinWhole(sep string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), sep)
}

func joinPromptWith(identity, rules, lines, sep string, clean func(string) (string, bool)) (string, string) {
	text, over := clean(joinWhole(sep, identity, rules, lines))
	rulesCut := rules != "" && len(identity)+len(sep)+len(rules) > tmuxdesk.MaxSendBytes
	switch {
	case !over:
		return text, ""
	case rulesCut && lines != "":
		return text, cutRulesAndLines
	case rulesCut || lines == "":
		return text, cutRules
	}
	return text, cutLines
}

func cutKindAt(identity, rules, lines string, kept int) (identityCut bool, kind string) {
	full, _ := joinPromptParts(identity, rules, lines)
	if kept >= len(full) {
		return false, ""
	}
	rulesEnd := len(identity) + len(rules)
	if identity != "" && rules != "" {
		rulesEnd++
	}
	switch {
	case rules != "" && kept < rulesEnd && lines != "":
		kind = cutRulesAndLines
	case rules != "" && kept < rulesEnd:
		kind = cutRules
	case lines != "":
		kind = cutLines
	}
	return kept < len(identity), kind
}

func FirstMessageCut(promptCut bool, linesCut string) string {
	switch {
	case promptCut && linesCut != "" && linesCut != cutHandover:
		return "only the start of its identity's prompt went in, without its " + linesCut
	case promptCut:
		return "only the start of its identity's prompt went in"
	case linesCut != "":
		return cutWords(linesCut) + " did not fit"
	}
	return ""
}

const (
	cutLines         = "project lines"
	cutRules         = "rules"
	cutRulesAndLines = "rules and project lines"
	cutHandover      = "note of where it left off"
)

func cutWords(cut string) string {
	if cut == cutRulesAndLines {
		return "the end of its rules and all of its project lines"
	}
	return "the end of its " + cut
}

// keepFor is how a start uses the identity its conversation was last started
// with (workspace.KeptIdentity), the rule being that an agent never starts
// with less of its identity than it had. Any start of a conversation uses it
// when the file it is handed traces back to that identity's file and the file
// is gone; with none set, a start handed no prompt file uses it too.
type keepFor struct {
	none bool
	ids  []string // more conversation ids the record may be under
}

func (m *State) briefedCut(opts tmuxdesk.StartOptions, projectID string, pos startPos) (tmuxdesk.StartOptions, string, string) {
	if argOpts, left, cut, ok := m.argBriefed(opts, projectID, m.TeamOn(), pos); ok {
		return argOpts, left, cut
	}
	out, left := m.composed(opts, projectID, m.TeamOn(), keepFor{}, pos)
	return out, left, ""
}

// sp is set only for the first start of an approved specialist or worker.
func (m *State) composed(opts tmuxdesk.StartOptions, projectID string, team bool, keep keepFor, sp startPos) (tmuxdesk.StartOptions, string) {
	if argOpts, left, _, ok := m.argBriefed(opts, projectID, team, sp); ok {
		return argOpts, left
	}
	ws := m.host.Workspace()
	left := ""
	if opts.Program == tmuxdesk.ProgramCodex || programs.ByProgram(opts.Program).Limited() || opts.Fork != nil && opts.Program != tmuxdesk.ProgramOpenCode {
		return opts, left
	}
	byConfig := programs.ByProgram(opts.Program).FirstPrompt == programs.PromptConfig
	plain := byConfig && opts.PromptFile == ""
	if plain && opts.Fork != nil {
		return opts, left
	}
	if plain {
		keep = keepFor{}
	}
	kept, useKept := m.keptIdentity(ws, opts, keep)
	handed := opts.PromptFile
	if projectID == "" {
		p, ok, err := projectForDir(ws, opts.Dir)
		if (err != nil || !ok) && sp.handover == "" {
			// Nothing to compose: the identity file as it is.
			if useKept {
				if _, err := os.Stat(kept.Source); err == nil {
					opts.PromptFile = kept.Source
				} else if path, err := ws.KeptPromptFile(opts.Resume, kept); err == nil {
					opts.PromptFile = path
				}
			}
			m.keepRecord(ws, opts.Resume, handed, kept, useKept, identityPrompt{})
			return opts, left
		}
		if projectID = p.ID; projectID == "" {
			projectID = workspace.PersonalID
		}
	}
	identity := m.identityOf(ws, opts.Name, opts.PromptFile)
	pos := workspace.Positions{
		LeadPrompt:     m.leadPromptPath(ws),
		IdentityPrompt: identity.prompt,
		IdentityBody:   identity.body,
		Specialist:     sp.specialist,
		WorkerOf:       sp.workerOf,
		Handover:       sp.handover,
	}
	if opts.Resume != "" && opts.Again != "" && !workspace.SameAgentName(opts.Again, opts.Name) {
		pos.FormerName = opts.Again // backToPlainName: it ran as Again until now
	}
	if useKept {
		pos.Kept = kept
	}
	if projectID != workspace.PersonalID {
		rules := ws.ReadRules()
		pos.Rules = rules.Text
		left = rules.Left
	}
	if byConfig {
		place, err := ws.PlaceOf(projectID, opts.Name, team, pos)
		if plain && (err != nil || place == "") && sp.handover == "" {
			return opts, ""
		}
		if _, gone := os.Stat(pos.LeadPrompt); place == workspace.PlaceLead && gone != nil {
			m.leadPromptLeft(opts.Name, pos.LeadPrompt, gone)
		}
	}
	leadCut := false
	pos.LeadPromptCut = &leadCut
	path, changed, err := ws.ComposeAgentPromptWith(projectID, opts.Name, opts.PromptFile, team, pos)
	if err == nil && leadCut {
		m.setRoleNote(common.CleanLine(opts.Name, 20) + " gets only the start of the lead prompt " + common.CleanLine(filepath.Base(pos.LeadPrompt), 40) + ": Arbor reads its first 64 KB")
	}
	if err != nil && pos.Rules != "" {
		left = "Arbor couldn't write its prompt file with the current rules in rules.md (" + common.CleanLine(err.Error(), 80) + ")"
	}
	if err != nil && opts.Resume != "" && opts.PromptFile != "" {
		m.setRoleNote(common.CleanLine(opts.Name, 20) + " started with the prompt file it was handed, as it is: Arbor couldn't add its position lines (" +
			common.CleanLine(err.Error(), 80) + ")")
	}
	if err != nil {
		return opts, left
	}
	m.keepRecord(ws, opts.Resume, handed, kept, useKept, identity)
	if !changed {
		return opts, left
	}
	opts.PromptFile = path
	if _, marked := opts.ExtraEnv[LeadPromptVariable]; marked {
		env := map[string]string{}
		for k, v := range opts.ExtraEnv {
			env[k] = v
		}
		if abs, err := filepath.Abs(path); err == nil {
			env[LeadPromptVariable] = abs
		}
		opts.ExtraEnv = env
	}
	return opts, left
}

// keptIdentity is the identity the conversation of a resumed start was last
// started with, and whether this start is to use it (keepFor); the owner is
// told when it is.
func (m *State) keptIdentity(ws *workspace.Workspace, opts tmuxdesk.StartOptions, keep keepFor) (workspace.KeptIdentity, bool) {
	if opts.Resume == "" {
		return workspace.KeptIdentity{}, false
	}
	var kept workspace.KeptIdentity
	found := false
	for _, id := range append([]string{opts.Resume}, keep.ids...) {
		if kept, found = ws.KeptIdentityOf(id); found {
			break
		}
	}
	if !found {
		return kept, false
	}
	name := common.CleanLine(opts.Name, 20)
	if opts.PromptFile == "" {
		if !keep.none {
			return kept, false
		}
		file := common.CleanLine(filepath.Base(kept.Source), 40)
		if _, err := os.Stat(kept.Source); err != nil {
			file += ", which is gone: the text it ran with"
		}
		m.setRoleNote(name + " has no usable identity on record; Arbor kept the identity its conversation ran with (" + file + ")")
		return kept, true
	}
	orig := ws.OriginalPrompt(opts.PromptFile)
	if orig == "" || filepath.Clean(orig) != filepath.Clean(kept.Source) {
		return kept, false
	}
	if _, err := os.Stat(orig); err == nil {
		return kept, false // the file is there: read as it is now
	}
	m.setRoleNote(name + "'s identity file " + common.CleanLine(filepath.Base(orig), 40) + " is gone; Arbor kept the text it ran with")
	return kept, true
}

// keepRecord saves what a resumed start's conversation runs with now: the
// identity file it was handed, traced back from a composed prompt, with its
// text; a start that used the record leaves it as it was unless its file is
// back. A start handed no identity file changes nothing.
func (m *State) keepRecord(ws *workspace.Workspace, sessionID, handed string, kept workspace.KeptIdentity, used bool, identity identityPrompt) {
	if sessionID == "" {
		return
	}
	src := ws.OriginalPrompt(handed)
	k := workspace.KeptIdentity{Source: src, IdentityPrompt: identity.prompt, IdentityBody: identity.body}
	if used || src == "" {
		if !used {
			return
		}
		k = kept // the file may be back: its text as it is now
		src = kept.Source
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return // gone: the record keeps the text it had
	}
	k.Text = string(data)
	_ = ws.KeepIdentity(sessionID, k) // a record that can't be written costs only the fallback
}

// leadPromptPath is the "Lead prompt" setting, read from Arbor's settings
// file (a start may run off the UI thread, and the file is what the Settings
// page saves at once), with ~ expanded. A file that can't be read gives the
// default.
func (m *State) leadPromptPath(ws *workspace.Workspace) string {
	s, err := keys.LoadSettings(filepath.Join(ws.Home(), "settings.json"))
	if err != nil {
		s = keys.DefaultSettings()
	}
	return common.ExpandHome(s.LeadPrompt(), m.host.UserHome())
}

// identityPrompt is what the position lines need of an agent's identity:
// its prompt_file (~ expanded) and its own lines; both "" when it has no
// prompt_file or the identity is not known.
type identityPrompt struct{ prompt, body string }

// identityOf finds the identity the agent was started as: its recorded
// identity, else the role whose prompt copy (a variant's file in
// roles/.prompts) the start is given, traced back first through a composed
// prompt file (what :restart hands over), so a restart with no record finds
// it too.
func (m *State) identityOf(ws *workspace.Workspace, name, promptFile string) identityPrompt {
	roles, _, err := ws.LoadRoles()
	if err != nil {
		return identityPrompt{}
	}
	of := func(r workspace.Role) identityPrompt {
		if r.PromptFile == "" {
			return identityPrompt{}
		}
		return identityPrompt{common.ExpandHome(r.PromptFile, m.host.UserHome()), r.Prompt}
	}
	if rec, ok := m.roles.get(name); ok && rec.Role != "" {
		if r, ok := workspace.FindRole(roles, rec.Role); ok && r.PromptFile != "" {
			return of(r)
		}
	}
	original := ws.OriginalPrompt(promptFile)
	if original == "" {
		return identityPrompt{}
	}
	for _, r := range roles {
		if r.PromptFile != "" && filepath.Clean(ws.RolePromptCopy(r.File)) == filepath.Clean(original) {
			return of(r)
		}
	}
	return identityPrompt{}
}

// carryPositions moves the lead or specialist position of an agent that a
// restart, resume or restore started under another name (from is the name it
// had, to the one it runs as now) in the project of dir. A failure only
// costs the mark, and is told.
func (m *State) carryPositions(dir, from, to string) {
	if from == "" || to == "" || workspace.SameAgentName(from, to) {
		return
	}
	ws := m.host.Workspace()
	p, ok, err := projectForDir(ws, dir)
	if err != nil || !ok {
		return
	}
	_ = ws.CarryDelivered(p.ID, from, to)
	if err := ws.CarryPositions(p.ID, from, to); err != nil {
		m.setRoleNote(common.CleanLine(to, 20) + " runs under a new name, but its position (" + common.CleanLine(from, 20) +
			") could not be moved to it: " + common.CleanLine(err.Error(), 80))
	}
}

// setRoleNote adds one thing to tell the owner on the next update
// (showRoleNote); safe from a command goroutine.
func (m *State) setRoleNote(note string) {
	m.roles.mu.Lock()
	defer m.roles.mu.Unlock()
	switch {
	case m.roles.note == "":
		m.roles.note = note
	case !strings.Contains(m.roles.note, note):
		m.roles.note += "; " + note // one does not hide another (why a recorded identity failed)
	}
}

// ---- giving a resumed or restored agent its identity back ----
//
// A resumed conversation does not keep the appended system prompt, so without
// this every pause and resume (or restart and restore) would turn an agent
// started with an identity, a lead above all, back into plain Claude. The
// identity's name, effort and permission mode are saved on the agent's node
// when it starts; a resume or restore reads the identity again (so an edit to
// it shows up), and passes its prompt together with the brief lines.

// roleRecord is what an agent was started with, apart from the model and skip.
type roleRecord struct {
	Role, Effort, Permission, Model string
	Flags                           string // the owner's extra flags for claude, tmuxdesk.JoinFlags form
	PromptFile                      string
	Project                         string // the project whose record this is ("" when not known)
	Name                            string // the --name the owner gave it (tree.Node.AgentName), "" for none
	ModelFrom                       string
	Shown                           shownModel
}

// roleBook is the records by tmux session name, safe to read from a command
// goroutine. It is rebuilt from the tree after every update.
type roleBook struct {
	mu sync.Mutex
	by map[string]roleRecord
	// records is each record's asked name (tree.Node.AskedName) and node by
	// project and tmux session name (askedKey), with no tie-break between
	// projects.
	records map[string]sessionRecord
	learned map[string]time.Time
	// ended is, by learnedKey, the conversations :close ended for the
	// records that learned that one (tree.Node.PrevResumeIDs).
	ended      map[string][]string
	server     string
	note       string // what to tell the owner on the next update
	rulesHeld  map[startedProcess]string
	rulesReady []rulesLeftNote
	given      map[startedProcess]givenModel
}

func askedKey(project, session string) string { return project + "\x00" + session }

func learnedKey(id, dir string) string { return id + "\x00" + filepath.Clean(dir) }

// learnedEnded is the conversations :close ended for the records that
// learned conversation id from its program's own files in dir
// (tree.Node.PrevResumeIDs): never taken as another candidate for id.
func (b *roleBook) learnedEnded(id, dir string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ended[learnedKey(id, dir)]
}

// learnedSince is when the tmux session began in which a record learned
// conversation id from its program's own files in dir
// (tree.Node.ResumeSince): the earliest when several records say, zero when
// none does.
func (b *roleBook) learnedSince(id, dir string) time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.learned[learnedKey(id, dir)]
}

type sessionRecord struct {
	asked, node string
	two, keeps  bool
	convs       []string
	server      string
	pid         int
	runtime     string
	copyDue     bool
}

func (b *roleBook) recordUnder(project, session string) (string, tracking.NameHolder) {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.records[askedKey(project, session)]
	if r.node == "" || r.two {
		return r.asked, tracking.NameHolder{}
	}
	return r.asked, tracking.NameHolder{Project: project, Node: r.node}
}

func (b *roleBook) pausedServer(project, session string) (pid int, moved, same bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.records[askedKey(project, session)]
	if r.node == "" || r.two || r.server == "" || b.server == "" {
		return 0, false, false
	}
	if r.server == b.server {
		return 0, false, true
	}
	return r.pid, true, false
}

func (b *roleBook) projectOfSession(session, conv string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	found := ""
	for key, r := range b.records {
		project, name, ok := strings.Cut(key, "\x00")
		if !ok || name != session {
			continue
		}
		if r.keeps && (conv == "" || !slices.Contains(r.convs, conv)) {
			continue
		}
		if found != "" && found != project {
			return ""
		}
		found = project
	}
	return found
}

func (b *roleBook) agyConversation(session string) string {
	return b.conversationOf(session, programs.Kind.IsAntigravity)
}

func (b *roleBook) programConversation(session string) string {
	if id := b.agyConversation(session); id != "" {
		return id
	}
	return b.conversationOf(session, programs.Kind.IsGrok)
}

func (b *roleBook) copyDue(session string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, r := range b.records {
		if _, name, ok := strings.Cut(key, "\x00"); ok && name == session && r.copyDue && !r.two {
			return true
		}
	}
	return false
}

func (b *roleBook) conversationOf(session string, is func(programs.Kind) bool) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	found := ""
	for key, r := range b.records {
		_, name, ok := strings.Cut(key, "\x00")
		if !ok || name != session || r.node == "" {
			continue
		}
		if r.two || !is(programs.ByRuntime(r.runtime)) || len(r.convs) == 0 || r.convs[0] == "" {
			return ""
		}
		if found != "" && found != r.convs[0] {
			return ""
		}
		found = r.convs[0]
	}
	return found
}

func (b *roleBook) get(name string) (roleRecord, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	r, ok := b.by[name]
	return r, ok
}

// syncRoles rebuilds the book from the agent records of every listed project
// (tmux session names are one namespace for all of them). Only a record that
// still stands for an agent counts (not ended, folded or deleted). When two
// projects keep a record under the same name, the one in the project the
// agent of that name belongs to wins, then the open project's, then the first
// project in the list.
func (m *State) syncRoles() {
	by := map[string]roleRecord{}
	records := map[string]sessionRecord{}
	from := map[string]string{} // name -> the project its record came from
	learned := map[string]time.Time{}
	ended := map[string][]string{}
	for _, p := range m.host.ProjectTrees() { // the open project comes first
		for _, n := range p.Tree.State().Nodes {
			if at, err := time.Parse(time.RFC3339Nano, n.ResumeSince); err == nil && n.ResumeID != "" && n.WorktreePath != "" {
				k := learnedKey(n.ResumeID, n.WorktreePath)
				if learned[k].IsZero() || at.Before(learned[k]) {
					learned[k] = at
				}
				ended[k] = append(ended[k], n.PrevResumeIDs...)
			}
			if n.Type != tree.NodeAgent || n.Process.TmuxSession == "" || n.EndedByYou || n.Status == tree.StatusKilled || n.Status == tree.StatusFolded {
				continue
			}
			key := askedKey(p.ID, n.Process.TmuxSession)
			r, seen := records[key]
			if n.AskedName != "" {
				r.asked = n.AskedName
			}
			r.node, r.two, r.keeps, r.convs = n.ID, seen, n.Paused || n.StoppedByRestart, []string{n.ResumeID, n.ClaudeID}
			r.runtime, r.copyDue = n.AgentRuntime, tracking.CopyUnproven(n)
			r.server, r.pid = "", 0
			if n.Paused {
				r.server, r.pid = n.Process.ProcServer, n.Process.TmuxPID
			}
			records[key] = r
			if n.AgentRole == "" && n.AgentModel == "" && n.ModelFrom == "" && n.AgentFlags == "" && n.AgentPermission == "" && n.AgentEffort == "" && n.AgentName == "" && n.AgentPromptFile == "" {
				continue // nothing to give back (giveRoleBack gives the permission mode and effort with or without an identity)
			}
			name := n.Process.TmuxSession
			if _, taken := from[name]; taken && m.projectOfName(name) != p.ID {
				continue
			}
			record := roleRecordOf(tracking.LaunchedOf(n), p.ID)
			record.Shown = shownOf(n)
			by[name], from[name] = record, p.ID
		}
	}
	server, known := m.TmuxServer()
	if !known {
		server = ""
	}
	m.roles.mu.Lock()
	m.roles.by, m.roles.records, m.roles.server, m.roles.learned, m.roles.ended = by, records, server, learned, ended
	m.roles.mu.Unlock()
}

// projectOfName is the project the agent of a tmux session name belongs to:
// the one Arbor started it for this run, else the one its listed session is
// filed under, "" when neither is known.
func (m *State) projectOfName(name string) string {
	if st, ok := m.agents.Started[name]; ok && st.ProjectID != "" {
		return st.ProjectID
	}
	for id, n := range m.agents.TmuxNames {
		if n == name {
			if g := m.agents.Groups[id]; g.Found {
				return g.ProjectID
			}
		}
	}
	return ""
}

// showRoleNote tells the owner, once, about an identity a resume or restore had
// to leave out.
func (m *State) showRoleNote() {
	m.roles.mu.Lock()
	note := m.roles.note
	m.roles.note = ""
	m.roles.mu.Unlock()
	if note != "" {
		m.host.SetNotice(note + identityWayOut(note))
	}
	m.showRulesLeft()
}

func identityWayOut(note string) string {
	name, rest, _ := strings.Cut(note, " started without its ")
	role, _, lost := strings.Cut(rest, " identity: ")
	if !lost {
		return ""
	}
	return tracking.Left{Identity: role}.WayOut(name)
}

func (m *State) openCodeIdentityBack(opts *tmuxdesk.StartOptions, role, from string) {
	if role == "" || !programs.ByProgram(opts.Program).IsOpenCode() {
		return
	}
	got, problem := m.resolveRoleOn(role, programs.IDOpenCode)
	if problem != "" {
		m.setRoleNote(common.CleanLine(opts.Name, 20) + " started without its " + common.CleanLine(role, 20) + " identity: " + common.CleanLine(problem, 80))
		return
	}
	opts.PromptFile = got.PromptFile
	if opts.Model == "" && from == "" {
		opts.Model = got.Model
	}
}

func roleRecordOf(l tracking.Launched, project string) roleRecord {
	return roleRecord{Role: l.Role, Effort: l.Effort, Permission: l.Permission, Model: l.Model, Flags: l.Flags, PromptFile: l.PromptFile, Project: project, Name: l.Name, ModelFrom: l.ModelFrom}
}

func (m *State) ownPromptBack(opts *tmuxdesk.StartOptions, file string) (lost string) {
	if file == "" || programs.ByProgram(opts.Program).Launch().PromptFlag == "" {
		return ""
	}
	file = inFolder(opts.Dir, file)
	if info, err := os.Stat(file); err != nil || info.IsDir() {
		if m.promptKept(opts) {
			return ""
		}
		m.setRoleNote(common.CleanLine(opts.Name, 20) + " started without its own prompt file: Arbor can't find " + common.CleanLine(file, 100))
		return promptFileFlag
	}
	opts.PromptFile = file
	return ""
}

const promptFileFlag = "--append-system-prompt-file"

func (m *State) promptKept(opts *tmuxdesk.StartOptions) bool {
	ws := m.host.Workspace()
	if ws == nil {
		return false
	}
	_, kept := ws.KeptIdentityOf(opts.Resume)
	return kept
}

func inFolder(dir, file string) string {
	if file == "" || filepath.IsAbs(file) {
		return file
	}
	return filepath.Join(dir, file)
}

// giveRoleBack puts a recorded identity's effort, permission mode and current
// prompt on the start options of a resume or restore. When the identity can't
// be used any more (deleted, a prompt file gone) the agent starts
// without it and the owner is told.
func (m *State) giveRoleBack(opts *tmuxdesk.StartOptions, r roleRecord) (lost string) {
	if r.Model != "" { // the model it was started on wins (the owner may have picked it in the c picker)
		opts.Model = r.Model
	}
	// The owner's extra flags come back on every start again, whether or not
	// the agent has an identity. A saved text that can't be read now (an
	// old record, a flag Arbor refuses since) is left out and the owner told.
	if r.Flags != "" && opts.Program != tmuxdesk.ProgramCodex {
		words, why := m.extraFlagWords(r.Flags)
		if why == "" {
			opts.ExtraFlags = words
		} else {
			lost = flagwords.Names(r.Flags)
			m.roles.mu.Lock()
			m.roles.note = common.CleanLine(opts.Name, 20) + " started without its extra flags (" + strings.ReplaceAll(lost, " ", ", ") + "): " + common.CleanLine(why, 100)
			m.roles.mu.Unlock()
		}
	}
	// The permission mode and effort it was started with come back too, with
	// or without an identity (an agent started by hand that :close made
	// Arbor's has them from its command line).
	if r.Permission != "" {
		opts.Permission = r.Permission
	}
	if r.Effort != "" && !slices.Contains(opts.Args, "--effort") {
		opts.Args = append(opts.Args, "--effort", r.Effort)
	}
	if r.Role == "" {
		return flagwords.Lost(lost, m.ownPromptBack(opts, r.PromptFile))
	}
	role, problem := m.resolveRoleOn(r.Role, pickerKind(opts.Program).ID)
	if problem != "" {
		m.roles.mu.Lock()
		m.roles.note = common.CleanLine(opts.Name, 20) + " started without its " + common.CleanLine(r.Role, 20) + " identity: " + common.CleanLine(problem, 80)
		m.roles.mu.Unlock()
		if m.promptKept(opts) {
			return lost
		}
		return flagwords.Lost(lost, promptFileFlag)
	}
	opts.PromptFile = role.PromptFile
	if opts.Model == "" && r.ModelFrom == "" { // nothing recorded: the identity's current model
		opts.Model = role.Model
	}
	if len(role.ExtraEnv) > 0 {
		opts.ExtraEnv = role.ExtraEnv
	}
	return lost
}
