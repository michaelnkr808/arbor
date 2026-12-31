package agentsview

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type WorkerStart struct {
	RequestID string
	Attempt   string
	ProjectID string
	Parent    string
	Craft     string
	Name      string
	Program   string
	Model     string
	Effort    string
	Task      string
	Auto      bool
}

type WorkerStarted struct {
	Parent  string
	Task    string
	Kickoff bool
}

type worktreeStart struct {
	repoDir, title, parent string
}

func (m *State) StartWorker(s WorkerStart) (tea.Cmd, string) {
	ws := m.host.Workspace()
	p, ok, err := ws.ProjectByID(s.ProjectID)
	switch {
	case err != nil:
		return nil, "The project list can't be read: " + common.CleanLine(err.Error(), 80)
	case !ok || p.IsPersonal() || p.Path == "":
		return nil, "That project is gone"
	case !tmuxdesk.ValidName(s.Name):
		return nil, "The request names an agent Arbor can't start"
	case !p.CanHaveWorkers(s.Parent):
		return nil, common.CleanLine(s.Parent, 40) + " is no longer the lead or a specialist of " + common.CleanLine(p.Name, 40)
	case !isGitRepo(p.Path):
		return nil, "A worker gets a worktree of its own, and " + common.CleanLine(p.Name, 40) + "'s folder is not in a git repository"
	}
	var role workspace.Role
	hasRole := s.Craft != ""
	if hasRole {
		if role, err = ws.RequestWorkerRole(s.Craft); err != nil {
			return nil, common.CleanLine(err.Error(), 120)
		}
	}
	program, err := workspace.CheckWorkerOn(role, hasRole, s.Program, s.Model, s.Effort)
	if err != nil {
		return nil, common.CleanLine(err.Error(), 160)
	}
	target := startTarget{Id: p.ID, Name: p.Name, Dir: p.Path}
	if why := m.pickerRefusalFor(target); why != "" {
		return nil, why
	}
	k := programs.ByID(program)
	var opts tmuxdesk.StartOptions
	problem := ""
	switch {
	case hasRole:
		opts, problem = m.AgentOptions(AgentChoice{Kind: choiceRole, Role: role, Target: target, onProgram: program, Model: s.Model, ModelSet: s.Model != "", Effort: s.Effort, EffortSet: s.Effort != ""}, s.Name)
	case k.IsClaudeCode():
		opts, problem = m.AgentOptions(AgentChoice{Kind: ChoicePlain, Target: target}, s.Name)
	default:
		opts = plainWorkerOptions(k, s.Name, p.Path)
	}
	if problem == "" {
		problem = m.tmuxRefusalFor(opts.Program)
	}
	if problem != "" {
		return nil, problem
	}
	if s.Auto && (k.IsOpenCode() || programs.ByProgram(opts.Program).IsOpenCode()) {
		return nil, "An OpenCode worker waits for the owner's y; it never starts by itself"
	}
	workerModelEffort(&opts, s.Model, s.Effort)
	identity := ""
	if opts.PromptFile != "" {
		data, err := os.ReadFile(opts.PromptFile)
		if err != nil {
			return nil, "Could not read the identity's prompt file: " + common.CleanLine(err.Error(), 80)
		}
		identity = string(data)
	}
	if body, loads := m.loadsLeadPrompt(role.Name); hasRole && loads {
		identity = body
	}
	path, err := ws.WriteWorkerPrompt(p.ID, s.Name, identity, s.Parent, s.Task)
	if err != nil {
		return nil, "Could not write the worker's prompt file: " + common.CleanLine(err.Error(), 80)
	}
	opts.PromptFile = path
	first, cut, problem := takeCodexPrompt(&opts)
	if problem != "" {
		return nil, problem
	}
	m.agents.StartingAgent = true
	id, attempt := s.RequestID, s.Attempt
	started := &WorkerStarted{Parent: s.Parent, Task: s.Task, Kickoff: !programs.ByProgram(opts.Program).FirstPromptIsTurn()}
	start := m.startAgentAt(opts, p.ID, first, cut, role.Name, startPos{workerOf: s.Parent, request: id, attempt: attempt, worker: started}, &worktreeStart{repoDir: p.Path, title: s.Name, parent: s.Parent})
	return func() tea.Msg {
		msg, _ := start().(AgentStartedMsg)
		msg.SpecialistRequest, msg.SpecialistAttempt, msg.Worker = id, attempt, started
		return msg
	}, ""
}

func plainWorkerOptions(k programs.Kind, name, dir string) tmuxdesk.StartOptions {
	return tmuxdesk.StartOptions{Program: k.Program, Name: name, Dir: dir, Sandbox: k.Launch().AskSandbox, NameAsSession: !k.IsCodex() && !k.IsOpenCode() && !k.Limited()}
}

func workerModelEffort(opts *tmuxdesk.StartOptions, model, effort string) {
	if model != "" {
		opts.Model = model
	}
	if effort == "" {
		return
	}
	k := programs.ByProgram(opts.Program)
	if k.IsClaudeCode() {
		opts.Args = tmuxdesk.WithClaudeEffort(opts.Args, effort)
		return
	}
	opts.Effort = effort
}

func startInOwnWorktree(ctx context.Context, g gitOps, start starter, projectID string, wt worktreeStart, opts tmuxdesk.StartOptions) (*WorktreeMade, tmuxdesk.Started, error) {
	base, err := claudecode.CurrentBranch(ctx, wt.repoDir)
	if err != nil {
		return nil, tmuxdesk.Started{}, tmuxdesk.NothingStarted(err)
	}
	slug, err := g.UniqueSlug(ctx, wt.repoDir, projectID, wordSlug(wt.title, 40))
	if err != nil {
		return nil, tmuxdesk.Started{}, tmuxdesk.NothingStarted(err)
	}
	path, branch, st, err := startInWorktree(ctx, g, start, wt.repoDir, projectID, slug, base, opts)
	if err != nil {
		return nil, st, err
	}
	return &WorktreeMade{Path: path, Branch: branch, Base: base, Title: wt.title, Pane: st.Pane, PID: st.PID, ParentName: wt.parent}, st, nil
}

func agentNodeNamed(t *tree.Manager, name string) *tree.Node {
	for _, n := range ui.AllNodes(t) {
		if n.Type == tree.NodeAgent && n.Process.TmuxSession != "" && workspace.SameAgentName(n.Process.TmuxSession, name) {
			return n
		}
	}
	return nil
}

func (m *State) finishWorker(msg AgentStartedMsg) tea.Cmd {
	ws := m.host.Workspace()
	now := m.QuietNow(time.Time{})
	project := common.CleanLine(m.projectNameOf(msg.ProjectID), 30)
	w := *msg.Worker
	pane, pid := msg.Pane, msg.PID
	if msg.Wt != nil && pane == "" {
		pane, pid = msg.Wt.Pane, msg.Wt.PID
	}
	return func() tea.Msg {
		if msg.Err != nil && msg.late {
			return SpecialistMarkedMsg{ProjectID: msg.ProjectID, Name: msg.Name}
		}
		if msg.Err != nil {
			_, _ = ws.AbandonApprove(msg.SpecialistRequest, msg.SpecialistAttempt, "the start failed: "+msg.Err.Error())
			return SpecialistMarkedMsg{ProjectID: msg.ProjectID, Name: msg.Name}
		}
		note := "Started " + common.CleanLine(msg.Name, common.MaxTitleRunes) + " as a worker of " + common.CleanLine(w.Parent, common.MaxTitleRunes) + " in " + project
		var problems []string
		if msg.Requested != "" && msg.Name != msg.Requested {
			problems = append(problems, "under the name "+common.CleanLine(msg.Name, common.MaxTitleRunes)+", NOT "+common.CleanLine(msg.Requested, common.MaxTitleRunes)+": that name was taken meanwhile")
		}
		if err := ws.AddWorker(msg.ProjectID, msg.Name, w.Parent); err != nil {
			problems = append(problems, "its parent was not recorded ("+common.CleanLine(err.Error(), 80)+")")
		}
		if err := ws.FinishApprove(msg.SpecialistRequest, msg.SpecialistAttempt, msg.Name, now); err != nil {
			problems = append(problems, "the request could not be updated ("+common.CleanLine(err.Error(), 80)+")")
		}
		if w.Kickoff {
			_ = msg.first.Going()
			err := ws.PostMail(workspace.MailMessage{ID: msg.first.keptID(), Project: msg.ProjectID, To: msg.Name, From: w.Parent, Text: workspace.WorkerTaskText(w.Parent, w.Task), At: now.UTC(), Pane: pane, PanePID: pid})
			if err != nil {
				problem := "its task was not queued as its first message (" + common.CleanLine(err.Error(), 80) + ")"
				if msg.first.stay() {
					problem += ": Arbor keeps it, and r opens it"
				}
				problems = append(problems, problem)
			} else {
				msg.first.Settle()
			}
		}
		if len(problems) > 0 {
			note += ", but " + strings.Join(problems, "; ")
		}
		note = workspace.WithRulesLeft(note, common.CleanLine(msg.Name, common.MaxTitleRunes), msg.RulesLeft)
		return SpecialistMarkedMsg{ProjectID: msg.ProjectID, Name: msg.Name, Note: note}
	}
}

func (m *State) MarkStartedWorker(projectID, name, parent string) tea.Cmd {
	ws := m.host.Workspace()
	return func() tea.Msg {
		err := ws.AddWorker(projectID, name, parent)
		return SpecialistMarkedMsg{ProjectID: projectID, Name: name, Err: err}
	}
}

func (m *State) StartBusy() bool { return m.agents.StartingAgent }

func (m *State) StartFailed() bool { return m.agents.startFailed }

func arborWorkersKey(parentKey string) string { return "arbor-workers:" + parentKey }

func (m *State) workerParentOf(r Row) (string, bool) {
	if r.Key == "" || r.Head || r.Header || r.Worker || r.WorkersGroup || r.FinishedGroup || r.Remote != nil || m.IsLead(r) || m.IsSpecialist(r) {
		return "", false
	}
	p, ok := m.agents.Projects[r.ProjectID]
	if !ok || len(p.Workers) == 0 {
		return "", false
	}
	for _, name := range []string{r.TmuxName, leadAgentName(r), r.Name} {
		if name == "" {
			continue
		}
		if parent, ok := p.WorkerParent(name); ok {
			return parent, true
		}
	}
	return "", false
}

func (m *State) openWorkersLineOf(r Row) (under string) {
	rows := m.agentRowsWith(false)
	if r.LeadKey != "" {
		if i := slices.IndexFunc(rows, func(l Row) bool { return l.Key == r.LeadKey }); i >= 0 {
			r = rows[i]
		}
	}
	l, parent, ok := m.workersLineParent(rows, r)
	if !ok {
		return ""
	}
	if m.agents.CrewOpen == nil {
		m.agents.CrewOpen = map[string]bool{}
	}
	m.agents.CrewOpen[l.Key] = true
	return parent
}

func (m *State) workersLineParent(rows []Row, r Row) (Row, string, bool) {
	parent, ok := m.workerParentOf(r)
	if !ok {
		return Row{}, "", false
	}
	for _, l := range rows {
		if _, worker := m.workerParentOf(l); worker || l.ProjectID != r.ProjectID || !m.rowCalled(l, parent) {
			continue
		}
		return l, parent, true
	}
	return Row{}, "", false
}

func (m *State) rowCalled(r Row, name string) bool {
	if r.Key == "" || r.Head || r.Header || r.Worker || r.WorkersGroup || r.FinishedGroup || r.Remote != nil {
		return false
	}
	for _, n := range []string{r.TmuxName, leadAgentName(r), r.Name} {
		if n != "" && workspace.SameAgentName(n, name) {
			return true
		}
	}
	return false
}

func (m *State) nestArborWorkers(rows []Row) []Row { return m.nestArborWorkersWith(rows, true) }

func (m *State) nestArborWorkersWith(rows []Row, honorFolds bool) []Row {
	byParent := map[string][]Row{}
	parentOf := map[string]string{}
	for _, r := range rows {
		if parent, ok := m.workerParentOf(r); ok {
			parentOf[r.Key] = parent
		}
	}
	if len(parentOf) == 0 {
		return rows
	}
	parentRow := map[string]int{}
	for i, r := range rows {
		if _, worker := parentOf[r.Key]; worker {
			continue
		}
		for _, parent := range parentOf {
			if _, done := parentRow[parent]; !done && m.rowCalled(r, parent) {
				parentRow[parent] = i
			}
		}
	}
	var kept []Row
	for _, r := range rows {
		parent, worker := parentOf[r.Key]
		if _, there := parentRow[parent]; worker && there {
			byParent[parent] = append(byParent[parent], r)
			continue
		}
		kept = append(kept, r)
	}
	if len(byParent) == 0 {
		return rows
	}
	var out []Row
	for i := 0; i < len(kept); i++ {
		r := kept[i]
		out = append(out, r)
		var parent string
		for name, at := range parentRow {
			if rows[at].Key == r.Key {
				parent = name
			}
		}
		workers := byParent[parent]
		if parent == "" || len(workers) == 0 {
			continue
		}
		for i+1 < len(kept) && kept[i+1].LeadKey == r.Key && (kept[i+1].Worker || kept[i+1].WorkersGroup || kept[i+1].FinishedGroup) {
			i++
			out = append(out, kept[i])
		}
		out = append(out, m.arborWorkerRows(r, workers, honorFolds)...)
	}
	return out
}

func (m *State) arborWorkerRows(parent Row, workers []Row, honorFolds bool) []Row {
	key := arborWorkersKey(parent.Key)
	indent := parent.Indent + "  "
	if m.agents.openAll || !honorFolds {
		out := make([]Row, 0, len(workers))
		for _, w := range workers {
			w.Indent = indent + w.Indent
			out = append(out, w)
		}
		return out
	}
	open := m.agents.CrewOpen[parent.Key]
	mark := MarkFolded
	if open {
		mark = MarkOpen
	}
	needs := 0
	for _, w := range workers {
		if w.NeedsYou() {
			needs++
		}
	}
	text := common.Plural(len(workers), "Arbor worker")
	if needs > 0 {
		text += " · " + strconv.Itoa(needs) + " needs you"
	}
	line := Row{
		Key: key, WorkersGroup: true, Rank: RankOther, LeadKey: parent.Key, ProjectID: parent.ProjectID,
		AgentRow: ui.AgentRow{Name: mark + " " + text, Indent: parent.Indent + "  ↳ ", Dim: needs == 0},
	}
	if parent.Session != nil {
		line.LeadID = parent.Session.ID
	}
	out := []Row{line}
	if open {
		for _, w := range workers {
			w.Indent = indent + "  " + w.Indent
			out = append(out, w)
		}
	}
	return out
}

func (m *State) anyWorkerLinks() bool {
	for _, p := range m.agents.Projects {
		if len(p.Workers) > 0 {
			return true
		}
	}
	return false
}

func (m *State) forgetGoneWorkerLinks(live map[string]bool, at time.Time) {
	if m.readOnly || live == nil || !m.anyWorkerLinks() {
		return
	}
	gone := func(name string) bool {
		for s, on := range live {
			if on && workspace.SameAgentName(s, name) {
				return false
			}
		}
		return !m.nameClaimed(name, tracking.NameHolder{})
	}
	err := m.host.Workspace().ForgetWorkerLinks(func(p workspace.Project, l workspace.WorkerLink) bool {
		if l.At.After(at) {
			return false
		}
		return gone(l.Name) || !p.CanHaveWorkers(l.Parent) && gone(l.Parent)
	})
	if err != nil {
		m.host.SetNotice("Could not update the workers' parents in projects.json: " + common.CleanLine(err.Error(), 100))
	}
}
