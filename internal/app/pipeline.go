package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/logview"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the Pipeline page (:pipeline, :status): a short status
// header (what needs you, what got done since you looked, what is doing now)
// over each project's work in flight as a block diagram, with the agents on
// each piece of work.
//
// The idea in plain words: the owner asks "where is each piece of work, and
// does any of it wait on me?" and wants to act on it from there. The page
// answers from facts Arbor already reads: which agent sits on which branch
// (Arbor's records and the crew files, via the list), the open pull requests
// the inbox reads, and, while the page is open, when each branch last had a
// commit. internal/pipeline turns those facts into boards and says who is on
// each piece of work; internal/ui/pipeline_pane.go draws one.
//
// The keys move between the pieces of work and the projects, Tab picks an
// agent on the selected work, and the list's keys act on that agent: the
// list's cursor goes to it and the list's own handler takes the key, the way
// the inbox hands keys on, and the page stays open. o opens the pull request
// in the browser, as the inbox does.
//
// Reading which branch a folder has checked out and the last commit time
// touch the disk, so they run in a command (pipelineRead), never in a draw;
// the draw uses what the last read found. While the page is open the read
// runs again every pipelineEvery; a commit time is read again at most every
// pipelineCommitEvery per work tree.

type pipeClick struct {
	aimed bool
	box   string
	row   int
}

type pipeHit struct {
	page      *ui.LightPage
	top, rows int
}

func (h pipeHit) layout() string {
	if h.page == nil {
		return "done " + strconv.Itoa(h.top) + " " + strconv.Itoa(h.rows)
	}
	return h.page.Layout()
}

// pipelineState is the page's own memory. It is never saved.
type pipelineState struct {
	hit     pipeHit
	click   pipeClick
	project string // the project shown
	held    string
	gone    string
	lights  lightsState
	said    bool // the "only shows" notice was given since the page opened
	// gen changes on every opening and closing: a tick of an older opening
	// does nothing.
	gen     int
	reading bool // a read is running
	done    bool // a read has ended: the branches are known
	// What the reads found: the branch of each folder an agent works in,
	// whether each project's folder is in a git repository, and the last
	// commit time of each work tree (and when it was read).
	branches map[string]pipeBranch
	git      map[string]pipeline.GitState
	commits  map[string]time.Time
	commitAt map[string]time.Time

	open  bool
	heads map[string]string

	box     string
	boxName string
	boxAt   int
	listOn  string
	away    bool
	left    string
	stopped bool
	anchor  string
	arrow   int
	history []workspace.HistoryRecord

	looked   map[string]time.Time
	pastDays map[string][]workspace.HistoryRecord
	shownAt  time.Time
	doneOpen bool
	doneTop  int
	doneRoom int
	needsAt  map[string]time.Time

	whole pipelineWholeState

	wordCache *tokens.Cache
	words     map[string]agentsview.WorkerSaid
	tasks     map[string]string
	branchLog *agentsview.BranchLogs
	work      map[string]*pipeline.BranchWork
	pushed    map[string]string
	atWord    map[string]atWordPR

	over bool
	look bool

	order map[string][]string
	pick  string
}

// pipeBranch is the branch a folder has checked out and its work tree's top;
// detached is true for a worktree of its own on a detached HEAD.
type pipeBranch struct {
	branch, top string
	detached    bool
}

// How often the page reads again while open, and how often one work tree's
// last commit is read. A read reads at most pipelineMaxCommits commit times.
const (
	pipelineEvery       = 5 * time.Second
	pipelineCommitEvery = time.Minute
	pipelineMaxCommits  = 40
	pipelineGitTimeout  = 10 * time.Second
)

// The page's messages: a read ended, and the time to read again came.
type (
	pipelineReadMsg struct {
		branches map[string]pipeBranch
		git      map[string]pipeline.GitState
		commits  map[string]time.Time
		heads    map[string]string
		readAt   time.Time
		history  []workspace.HistoryRecord
		histOK   bool
		past     map[string][]workspace.HistoryRecord
		needsAt  map[string]time.Time
		words    map[string]agentsview.WorkerSaid
		tasks    map[string]string
		work     map[string]*pipeline.BranchWork
	}
	pipelineTickMsg struct{ gen int }
)

// pipelineOpen starts the page on the project the list's cursor is in (the
// first project when it is in none). It reads the branches and starts the
// same pull request read Tab starts (rate limited the same way).
func (m *Model) pipelineOpen() tea.Cmd {
	m.pipe.gen++
	m.pipe.over = false
	m.pipe.open, m.pipe.said = true, false
	m.pipe.box, m.pipe.boxName, m.pipe.boxAt, m.pipe.anchor, m.pipe.left = "", "", 0, "", ""
	m.pipe.listOn, m.pipe.away = "", false
	m.pipe.doneOpen, m.pipe.doneTop = false, 0
	m.pipe.whole = pipelineWholeState{}
	m.pipe.order, m.pipe.pick = nil, ""
	m.pipe.project, m.pipe.held, m.pipe.gone = "", "", ""
	if p, ok := m.cursorProject(); ok {
		m.pipe.project = p.ID
	}
	m.pipe.looked = nil
	if m.ws != nil {
		m.pipe.looked, _ = m.ws.ReadLooked()
	}
	m.pipe.shownAt = m.oneNow()
	return tea.Batch(m.pipelineRead(), m.inboxTick(true))
}

// pipelineClosed runs when the page closes: its ticks stop.
func (m *Model) pipelineClosed() {
	m.pipelineLeaveStatus()
	m.pipe.gen++
	m.pipe.over = false
	m.pipe.open = false
	m.pipe.pick, m.pipe.held = "", ""
	m.pipe.look = false
	m.agents.LookAt("")
	if m.pipe.whole.id != "" {
		m.pipe.whole, m.pipe.doneOpen = pipelineWholeState{}, false
	}
}

const (
	listBackSuffix     = " back to the list"
	pipelineBackSuffix = " back to the Pipeline"
)

const pipelineLookedAfter = 3 * time.Second

func (m *Model) pipelineLeaveStatus() {
	shown := m.pipe.shownAt
	m.pipe.shownAt = time.Time{}
	if shown.IsZero() {
		return
	}
	if now := m.oneNow(); now.Sub(shown) >= pipelineLookedAfter {
		m.pipelineStamp(now)
	}
}

func (m *Model) pipelineStamp(at time.Time) bool {
	if m.ws == nil {
		return false
	}
	projects, _ := m.agents.PipelineFacts()
	ids := make([]string, 0, len(projects))
	for _, p := range projects {
		ids = append(ids, p.ID)
	}
	if err := m.ws.StampLooked(ids, at); err != nil {
		m.notice = "Could not remember when you looked: " + common.CleanLine(err.Error(), 120)
		return false
	}
	if m.pipe.looked == nil {
		m.pipe.looked = map[string]time.Time{}
	}
	for _, id := range ids {
		if old, ok := m.pipe.looked[id]; !ok || at.After(old) {
			m.pipe.looked[id] = at
		}
	}
	return true
}

func (m *Model) pipelineLookedFrom() time.Time {
	projects, _ := m.agents.PipelineFacts()
	var from time.Time
	for _, p := range projects {
		if at, ok := m.pipe.looked[p.ID]; ok && !at.IsZero() && (from.IsZero() || at.Before(from)) {
			from = at
		}
	}
	return from
}

func (m *Model) pipelineCountFrom() time.Time {
	from := m.pipelineLookedFrom()
	if oldest := pipeline.OldestCounted(m.oneNow()); !from.IsZero() && from.Before(oldest) {
		return oldest
	}
	return from
}

func (m *Model) pipelineKeepPastDays(past map[string][]workspace.HistoryRecord, now time.Time) {
	if m.pipe.pastDays == nil {
		m.pipe.pastDays = map[string][]workspace.HistoryRecord{}
	}
	for day, recs := range past {
		m.pipe.pastDays[day] = recs
	}
	oldest := pipeline.OldestCounted(now).Format(workspace.DayLayout)
	today := now.Format(workspace.DayLayout)
	for day := range m.pipe.pastDays {
		if day < oldest || day >= today {
			delete(m.pipe.pastDays, day)
		}
	}
}

func (m *Model) pipelineFlowDue() bool {
	res := m.inbox.PRs
	return m.pipe.open && !m.inbox.PRsPolling() && !res.At.IsZero() && !res.Flow && !res.Failed &&
		res.Note != inboxview.NoteNoGH && res.Note != inboxview.NoteNotLogged
}

// pipelineRead reads, in a command, which branch each agent's folder has
// checked out, whether each project's folder is in a git repository, and the
// last commit times that are due. It returns nil while a read runs.
func (m *Model) pipelineRead() tea.Cmd {
	if m.pipe.reading {
		return nil
	}
	m.pipe.reading = true
	projects, agents := m.agents.PipelineFacts()
	var dirs, projectDirs []string
	tops := map[string]bool{}
	for _, a := range agents {
		switch {
		case a.Resting:
		case a.Branch != "" && a.Dir != "":
			tops[a.Dir] = true // a crew worker: its worktree is the top
		case a.Dir != "":
			dirs = append(dirs, a.Dir)
		}
	}
	for _, p := range projects {
		if p.Dir != "" {
			projectDirs = append(projectDirs, p.Dir)
		}
	}
	now := m.oneNow()
	due := map[string]time.Time{}
	for top, at := range m.pipe.commitAt {
		due[top] = at
	}
	commit := m.pipelineCommitReader()
	ws := m.ws
	from := m.pipelineCountFrom()
	waiting := map[string]string{}
	for _, a := range agents {
		r := a.Row
		if a.NeedsYou && !r.Worker && r.Remote == nil && r.Session != nil && r.Session.SessionID != "" && r.Session.Cwd != "" {
			waiting[r.Key] = closeTranscript(m.userHome, r.Session.Cwd, r.Session.SessionID)
		}
	}
	transcripts := map[string]string{}
	for _, a := range agents {
		if a.Transcript != "" {
			transcripts[a.Row.Key] = a.Transcript
		}
	}
	if m.pipe.wordCache == nil {
		m.pipe.wordCache = &tokens.Cache{}
	}
	wordCache := m.pipe.wordCache
	if m.pipe.branchLog == nil {
		m.pipe.branchLog = &agentsview.BranchLogs{}
	}
	branchLog := m.pipe.branchLog
	known := map[string]bool{}
	for day := range m.pipe.pastDays {
		known[day] = true
	}
	return func() tea.Msg {
		msg := pipelineReadMsg{branches: map[string]pipeBranch{}, git: map[string]pipeline.GitState{}, commits: map[string]time.Time{}, heads: map[string]string{}, work: map[string]*pipeline.BranchWork{}, readAt: now}
		msg.words = agentsview.ReadWorkersSaid(wordCache, transcripts)
		if ws != nil {
			msg.tasks = workerTasks(ws)
			today := now.Format(workspace.DayLayout)
			if !from.IsZero() && from.Before(pipeline.StartOfDay(now)) {
				days, _ := ws.HistoryDaysFrom(from.In(now.Location()).Format(workspace.DayLayout))
				for _, day := range days {
					if day >= today || known[day] {
						continue
					}
					if recs, err := ws.ReadHistory(day); err == nil {
						if msg.past == nil {
							msg.past = map[string][]workspace.HistoryRecord{}
						}
						msg.past[day] = recs
					}
				}
			}
			recs, err := ws.ReadHistory(today)
			msg.history, msg.histOK = recs, err == nil
		}
		for key, path := range waiting {
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && !info.ModTime().After(now.Add(time.Minute)) {
				if msg.needsAt == nil {
					msg.needsAt = map[string]time.Time{}
				}
				msg.needsAt[key] = info.ModTime()
			}
		}
		for _, d := range dirs {
			b, top, detached := agentsview.BranchOf(d)
			msg.branches[d] = pipeBranch{branch: common.CleanLine(b, 200), top: top, detached: detached}
			if b != "" && top != "" {
				tops[top] = true
			}
		}
		for _, d := range projectDirs {
			if agentsview.InRepository(d) {
				msg.git[d] = pipeline.GitYes
			} else {
				msg.git[d] = pipeline.GitNo
			}
		}
		logs := map[string]bool{}
		for top := range tops {
			if h := agentsview.HeadOf(top); h != "" {
				msg.heads[top] = h
				w, path := branchLog.Read(top)
				logs[path] = true
				msg.work[top] = &pipeline.BranchWork{On: common.CleanLine(w.On, 200), Started: w.Started, Made: w.Made, Unread: w.Unread}
			}
		}
		branchLog.Keep(logs)
		n := 0
		for top := range tops {
			if at, ok := due[top]; ok && now.Sub(at) < pipelineCommitEvery {
				continue
			}
			if n >= pipelineMaxCommits {
				break
			}
			n++
			if t, ok := commit(top); ok {
				msg.commits[top] = t
			} else {
				msg.commits[top] = time.Time{} // read, nothing found: not read again before it is due
			}
		}
		return msg
	}
}

func pipelineGot(k programs.Kind, a agentsview.PipelineAgent) pipeline.TeamLine {
	var got pipeline.TeamLine
	if a.Unread != agentsview.UnreadNone && k.Lacks(programs.LastMessage) == "" {
		return got
	}
	for _, h := range a.Passes {
		if !h.Out && h.At.After(got.At) && (a.Last != "" || a.Recap != "" || h.At.After(a.Row.Since)) {
			got = pipeline.TeamLine{Text: common.CleanLine(h.Other, 60), At: h.At}
		}
	}
	return got
}

func pipelineUnread(k programs.Kind, a agentsview.PipelineAgent, wordsRead bool) string {
	switch why := k.Lacks(programs.LastMessage); {
	case why != "":
		return why
	case a.Row.Worker && !wordsRead || a.Unread == agentsview.UnreadLater:
		return "not read yet"
	case a.Unread == agentsview.UnreadLost:
		return "Arbor can't tell which " + k.Name + " conversation is this agent's"
	}
	return ""
}

func workerTasks(ws *workspace.Workspace) map[string]string {
	requests, _, _ := ws.ListRequests()
	out, when := map[string]string{}, map[string]time.Time{}
	for _, r := range requests {
		if r.Kind != workspace.RequestWorker || r.State != workspace.RequestStarted || r.Outcome == "" || r.Task == "" {
			continue
		}
		key := workerTaskKey(r.ProjectID, r.Outcome)
		if !r.Decided.Before(when[key]) {
			out[key], when[key] = r.Task, r.Decided
		}
	}
	return out
}

func workerTaskKey(projectID, name string) string { return projectID + "\x00" + name }

// pipelineCommitReader reads one work tree's last commit time with the
// hardened git of internal/gitwork (read only). Tests replace it.
var pipelineCommitTime = func(top string) (time.Time, bool) {
	g, err := gitwork.New(top)
	if err != nil {
		return time.Time{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), pipelineGitTimeout)
	defer cancel()
	t, err := g.LastCommitTime(ctx, top)
	return t, err == nil
}

func (m *Model) pipelineCommitReader() func(string) (time.Time, bool) { return pipelineCommitTime }

// pipelineUpdate takes the page's messages. The bool is false for any other.
func (m *Model) pipelineUpdate(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case pipelineReadMsg:
		p := &m.pipe
		p.reading, p.done = false, true
		p.branches, p.git, p.heads = msg.branches, msg.git, msg.heads
		if msg.histOK {
			p.history = msg.history
		}
		p.needsAt, p.words, p.tasks, p.work = msg.needsAt, msg.words, msg.tasks, msg.work
		m.pipelineKeepPastDays(msg.past, msg.readAt)
		if p.commits == nil {
			p.commits, p.commitAt = map[string]time.Time{}, map[string]time.Time{}
		}
		for top, t := range msg.commits {
			p.commits[top] = t
			p.commitAt[top] = msg.readAt
		}
		if m.one.overlay != ovPipeline {
			return nil, true
		}
		m.pipelineChoiceLeft()
		gen := p.gen
		return tea.Tick(pipelineEvery, func(time.Time) tea.Msg { return pipelineTickMsg{gen: gen} }), true
	case pipelineTickMsg:
		if msg.gen != m.pipe.gen || m.one.overlay != ovPipeline {
			return nil, true
		}
		return tea.Batch(m.pipelineRead(), m.inboxTick(false)), true
	}
	return nil, false
}

// ---- the facts and the view ----

// pipelineFacts gathers the facts from what Arbor holds: the list's projects
// and agents, the inbox's last pull request read, what the page's reads
// found.
func (m *Model) pipelineFacts() pipeline.Facts {
	projects, agents := m.agents.PipelineFacts()
	res := m.inbox.PRs
	f := pipeline.Facts{Now: m.oneNow(), Reading: !m.pipe.done, Commits: m.pipe.commits}
	switch {
	case res.At.IsZero():
		f.GH.Status = pipeline.GHNotRead
	case res.Note == inboxview.NoteNoGH:
		f.GH.Status = pipeline.GHMissing
	case res.Note == inboxview.NoteNotLogged:
		f.GH.Status = pipeline.GHNotLogged
	case res.Failed:
		f.GH.Status = pipeline.GHUnreachable
	default:
		f.GH.Status, f.GH.Note = pipeline.GHOK, common.CleanLine(res.Note, 200)
	}
	f.GH.ReadAt, f.GH.GoodAt = res.At, m.inbox.PRGoodAt()
	f.GH.Unsure, f.GH.Full = res.Unsure, res.Full
	f.FlowRead, f.MergedFull, f.MergedUnknown = res.Flow, res.MergedFull, res.MergedUnknown
	for _, mp := range res.Merged {
		f.Merged = append(f.Merged, pipeline.MergedPR{Repo: mp.Repo, Number: mp.Number, Title: common.CleanLine(mp.Title, 200),
			HeadRef: common.CleanLine(mp.HeadRef, 200), ProjectID: mp.ProjectID, MergedAt: mp.MergedAt})
	}
	repoKnown := res.Repos != nil && (f.GH.Status == pipeline.GHOK || f.GH.Status == pipeline.GHUnreachable)
	for _, p := range projects {
		git := pipeline.GitUnknown
		if g, ok := m.pipe.git[p.Dir]; ok {
			git = g
		}
		f.Projects = append(f.Projects, pipeline.Project{
			ID: p.ID, Name: common.CleanLine(p.Name, 60), Lead: common.CleanLine(p.Lead, 40), Git: git,
			Repo: res.Repos[p.ID], RepoKnown: repoKnown,
		})
	}
	for _, a := range agents {
		if a.Resting {
			continue
		}
		r := a.Row
		pa := pipeline.Agent{Key: r.Key, ProjectID: r.ProjectID, Name: common.CleanLine(r.Name, 60), Role: "agent"}
		switch {
		case r.Worker:
			pa.Role, pa.LeadKey = "worker", r.LeadKey
		case a.Lead:
			pa.Role = "lead"
		}
		listed := listedState(r)
		word, shown := listed.word, listed.shown
		if r.Worker {
			word, shown = r.State, r.State
		}
		pa.Words = common.CleanLine(shown, 30)
		switch {
		case a.NeedsYou:
			pa.State = pipeline.StateNeedsYou
		case word == "work" || listed.quiet || r.Worker && r.State == "running":
			pa.State = pipeline.StateWorking
		default:
			pa.State = pipeline.StateIdle
		}
		if a.Branch != "" {
			pa.Branch, pa.Top = common.CleanLine(a.Branch, 200), a.Dir
		} else if b, ok := m.pipe.branches[a.Dir]; ok {
			pa.Branch, pa.Top, pa.Detached = b.branch, b.top, b.detached
		}
		pa.Head = m.pipe.heads[pa.Top]
		if w := m.pipe.work[pa.Top]; w != nil && pa.Branch != "" {
			pa.Work, pa.Pushed = w, m.pipe.pushed[pipelinePushedKey(r.Key, w.On)]
		}
		pa.Program, pa.Model = oneProgramOf(r).ID, common.CleanLine(r.ShownModel, 80)
		f.Agents = append(f.Agents, pa)
		if a.Lead && a.Asks != "" {
			if prs := pipeline.NamedPRs(a.Asks); len(prs) > 0 {
				f.Questions = append(f.Questions, pipeline.LeadQuestion{ProjectID: r.ProjectID, PRs: prs})
			}
		}
		if test, ok := pipeline.HelperTask(a.Task); ok && r.Worker {
			task := common.CleanLine(a.Task, 200)
			h := pipeline.HelperFact{ProjectID: r.ProjectID, Key: r.Key, Task: task, Test: test, PRs: pipeline.NamedPRs(task)}
			for _, p := range res.PRs {
				if p.ProjectID == r.ProjectID && p.HeadRef != "" && namesBranch(task, p.HeadRef) {
					h.PRs = append(h.PRs, p.Number)
				}
			}
			f.Helpers = append(f.Helpers, h)
		}
	}
	for _, p := range res.PRs {
		f.PRs = append(f.PRs, pipeline.PR{Repo: p.Repo, Number: p.Number, Title: p.Title, URL: p.URL, HeadRef: p.HeadRef, Draft: p.Draft, ProjectID: p.ProjectID, Updated: p.Updated, Pull: p.Pull})
	}
	return f
}

type listedAs struct {
	word, shown string
	class       ui.OneClass
	quiet       bool
}

func listedState(r agentsview.Row) listedAs {
	word, class := oneStateOf(r)
	row := oneTrueState(r, ui.OneRow{State: word, Class: class})
	return listedAs{word: word, shown: row.State, class: class, quiet: row.KeepState && row.Warn}
}

func namesBranch(task, branch string) bool {
	for _, w := range strings.Fields(task) {
		if strings.Trim(w, ".,;:()'\x22") == branch {
			return true
		}
	}
	return false
}

func (m *Model) pipelineBoards() ([]pipeline.Board, pipeline.Facts) {
	facts := m.pipelineFacts()
	var needs []pipeline.Need
	for _, n := range m.pipelineNeeds() {
		needs = append(needs, pipeline.Need{Key: n.Key, ProjectID: n.ProjectID, Name: n.Name, Line: n.Line, Asked: n.Asked, When: n.When, AgentKey: n.RowKey, RequestID: n.RequestID})
	}
	flow := pipeline.BuildFlow(facts)
	m.pipelineKeepPushed(flow)
	boards := pipeline.WithNeeds(flow, needs, facts.Agents)
	return m.pipelineKeepBoards(boards, nil), facts
}

type atWordPR struct {
	project, repo string
	number        int
}

func (m *Model) flowAtWord() map[string]atWordPR {
	facts := m.pipelineFacts()
	for i := range facts.Agents {
		if facts.Agents[i].State == pipeline.StateNeedsYou {
			facts.Agents[i].State = pipeline.StateIdle
		}
	}
	out := map[string]atWordPR{}
	for _, b := range pipeline.BuildFlow(facts) {
		for _, bl := range b.Blocks {
			if bl.Block.ID != pipeline.YourWord {
				continue
			}
			for _, it := range bl.Items {
				if it.PR != nil {
					out[it.PR.URL] = atWordPR{project: it.PR.ProjectID, repo: it.PR.Repo, number: it.PR.Number}
				}
			}
		}
	}
	return out
}

func (m *Model) keepAtWord() {
	res := m.inbox.PRs
	if res.Failed || res.Note == inboxview.NoteNoGH || res.Note == inboxview.NoteNotLogged {
		return
	}
	var word map[string]atWordPR
	if res.Flow {
		word = m.flowAtWord()
	}
	open := map[string]bool{}
	for _, p := range res.PRs {
		open[p.URL] = true
	}
	merged := map[string]bool{}
	for _, p := range res.Merged {
		merged[strings.ToLower(p.Repo)+"#"+strconv.Itoa(p.Number)] = true
	}
	projects, _ := m.agents.PipelineFacts()
	exists := map[string]bool{}
	for _, p := range projects {
		exists[p.ID] = true
	}
	for url, e := range m.pipe.atWord {
		repo := strings.ToLower(e.repo)
		switch {
		case merged[repo+"#"+strconv.Itoa(e.number)], !exists[e.project]:
		case open[url]:
			if _, still := word[url]; still || !res.Flow {
				continue
			}
		case res.Unsure[repo] || res.Repos[e.project] == "":
			continue
		}
		delete(m.pipe.atWord, url)
	}
	for url, e := range word {
		if m.pipe.atWord == nil {
			m.pipe.atWord = map[string]atWordPR{}
		}
		m.pipe.atWord[url] = e
	}
}

func (m *Model) pullsAtWord() int {
	if !m.inbox.PRs.Flow {
		return len(m.pipe.atWord)
	}
	word := m.flowAtWord()
	open := map[string]bool{}
	for _, p := range m.inbox.PRs.PRs {
		open[p.URL] = true
	}
	for url, e := range m.pipe.atWord {
		if !open[url] {
			word[url] = e
		}
	}
	return len(word)
}

func pipelinePushedKey(key, on string) string { return key + "\x00" + on }

func (m *Model) pipelineKeepPushed(boards []pipeline.Board) {
	for _, b := range boards {
		for _, it := range b.Items() {
			if it.PR == nil || !it.Linked || it.PR.HeadRef == "" {
				continue
			}
			for _, a := range it.Agents {
				if a.Work == nil || a.Work.On == "" || a.Work.On == it.PR.HeadRef {
					continue
				}
				if m.pipe.pushed == nil {
					m.pipe.pushed = map[string]string{}
				}
				m.pipe.pushed[pipelinePushedKey(a.Key, a.Work.On)] = it.PR.HeadRef
			}
		}
	}
}

func (m *Model) pipelineKeepBoards(boards []pipeline.Board, needs []pipeline.StatusNeed) []pipeline.Board {
	_, agents := m.agents.PipelineFacts()
	has := map[string]bool{}
	for _, a := range agents {
		has[a.Row.ProjectID] = true
	}
	for _, n := range needs {
		has[n.ProjectID] = true
	}
	var out []pipeline.Board
	for _, b := range boards {
		if b.Elsewhere || b.Project.ID == m.pipe.held || has[b.Project.ID] || b.Flow != nil && b.Flow.Waiting > 0 {
			out = append(out, b)
		}
	}
	return out
}

func (m *Model) pipelineTeam() (team pipeline.Team, index, count int, ok bool) {
	if k := &m.pipe.lights.kept; m.pipe.lights.quick && k.team {
		return k.t, k.index, k.count, k.ok
	}
	team, index, count, ok = m.pipelineReadTeam()
	m.pipe.lights.kept.team, m.pipe.lights.kept.t, m.pipe.lights.kept.index, m.pipe.lights.kept.count, m.pipe.lights.kept.ok = true, team, index, count, ok
	return team, index, count, ok
}

func (m *Model) pipelineReadTeam() (team pipeline.Team, index, count int, ok bool) {
	boards, facts := m.pipelineBoards()
	if len(boards) == 0 {
		return pipeline.Team{}, 0, 0, false
	}
	at, found := 0, false
	for i, b := range boards {
		if b.Project.ID == m.pipe.project {
			at, found = i, true
		}
	}
	if !found && m.pipe.held != "" {
		m.pipe.box, m.pipe.boxName, m.pipe.boxAt, m.pipe.anchor, m.pipe.pick = "", "", 0, "", ""
		m.pipe.gone = common.CleanLine(boards[at].Project.Name, 60)
	}
	b := boards[at]
	m.pipe.project, m.pipe.held = b.Project.ID, b.Project.ID
	tf := m.pipelineTeamFacts(b, facts)
	if !m.keys.Settings.MovingLights() {
		tf = tf.WithoutPasses()
	}
	team = m.pipelineOrdered(pipeline.BuildTeam(tf))
	m.pipelineResolveBox(team)
	return team, at + 1, len(boards), true
}

func (m *Model) pipelineTeamFacts(b pipeline.Board, facts pipeline.Facts) pipeline.TeamFacts {
	_, agents := m.agents.PipelineFacts()
	byKey := map[string]pipeline.Agent{}
	for _, a := range facts.Agents {
		byKey[a.Key] = a
	}
	type known struct{ key, name, tmux string }
	var here []known
	for _, a := range agents {
		if a.Row.ProjectID == b.Project.ID && !a.Resting {
			here = append(here, known{a.Row.Key, a.Row.Name, a.Row.TmuxName})
		}
	}
	keyOf := func(name string) string {
		for _, k := range here {
			if workspace.SameAgentName(name, k.name) || k.tmux != "" && workspace.SameAgentName(name, k.tmux) {
				return k.key
			}
		}
		return ""
	}
	f := pipeline.TeamFacts{Board: b, Specialists: m.agents.PipelineSpecialists(b.Project.ID), Looked: m.pipe.looked[b.Project.ID], Now: m.oneNow()}
	for i, s := range f.Specialists {
		f.Specialists[i] = common.CleanLine(s, 60)
	}
	for _, a := range agents {
		pa, ok := byKey[a.Row.Key]
		if !ok || a.Row.ProjectID != b.Project.ID {
			continue
		}
		if a.ForWorkers {
			pa.State = pipeline.StateIdle
			if a.OwnWorking {
				pa.State = pipeline.StateWorking
			}
		}
		tm := pipeline.TeamMember{Agent: pa, Specialist: a.Specialist, StartedBy: a.StartedBy, Since: a.Since, Asks: common.CleanLine(a.Asks, 200), AsksAt: a.AsksAt,
			Task: common.CleanLine(a.Task, 200)}
		if words, asked := m.pipelineAsk(a.Row); words != "" {
			tm.Asks, tm.Asked = common.CleanLine(words, 200), asked
		}
		tm.Recap = pipeline.TeamLine{Text: a.Recap, At: a.RecapAt}
		tm.Last = pipeline.TeamLine{Text: a.Last, At: a.LastAt}
		if w, ok := m.pipe.words[a.Row.Key]; ok && a.Row.Worker {
			tm.Last = pipeline.TeamLine{Text: w.Text, At: w.At}
		}
		if tm.Task == "" && a.Row.TmuxName != "" {
			tm.Given = m.pipe.tasks[workerTaskKey(b.Project.ID, a.Row.TmuxName)]
		}
		tm.LastSeen, tm.Got = a.LastSeen, pipelineGot(programs.ByID(pa.Program), a)
		tm.Unread = pipelineUnread(programs.ByID(pa.Program), a, m.pipe.words != nil)
		switch {
		case a.Recap != "":
			tm.Line, tm.LineAt = common.CleanLine(a.Recap, 200), a.RecapAt
		case a.Last != "":
			tm.Line = common.CleanLine(a.Last, 200)
		case a.Handoff != "":
			tm.Line, tm.LineAt = common.CleanLine(a.Handoff, 200), a.HandoffAt
		}
		for _, h := range a.Handoffs {
			tm.Handoffs = append(tm.Handoffs, pipeline.TeamHandoff{Out: h.Out, Other: common.CleanLine(h.Other, 60), OtherKey: keyOf(h.Other),
				Text: common.CleanLine(h.Text, 160), At: h.At})
		}
		for _, h := range a.Passes {
			tm.Passes = append(tm.Passes, pipeline.TeamHandoff{Out: h.Out, Other: common.CleanLine(h.Other, 60), OtherKey: keyOf(h.Other), At: h.At})
		}
		f.Members = append(f.Members, tm)
	}
	forWorkers := map[string]bool{}
	blocked := map[string]agentsview.PipelineAgent{}
	for _, a := range agents {
		if a.ForWorkers {
			forWorkers[a.Row.Key] = true
		}
		if _, seen := blocked[a.Row.LeadKey]; a.Row.Worker && a.NeedsYou && !seen {
			blocked[a.Row.LeadKey] = a
		}
	}
	for _, n := range m.pipelineNeeds() {
		for i := range f.Members {
			if tm := &f.Members[i]; n.RowKey != "" && tm.Agent.Key == n.RowKey && tm.AsksAt.IsZero() {
				tm.AsksAt = n.When
			}
		}
		pid := n.ProjectID
		if b.Project.ID == pipeline.ElsewhereID && pid == "" {
			pid = pipeline.ElsewhereID
		}
		need := pipeline.Need{Key: n.Key, ProjectID: pid, Name: n.Name, Line: n.Line, Asked: n.Asked, When: n.When, AgentKey: n.RowKey, RequestID: n.RequestID}
		if w, ok := blocked[n.RowKey]; ok && forWorkers[n.RowKey] {
			need.AgentKey, need.Name = w.Row.Key, common.CleanLine(w.Row.Name, 60)
			if w.Asks != "" {
				need.Line = common.CleanLine(w.Asks, 200)
			}
		}
		f.Needs = append(f.Needs, need)
	}
	return f
}

func pipelineFirstBox(t pipeline.Team) string {
	for _, n := range t.Nodes {
		if n.Agent() && n.Tone == pipeline.ToneNeeds {
			return n.ID
		}
	}
	if lead, ok := t.Lead(); ok {
		return lead.ID
	}
	for _, n := range t.Nodes {
		if n.Agent() {
			return n.ID
		}
	}
	return pipeline.YouID
}

func (m *Model) pipelineResolveBox(t pipeline.Team) {
	if m.pipe.box == "" {
		m.pipe.box = pipelineFirstBox(t)
	}
	if i := t.Index(m.pipe.box); i >= 0 {
		m.pipe.boxAt, m.pipe.boxName = i, t.Nodes[i].Name
	}
}

func (m *Model) pipelineSelectedNode() (pipeline.Team, pipeline.TeamNode, bool) {
	t, _, _, ok := m.pipelineTeam()
	if !ok {
		return t, pipeline.TeamNode{}, false
	}
	n, found := t.Node(m.pipe.box)
	return t, n, found
}

func (m *Model) pipelineText(width, height int) string {
	m.pipe.hit = pipeHit{}
	if m.pipe.whole.id != "" {
		return m.pipelineWholeText(width, height)
	}
	sv := ui.PipelineStatusView{Status: m.pipelineShownStatus(), DoneOpen: m.pipe.doneOpen, DoneTop: m.pipe.doneTop}
	if m.pipe.doneOpen {
		m.pipe.doneRoom = ui.PipelineDoneRoom(width, height)
		m.pipe.hit.top, m.pipe.hit.rows = ui.PipelineDoneShown(sv, width, height)
		return strings.Join(ui.RenderPipelineDone(sv, width, height), "\n")
	}
	t, _, _, ok := m.pipelineTeam()
	if !ok {
		if projects, _ := m.agents.PipelineFacts(); len(projects) > 0 {
			return ui.PanelDim(" No project has an agent or anything waiting on you.")
		}
		return ui.PanelDim(" No project to show: add one with :project add PATH.")
	}
	v := ui.TeamView{Team: t, Selected: m.pipe.box, Picked: m.pipe.pick, Now: m.oneNow(), Status: sv.Status}
	v = m.lightsOver(v)
	if v.Page == nil {
		v.Page = &ui.LightPage{}
	}
	m.pipe.hit.page = v.Page
	return strings.Join(ui.RenderTeam(v, width, height), "\n")
}

func (m *Model) pipelineTitle() string {
	t, index, count, ok := m.pipelineTeam()
	if !ok {
		return ""
	}
	return ui.PipelineTitle(t.Project.Name, index, count)
}

func (m *Model) pipelineKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	key := msg.String()
	m.pipe.over = false
	if m.pipe.pick != "" {
		switch key {
		case "esc":
			m.pipelinePickEnd(false)
		case "enter", "s":
			m.pipelinePickEnd(true)
		default:
			m.pipelinePickAim(key)
		}
		return nil, true
	}
	if m.pipe.whole.id != "" {
		if key != "enter" {
			m.pipelineWholeKey(key)
			return nil, true
		}
		if !m.pipelineWholeLeave() {
			return nil, true
		}
	}
	if m.pipelineChoiceLeft() && key != "esc" {
		return nil, true
	}
	switch key {
	case "j", "down", "k", "up", "g", "home", "G", "end", "h", "left", "l", "right", "[", "]", "tab", "shift+tab":
		if !m.pipe.doneOpen {
			m.pipe.left = ""
		}
	case "enter", "r", "A", "w", "D", "b", "u", "P", "m", "c", "a", "R":
		if m.pipe.left != "" && !m.pipe.doneOpen {
			m.pipelineLeftNotice()
			return nil, true
		}
	}
	left := false
	m.pipelineSyncAgents()
	if m.pipe.doneOpen {
		switch key {
		case "esc", "d":
			m.pipe.doneOpen = false
			return nil, true
		case "j", "down", "k", "up", "g", "home", "G", "end":
			m.pipelineDoneKey(key)
			return nil, true
		case ".":
		default:
			m.notice = "DONE list: j k scroll, d or Esc goes back to the diagram"
			return nil, true
		}
	}
	t, _, _, _ := m.pipelineTeam()
	at := max(0, t.Index(m.pipe.box))
	pick := func(i int) {
		if len(t.Nodes) > 0 {
			n := t.Nodes[max(0, min(len(t.Nodes)-1, i))]
			m.pipe.box, m.pipe.boxName, m.pipe.boxAt = n.ID, n.Name, t.Index(n.ID)
		}
	}
	if key != "tab" && key != "shift+tab" {
		m.pipe.anchor = ""
	}
	switch key {
	case "esc":
		if m.agents.IsShown() {
			cmd, _ := m.agents.HideShown()
			return cmd, true
		}
		m.closeOverlay()
	case "d":
		m.pipe.doneOpen, m.pipe.doneTop = true, 0
	case ".":
		now := m.oneNow()
		if m.pipelineStamp(now) {
			m.pipe.shownAt = now
			m.notice = "Marked as looked at: DONE counts from " + now.Format("15:04") + " now"
		}
	case "j", "down":
		if i := t.Index(m.pipe.click.box); m.pipe.click.box != "" {
			if i >= 0 {
				pick(i)
			}
			break
		}
		pick(at + 1)
	case "k", "up":
		pick(at - 1)
	case "g", "home":
		pick(0)
	case "G", "end":
		pick(len(t.Nodes) - 1)
	case "h", "left":
		m.pipelineStepAside(t, -1)
	case "l", "right":
		m.pipelineStepAside(t, 1)
	case "[":
		m.pipelineProjectStep(-1)
	case "]":
		m.pipelineProjectStep(1)
	case "tab", "shift+tab":
		dir := 1
		if key == "shift+tab" {
			dir = -1
		}
		m.pipelineFollowArrow(t, dir)
	case "enter":
		if left {
			return nil, true
		}
		if cmd, acted := m.pipelineAct(msg, true); acted {
			return cmd, true
		}
		m.pipelineNoAgent("↵", t)
	case "o":
		return m.pipelineOpenPRFor(t), true
	case "e":
		m.pipelineExport()
	case "s":
		m.pipelinePickStart(t)
	case "0":
		m.pipelineResetLayout(t)
	case " ":
		m.pipelineWholeOpen(t)
	case "r", "A", "w", "D", "b", "u", "P", "m", "c", "a", "R":
		if left {
			return nil, true
		}
		if cmd, acted := m.pipelineAct(msg, false); acted {
			return cmd, true
		}
		m.pipelineNoAgent(key, t)
	default:
		m.pipelineOnlyShows()
	}
	return nil, true
}

func (m *Model) pipelineOnlyShows() {
	if !m.pipe.said {
		m.pipe.said = true
		m.notice = "Not a Pipeline key: j k pick a box, Tab picks an agent along an arrow, and the list's keys act on it"
	}
}

func (m *Model) pipelineNoAgent(key string, t pipeline.Team) {
	n, ok := t.Node(m.pipe.box)
	verb := key + " acts on an agent"
	if key == "↵" {
		verb = "no agent to go to"
	}
	switch {
	case !ok:
		m.notice = "Nothing selected: " + verb
	case n.Kind == pipeline.NodeStep:
		owned := map[string]bool{}
		for _, c := range t.Chips {
			if c.From != "" && !c.Back {
				owned[c.ItemID] = true
			}
		}
		for _, it := range n.Items {
			if !owned[it.ID] {
				m.notice = "Nobody is on " + common.CleanLine(it.Name(), 60) + ": " + verb
				return
			}
		}
		m.notice = common.CleanLine(n.Name, 40) + " is a step, not an agent: " + verb
	case n.Kind == pipeline.NodeYou:
		if t.Word > 0 {
			m.notice = pipeline.WordWaits(t.Word) + ": " + verb
		} else {
			m.notice = "Nothing waits on you: " + verb
		}
	case !n.Running:
		m.notice = common.CleanLine(n.Name, 60) + " is not running: start it from the list"
	default:
		m.notice = common.CleanLine(n.Name, 60) + " is not on the list any more"
	}
}

func (m *Model) pipelineStepAside(t pipeline.Team, dir int) {
	n, ok := t.Node(m.pipe.box)
	if !ok {
		return
	}
	go2 := func(id string) {
		if i := t.Index(id); i >= 0 {
			m.pipe.box, m.pipe.boxName, m.pipe.boxAt = id, t.Nodes[i].Name, i
		}
	}
	if dir < 0 {
		switch {
		case n.Kind == pipeline.NodeStep:
			steps := t.Steps()
			for i, s := range steps {
				if s.ID == n.ID && i > 0 {
					go2(steps[i-1].ID)
					return
				}
			}
			for _, c := range t.Chips {
				if c.To == n.ID && c.From != "" {
					go2(c.From)
					return
				}
			}
		case n.Owner != "":
			go2(n.Owner)
		}
		return
	}
	if n.Kind == pipeline.NodeYou {
		if lead, ok := t.Lead(); ok {
			go2(lead.ID)
			return
		}
	}
	if kids := t.Children(n.ID); len(kids) > 0 {
		go2(kids[0].ID)
		return
	}
	for _, c := range t.Chips {
		if c.From == n.ID && c.To != "" {
			go2(c.To)
			return
		}
	}
	if n.Kind == pipeline.NodeStep {
		steps := t.Steps()
		for i, s := range steps {
			if s.ID == n.ID && i+1 < len(steps) {
				go2(steps[i+1].ID)
				return
			}
		}
	}
}

func (m *Model) pipelineFollowArrow(t pipeline.Team, dir int) {
	from := m.pipe.box
	if m.pipe.anchor != "" && t.Index(m.pipe.anchor) >= 0 {
		from = m.pipe.anchor
	} else {
		m.pipe.anchor, m.pipe.arrow = from, -1
		if dir < 0 {
			m.pipe.arrow = 0
		}
	}
	ends := t.Arrows(from)
	if len(ends) == 0 {
		m.notice = "No arrow leaves " + common.CleanLine(t.Name(from), 60)
		return
	}
	m.pipe.arrow = ((m.pipe.arrow+dir)%len(ends) + len(ends)) % len(ends)
	to := ends[m.pipe.arrow]
	i := t.Index(to)
	m.pipe.box, m.pipe.boxName, m.pipe.boxAt = to, t.Nodes[i].Name, i
	what := ""
	for _, e := range t.Edges {
		if (e.From == from && e.To == to || e.From == to && e.To == from) && e.Label != "" {
			what = ": " + common.CleanLine(e.Label, 80)
			break
		}
	}
	m.notice = common.CleanLine(t.Name(from), 60) + " ── " + common.CleanLine(t.Name(to), 60) + what +
		" (" + strconv.Itoa(m.pipe.arrow+1) + " of " + strconv.Itoa(len(ends)) + ")"
	m.pipelineSyncAgents()
}

func (m *Model) pipelineProjectStep(dir int) {
	boards, _ := m.pipelineBoards()
	for i, b := range boards {
		if b.Project.ID == m.pipe.project {
			if j := i + dir; j >= 0 && j < len(boards) {
				m.pipe.project, m.pipe.box, m.pipe.boxAt = boards[j].Project.ID, "", 0
				m.pipe.held = m.pipe.project
			}
			return
		}
	}
}

func (m *Model) pipelineOpenPRFor(t pipeline.Team) tea.Cmd {
	n, ok := t.Node(m.pipe.box)
	if !ok {
		m.notice = "o opens a pull request; nothing is selected"
		return nil
	}
	it, ok := t.PRFor(n.ID)
	if !ok {
		m.notice = "o opens a pull request; " + common.CleanLine(n.Name, 60) + " has none on the diagram"
		return nil
	}
	return m.pipelineOpenPR(it)
}

// pipelineOpenPR is o: the work's pull request in the browser, from the
// address gh gave, checked the way the inbox checks it.
func (m *Model) pipelineOpenPR(it pipeline.Item) tea.Cmd {
	if it.PR == nil {
		m.notice = "o opens a pull request; " + common.CleanLine(it.Name(), 60) + " has none"
		return nil
	}
	url, repo, n := it.PR.URL, it.PR.Repo, it.PR.Number
	if !inboxview.PRURLOK(url, repo, n) {
		m.notice = "gh gave no address for that pull request"
		return nil
	}
	open := openInBrowser
	if m.inboxOpener != nil {
		open = m.inboxOpener
	}
	m.notice = "Opening " + common.CleanLine(repo, 60) + "#" + strconv.Itoa(n) + " in the browser"
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), inboxOpenTimeout)
		defer cancel()
		return inboxOpenedMsg{err: open(ctx, url)}
	}
}

func (m *Model) pipelineExport() {
	if m.ws == nil {
		m.notice = "No picture written: Arbor has no home folder here"
		return
	}
	boards, facts := m.pipelineBoards()
	if len(boards) == 0 {
		m.notice = "No picture written: there is no project to draw"
		return
	}
	now := m.oneNow()
	status := m.pipelineStatus()
	titles := false
	var lines []string
	for i, b := range boards {
		t := m.pipelineOrdered(pipeline.BuildTeam(m.pipelineTeamFacts(b, facts).WithoutPasses()))
		if i > 0 {
			lines = append(lines, "", strings.Repeat("─", pipelinePictureWidth-2), "")
		}
		if b.Flow == nil || !b.Flow.Read {
			lines = append(lines, " "+common.CleanLine(b.Project.Name, 60)+": "+pipeline.TrackNotRead)
		}
		lines = append(lines, ui.TeamPicture(ui.TeamView{Team: t, Now: now, Status: status.ForProject(b.Project.ID)}, pipelinePictureWidth)...)
		var work []string
		seen := map[string]bool{}
		add := func(it pipeline.Item, where string) {
			if it.PR != nil && it.PR.Title != "" {
				titles = true
			}
			if key := it.ID + "\x00" + where; !seen[key] {
				seen[key] = true
				work = append(work, "   "+it.Name()+" · "+where)
			}
		}
		for _, c := range t.Chips {
			where := c.Text
			if from := t.Name(c.From); from != "" {
				where += " · from " + from
			}
			if to := t.Name(c.To); to != "" {
				where += " · to " + to
			}
			add(c.Item, where)
		}
		for _, s := range t.Steps() {
			for _, it := range s.Items {
				where := "in " + s.Name
				if s.Step == pipeline.InReview && it.Block == pipeline.Working {
					where = "draft"
				}
				add(it, where)
			}
		}
		if len(work) > 0 {
			lines = append(lines, "", " Work on "+common.CleanLine(b.Project.Name, 60)+"'s diagram:")
			lines = append(lines, work...)
		}
	}
	for i := range lines {
		lines[i] = logview.MaskSecrets(lines[i])
	}
	paths, err := m.ws.WriteExport("pipeline", now, []workspace.ExportFile{
		{Ext: "svg", Data: pipeline.TextSVG(lines)},
		{Ext: "txt", Data: []byte(strings.Join(lines, "\n") + "\n")},
	})
	if err != nil {
		m.notice = "Could not write the picture: " + common.CleanLine(err.Error(), 160)
		return
	}
	name := "exports/" + common.CleanLine(filepath.Base(paths[0]), 80)
	if titles {
		m.notice = "Has PR titles, look before sharing: " + name
		return
	}
	m.notice = "Saved in Arbor's home: " + name + " and .txt"
}

const pipelinePictureWidth = 170

func (m *Model) pipelineAsk(r agentsview.Row) (line string, asked pipeline.Ask) {
	words, q := m.agents.AskOf(r)
	if !q.Read() {
		return words, asked
	}
	asked.Text, line = q.About, strings.ReplaceAll(q.About, "\n", " · ")
	if q.Choices != "" {
		asked.Text += "\n" + q.Choices
		asked.Choices = strings.Count(q.Choices, "\n") + 1
		line += " · " + strings.ReplaceAll(q.Choices, "\n", " · ")
	}
	return line, asked
}

type pipelineAsked struct {
	line  string
	asked pipeline.Ask
}

func (m *Model) pipelineAsks() map[string]pipelineAsked {
	out := map[string]pipelineAsked{}
	for _, r := range m.agents.InboxRows() {
		if line, asked := m.pipelineAsk(r); line != "" {
			out[r.Key] = pipelineAsked{line, asked}
		}
	}
	return out
}

func (m *Model) pipelineNeeds() []pipeline.StatusNeed {
	_, agents := m.agents.PipelineFacts()
	asks := m.pipelineAsks()
	blockedAt := map[string]time.Time{}
	for _, a := range agents {
		if a.NeedsYou && !a.BlockedAt.IsZero() {
			blockedAt[a.Row.Key] = a.BlockedAt
		}
	}
	clean := func(s string) string { return common.CleanLine(s, 200) }
	var out []pipeline.StatusNeed
	for _, it := range m.inboxNeeds() {
		var asked pipeline.Ask
		if a, ok := asks[it.RowKey]; ok {
			it.Line, asked = a.line, a.asked
		}
		when := it.When
		if at := m.pipe.needsAt[it.RowKey]; !at.IsZero() {
			when = at
		}
		if at, ok := blockedAt[it.RowKey]; ok {
			when = at
		}
		out = append(out, pipeline.StatusNeed{ProjectID: it.ProjectID, Project: common.CleanLine(it.Project, 40), Name: common.CleanLine(it.Title, 60), Line: clean(it.Line), Asked: asked, When: when, Key: "agent:" + it.RowKey, RowKey: it.RowKey})
	}
	for _, it := range m.inbox.Requests {
		name := it.Short
		if name == "" {
			name = it.Title
		}
		out = append(out, pipeline.StatusNeed{ProjectID: it.ProjectID, Project: common.CleanLine(it.Project, 40), Name: common.CleanLine(name, 60), Line: clean(it.Line), When: it.When, Request: true, Key: "request:" + it.RequestID, RequestID: it.RequestID})
	}
	return out
}

func (m *Model) pipelineStatus() pipeline.Status {
	projects, agents := m.agents.PipelineFacts()
	now := m.oneNow()
	f := pipeline.StatusFacts{Now: now, Looked: m.pipe.looked, Needs: m.pipelineNeeds()}
	for _, p := range projects {
		f.Projects = append(f.Projects, pipeline.Project{ID: p.ID, Name: common.CleanLine(p.Name, 60), Lead: common.CleanLine(p.Lead, 40)})
	}
	for _, a := range agents {
		r := a.Row
		ta := pipeline.TeamAgent{Key: r.Key, ProjectID: r.ProjectID, Name: common.CleanLine(r.Name, 60), Role: pipeline.RoleAgent, Needs: a.NeedsYou}
		listed := listedState(r)
		switch {
		case r.Worker:
			ta.Role, ta.OwnerKey = pipeline.RoleWorker, r.LeadKey
		case a.Lead:
			ta.Role = pipeline.RoleLead
		case a.Specialist:
			ta.Role = pipeline.RoleSpecialist
		}
		ta.Word = common.CleanLine(listed.shown, 30)
		ta.Working = !a.NeedsYou && listed.class == ui.OneWorking
		ta.Running = a.Running
		f.Agents = append(f.Agents, ta)
	}
	here := map[[2]string]bool{}
	for _, a := range agents {
		here[[2]string{a.Row.ProjectID, a.Row.Name}] = true
	}
	finished := func(h workspace.HistoryRecord) {
		how := h.HowItEnded
		if how == workspace.EndedVanished {
			if here[[2]string{h.ProjectID, h.Name}] {
				return
			}
			how = "stopped running"
		}
		f.Finished = append(f.Finished, pipeline.FinishedRun{ProjectID: h.ProjectID, Name: common.CleanLine(h.Name, 60), How: common.CleanLine(how, 20), Ended: h.Ended})
	}
	for _, day := range m.pipe.pastDays {
		for _, h := range day {
			finished(h)
		}
	}
	for _, h := range m.pipe.history {
		finished(h)
	}
	for _, r := range m.agents.PipelineReports() {
		f.Reports = append(f.Reports, pipeline.WorkerReport{ProjectID: r.ProjectID, Name: common.CleanLine(r.Name, 60), OwnerKey: r.OwnerKey, Task: common.CleanLine(r.Task, 200), Branch: r.Branch, At: r.At})
	}
	for _, a := range agents {
		for _, h := range a.Handoffs {
			from := h.Other
			if h.Out {
				from = a.Row.Name
			}
			f.Handed = append(f.Handed, pipeline.HandedResult{ProjectID: a.Row.ProjectID, From: common.CleanLine(from, 60), Text: common.CleanLine(h.Text, 160), At: h.At})
		}
	}
	facts := m.pipelineFacts()
	f.Merged, f.MergedFull = facts.Merged, facts.MergedFull
	f.Oldest = pipeline.OldestCounted(now)
	f.Boards = m.pipelineKeepBoards(pipeline.BuildFlow(facts), f.Needs)
	return pipeline.BuildStatus(f)
}

func (m *Model) pipelineShownStatus() pipeline.Status {
	k := &m.pipe.lights.kept
	if m.pipe.lights.quick && k.statused {
		return k.status
	}
	boards, _ := m.pipelineBoards()
	id := ""
	for i, b := range boards {
		if i == 0 || b.Project.ID == m.pipe.project {
			id = b.Project.ID
		}
	}
	k.status, k.statused = m.pipelineStatus().ForProject(id), true
	return k.status
}

func (m *Model) pipelineDoneKey(key string) {
	n := len(m.pipelineShownStatus().Done)
	last := max(0, n-max(1, m.pipe.doneRoom))
	switch key {
	case "j", "down":
		to := m.pipe.doneTop + 1
		if m.pipe.click.aimed {
			to = m.pipe.click.row
		}
		m.pipe.doneTop = min(last, to)
	case "k", "up":
		m.pipe.doneTop = max(0, min(last, m.pipe.doneTop)-1)
	case "g", "home":
		m.pipe.doneTop = 0
	case "G", "end":
		m.pipe.doneTop = last
	}
}

type pipeAim struct {
	key, owner, request, name string
}

func (m *Model) pipelineLeftNotice() {
	if m.pipe.stopped {
		m.notice = m.pipe.left + " stopped; pick an agent with j, k or Tab first"
		return
	}
	m.notice = m.pipe.left + " left; pick an agent with j, k or Tab first"
}

func (m *Model) pipelineAim() (pipeAim, bool) {
	if m.one.overlay != ovPipeline || m.pipe.doneOpen || m.pipe.left != "" {
		return pipeAim{}, false
	}
	_, n, ok := m.pipelineSelectedNode()
	if !ok {
		return pipeAim{}, false
	}
	if n.Kind == pipeline.NodeYou {
		if len(n.Needs) == 0 {
			return pipeAim{}, false
		}
		need := n.Needs[0]
		for _, nd := range n.Needs {
			if nd.RequestID != "" {
				need = nd
				break
			}
		}
		if need.AgentKey == "" {
			if need.RequestID != "" {
				return pipeAim{request: need.RequestID}, true
			}
			return pipeAim{}, false
		}
		owner := ""
		_, agents := m.agents.PipelineFacts()
		for _, a := range agents {
			if a.Row.Key == need.AgentKey && a.Row.Worker {
				owner = a.Row.LeadKey
			}
		}
		return pipeAim{key: need.AgentKey, owner: owner, name: need.Name}, true
	}
	if !n.Agent() || !n.Running || n.Key == "" {
		return pipeAim{}, false
	}
	return pipeAim{key: n.Key, owner: n.LeadKey, name: n.Name}, true
}

func (m *Model) pipelineAct(msg tea.KeyMsg, opens bool) (tea.Cmd, bool) {
	aim, ok := m.pipelineAim()
	if !ok {
		return nil, false
	}
	if aim.request != "" {
		if opens {
			return m.inboxOpenRequest(aim.request), true
		}
		m.notice = "That is a lead's request: ↵ shows it, and y or n answers it there"
		return nil, true
	}
	if !m.agents.PointAtPipelineAgent(aim.key, aim.owner) {
		m.notice = "That agent is not on the list any more"
		return nil, true
	}
	m.one.onPinned = false
	m.inboxClose()
	m.one.overlay = ovNone
	m.agents.LookAt("")
	_, cmd := m.routeKey(msg)
	if m.one.overlay == ovNone {
		m.one.overlay = ovPipeline
	}
	if strings.HasSuffix(m.notice, listBackSuffix) {
		m.notice = strings.TrimSuffix(m.notice, listBackSuffix) + pipelineBackSuffix
	}
	if m.tv.RestoreWaiting() && m.restoreKeySeq == m.one.keySeq {
		m.restoreFrom = m.restoreSpot()
	}
	m.pipe.over = true
	m.pipe.gen++
	return tea.Batch(cmd, m.pipelineRead()), true
}

func (m *Model) pipelineLook() {
	key := ""
	if m.one.overlay == ovPipeline && m.pipe.look {
		if key = m.pipe.whole.id; key == "" {
			aim, _ := m.pipelineAim()
			key = aim.key
		}
	}
	m.agents.LookAt(key)
}

func (m *Model) pipelineSyncAgents() {
	if aim, ok := m.pipelineAim(); ok && aim.key != "" && m.agents.PointIfListed(aim.key) {
		m.one.onPinned = false
		if aim.key == m.pipe.box {
			m.agents.CursorRow()
			m.pipe.listOn = aim.key
		}
	}
}

func (m *Model) pipelineBoxRestarting() bool {
	for _, r := range m.closeRuns() {
		switch r.phase {
		case closeStopping, closeStarting, closeGreeting:
			if r.key == m.pipe.box || r.key == m.pipe.listOn || r.label == m.pipe.boxName || closeSame(r.name, m.pipe.boxName) {
				return true
			}
		case closeNone, closeConfirm, closeTyping, closeWaiting:
		}
	}
	return false
}

func (m *Model) pipelineFollow(t pipeline.Team) bool {
	if m.pipe.listOn == "" || m.pipe.listOn != m.pipe.box {
		return false
	}
	row, ok := m.agents.CursorRow()
	if !ok {
		if !m.pipelineBoxRestarting() {
			return false
		}
		if !m.pipe.away {
			m.pipe.away = true
			name := m.pipe.boxName
			if name == "" {
				name = "The selected agent"
			}
			m.notice = common.CleanLine(name, 60) + " is starting again; its box comes back when it does"
		}
		return true
	}
	i := t.Index(row.Key)
	if row.Key == m.pipe.box || i < 0 || !t.Nodes[i].Agent() || t.Nodes[i].Name != m.pipe.boxName {
		return false
	}
	m.pipe.box, m.pipe.boxName, m.pipe.boxAt, m.pipe.listOn, m.pipe.anchor = row.Key, t.Nodes[i].Name, i, row.Key, ""
	m.pipe.away = false
	return true
}

func (m *Model) pipelineSelectionIsListRow() bool {
	aim, ok := m.pipelineAim()
	row, on := m.agents.CursorRow()
	return ok && aim.key != "" && on && row.Key == aim.key
}

func (m *Model) pipelineTakesR() bool {
	return m.one.overlay == ovPipeline && !m.pipe.doneOpen && m.pipe.pick == ""
}

func (m *Model) pipelineHints() []ui.Hint {
	k := &m.pipe.lights.kept
	if !m.pipe.lights.quick || !k.hinted {
		k.hints, k.hinted = m.pipelineReadHints(), true
	}
	return append([]ui.Hint(nil), k.hints...)
}

func (m *Model) pipelineReadHints() []ui.Hint {
	if m.pipe.whole.id != "" {
		parts := []string{"j k scroll"}
		if n, _, ok := m.pipelineWholeNode(); ok && n.Running && !m.pipe.whole.stopped {
			parts = append(parts, "↵ open agent")
		}
		return ui.Hints(parts...)
	}
	if m.pipe.doneOpen {
		return ui.Hints("j k scroll", "d Esc back to the diagram", ". mark all as seen now")
	}
	if m.pipe.pick != "" {
		return ui.Hints("j k choose the box to swap with", "↵ swap", "s swap")
	}
	aim, ok := m.pipelineAim()
	enter := "↵ open agent"
	if ok && aim.request != "" {
		enter = "↵ open request"
	}
	parts := []string{enter, "e save picture"}
	if ok && aim.key != "" {
		parts = append(parts, "r A reply")
	}
	if t, n, found := m.pipelineSelectedNode(); found {
		if _, has := t.PRFor(n.ID); has {
			o := "o open pull request"
			if t.PRGuessed(n.ID) {
				o += " ≈"
			}
			parts = append(parts, o)
		}
	}
	parts = append(parts, "Tab follow arrow", "j k next box")
	t, _, _, found := m.pipelineTeam()
	if n, on := t.Node(m.pipe.box); found && on && m.pipelineCanSwap(t, n) {
		parts = append(parts, "s swap places")
	}
	if found && len(m.pipelineOrder(t.Project.ID)) > 0 {
		parts = append(parts, "0 automatic order")
	}
	parts = append(parts, "d done list", "h l go left right", "[ ] other project")
	return ui.Hints(parts...)
}

const pipelineBarKeys = 11

func (m *Model) pipelineChoiceLeft() bool {
	if m.one.overlay != ovPipeline || m.pipe.doneOpen {
		return false
	}
	t, _, _, ok := m.pipelineTeam()
	if m.pipelineSayGone() {
		return true
	}
	if m.pipe.box == "" {
		return false
	}
	if !ok || t.Index(m.pipe.box) >= 0 {
		m.pipe.away = false
		return false
	}
	if m.pipelineFollow(t) {
		return false
	}
	m.pipe.away = false
	name := m.pipe.boxName
	if name == "" {
		name = "The selected box"
	}
	m.pipe.left, m.pipe.stopped = common.CleanLine(name, 60), false
	m.pipe.box, m.pipe.anchor = "", ""
	for i, n := range t.Nodes {
		if m.pipe.boxName != "" && n.Name == m.pipe.boxName && !n.Running && (n.Kind == pipeline.NodeLead || n.Kind == pipeline.NodeSpecialist) {
			m.pipe.box, m.pipe.boxAt, m.pipe.stopped = n.ID, i, true
			m.pipelineLeftNotice()
			return true
		}
	}
	if len(t.Nodes) > 0 {
		n := t.Nodes[max(0, min(len(t.Nodes)-1, m.pipe.boxAt))]
		m.pipe.box, m.pipe.boxName = n.ID, n.Name
	}
	m.notice = m.pipe.left + " is not on the diagram any more: pick an agent with j, k or Tab"
	return true
}

func (m *Model) pipelineSayGone() bool {
	if m.pipe.gone == "" {
		return false
	}
	m.notice = "That project is no longer on the page: " + m.pipe.gone + " is shown now"
	m.pipe.gone, m.pipe.away, m.pipe.left = "", false, ""
	return true
}

func pipelineLayoutKey(n pipeline.TeamNode) string {
	return "name:" + pipeline.NameKey(n.Name)
}

func pipelineLayoutable(projectID string) bool {
	return projectID != "" && !strings.HasPrefix(projectID, "\x00")
}

func pipelineOrderIDs(t pipeline.Team, keys []string) []string {
	ids := map[string][]string{}
	for _, n := range t.Nodes {
		if pipeline.Swappable(n) {
			k := pipelineLayoutKey(n)
			ids[k] = append(ids[k], n.ID)
		}
	}
	var out []string
	for _, k := range keys {
		out = append(out, ids[k]...)
	}
	return out
}

func (m *Model) pipelineOrdered(t pipeline.Team) pipeline.Team {
	return t.Ordered(pipelineOrderIDs(t, m.pipelineOrder(t.Project.ID)))
}

func (m *Model) pipelineCanSwap(t pipeline.Team, n pipeline.TeamNode) bool {
	return pipeline.Swappable(n) && len(t.Group(n.ID)) > 1 && m.ws != nil && pipelineLayoutable(t.Project.ID)
}

func (m *Model) pipelineOrder(projectID string) []string {
	if got, ok := m.pipe.order[projectID]; ok {
		return got
	}
	var out []string
	if m.ws != nil && pipelineLayoutable(projectID) {
		keys, err := m.ws.ReadPipelineOrder(projectID)
		if err != nil {
			m.notice = "Could not read the saved box order: " + common.CleanLine(err.Error(), 120)
		}
		out = keys
	}
	m.pipelineCacheOrder(projectID, out)
	return out
}

func (m *Model) pipelineCacheOrder(projectID string, keys []string) {
	if m.pipe.order == nil {
		m.pipe.order = map[string][]string{}
	}
	m.pipe.order[projectID] = keys
}

func (m *Model) pipelinePickStart(t pipeline.Team) {
	n, ok := t.Node(m.pipe.box)
	switch {
	case !ok:
		m.notice = "Nothing to swap: pick a box with j or k first"
		return
	case !pipeline.Swappable(n):
		m.notice = "Only an agent under the lead or under a specialist swaps places; you, the lead and the steps stay put"
		return
	case len(t.Group(n.ID)) < 2:
		m.notice = common.CleanLine(n.Name, 60) + " has no other box beside it to swap with"
		return
	case !m.pipelineCanSwap(t, n):
		m.notice = "These boxes cannot swap: the board has no project folder to keep the order in"
		return
	}
	m.pipe.pick = n.ID
	m.notice = ""
}

func (m *Model) pipelinePicked() (pipeline.Team, pipeline.TeamNode, bool) {
	t, _, _, ok := m.pipelineTeam()
	n, found := t.Node(m.pipe.pick)
	if !ok || !found {
		m.pipe.pick = ""
		m.notice = "The box you picked up is not on the diagram any more"
		return t, n, false
	}
	return t, n, true
}

func (m *Model) pipelinePickAim(key string) {
	t, n, ok := m.pipelinePicked()
	if !ok {
		return
	}
	group := t.Group(n.ID)
	at := slices.Index(group, m.pipe.box)
	if at < 0 {
		at = slices.Index(group, n.ID)
	}
	switch key {
	case "j", "down":
		at = min(len(group)-1, at+1)
	case "k", "up":
		at = max(0, at-1)
	default:
		m.notice = ""
		return
	}
	to, _ := t.Node(group[at])
	m.pipe.box, m.pipe.boxName, m.pipe.boxAt = to.ID, to.Name, t.Index(to.ID)
	m.notice = ""
}

func (m *Model) pipelinePickEnd(swap bool) {
	t, n, ok := m.pipelinePicked()
	if !ok {
		return
	}
	name := common.CleanLine(n.Name, 60)
	to := m.pipe.box
	back := func(words string) {
		m.pipe.pick = ""
		m.pipe.box, m.pipe.boxName, m.pipe.boxAt = n.ID, n.Name, t.Index(n.ID)
		m.notice = words
	}
	if !swap {
		back("Put " + name + " back where it was")
		return
	}
	if to == n.ID || !slices.Contains(t.Group(n.ID), to) {
		back(name + " stays where it was")
		return
	}
	toName := common.CleanLine(t.Name(to), 60)
	if err := m.pipelineSaveOrder(t, n.ID, func(group []string) []string {
		a, b := slices.Index(group, n.ID), slices.Index(group, to)
		if a >= 0 && b >= 0 {
			group[a], group[b] = group[b], group[a]
		}
		return group
	}); err != nil {
		m.notice = "Could not save the swap: " + common.CleanLine(err.Error(), 120)
		return
	}
	back("Swapped " + name + " and " + toName + " · order saved · 0 puts every box back")
}

func (m *Model) pipelineSaveOrder(t pipeline.Team, member string, change func([]string) []string) error {
	keys, err := m.ws.UpdatePipelineOrder(t.Project.ID, func(old []string) []string {
		var moved []string
		in := map[string]bool{}
		for _, id := range change(t.Ordered(pipelineOrderIDs(t, old)).Group(member)) {
			if n, ok := t.Node(id); ok {
				k := pipelineLayoutKey(n)
				if !in[k] {
					in[k] = true
					moved = append(moved, k)
				}
			}
		}
		on := map[string]bool{}
		for _, n := range t.Nodes {
			if pipeline.Swappable(n) {
				on[pipelineLayoutKey(n)] = true
			}
		}
		var kept []string
		gone := 0
		for _, k := range old {
			if strings.HasPrefix(k, "name:") && !in[k] {
				kept = append(kept, k)
				if !on[k] {
					gone++
				}
			}
		}
		for over := len(kept) + len(moved) - pipelineOrderKeep; over > 0 && gone > 0; over-- {
			i := slices.IndexFunc(kept, func(k string) bool { return !on[k] })
			kept = slices.Delete(kept, i, i+1)
			gone--
		}
		return append(kept, moved...)
	})
	if err != nil {
		return err
	}
	m.pipelineCacheOrder(t.Project.ID, keys)
	return nil
}

const pipelineOrderKeep = 400

func (m *Model) pipelineResetLayout(t pipeline.Team) {
	if m.ws == nil || !pipelineLayoutable(t.Project.ID) {
		m.notice = "No box was swapped here: every box is in its automatic order"
		return
	}
	if keys, err := m.ws.ReadPipelineOrder(t.Project.ID); err == nil && len(keys) == 0 {
		m.pipelineCacheOrder(t.Project.ID, nil)
		m.notice = "No box was swapped here: every box is in its automatic order"
		return
	}
	if _, err := m.ws.UpdatePipelineOrder(t.Project.ID, func([]string) []string { return nil }); err != nil {
		m.notice = "Could not put the boxes back: " + common.CleanLine(err.Error(), 120)
		return
	}
	m.pipelineCacheOrder(t.Project.ID, nil)
	m.notice = "Every box is back in its automatic order · order saved"
}

type pipelineWholeState struct {
	id, name, project string
	kind              pipeline.NodeKind
	top, last         int
	anchor            ui.PipelineWholePlace
	anchored          bool
	anchorAt          int
	seen              pipeline.TeamNode
	note              string
	stopped           bool
}

func (m *Model) pipelineWholeOpen(t pipeline.Team) {
	const only = ": Space reads an agent's last message"
	n, ok := t.Node(m.pipe.box)
	switch {
	case !ok:
		m.notice = "Nothing selected" + only
	case n.Kind == pipeline.NodeYou:
		m.notice = "That is you, not an agent" + only
	case n.Kind == pipeline.NodeStep:
		m.notice = common.CleanLine(n.Name, 40) + " is a step, not an agent" + only
	default:
		m.pipe.whole = pipelineWholeState{id: n.ID, name: n.Name, kind: n.Kind, project: t.Project.ID}
		m.pipe.doneOpen = true
		m.notice = ""
	}
}

func (m *Model) pipelineWholeShut() {
	m.pipe.whole, m.pipe.doneOpen = pipelineWholeState{}, false
	m.notice = ""
}

func (m *Model) pipelineWholeLeave() bool {
	n, _, ok := m.pipelineWholeNode()
	if !ok {
		m.notice = common.CleanLine(m.pipe.whole.name, 60) + " is not on the diagram any more: Space or Esc goes back"
		return false
	}
	m.pipelineWholeShut()
	m.pipe.box, m.pipe.boxName = n.ID, n.Name
	return true
}

func (m *Model) pipelineWholeKey(key string) {
	w := &m.pipe.whole
	scroll := func(top int) {
		w.top, w.anchored = max(0, min(w.last, top)), false
	}
	switch key {
	case " ", "esc":
		m.pipelineWholeShut()
	case "j", "down":
		scroll(w.top + 1)
	case "k", "up":
		scroll(w.top - 1)
	case "g", "home":
		scroll(0)
	case "G", "end":
		scroll(w.last)
	default:
		m.notice = "Reading " + common.CleanLine(w.name, 60) + ": j k scroll, Space or Esc goes back to the diagram"
	}
}

func (m *Model) pipelineWholeNode() (node pipeline.TeamNode, note string, ok bool) {
	w := &m.pipe.whole
	w.stopped = false
	boards, facts := m.pipelineBoards()
	at := slices.IndexFunc(boards, func(b pipeline.Board) bool { return b.Project.ID == w.project })
	if at < 0 {
		return node, "", false
	}
	f := m.pipelineTeamFacts(boards[at], facts)
	team := pipeline.BuildTeam(f)
	node, ok = team.Node(w.id)
	if !ok || node.Name != w.name {
		i := slices.IndexFunc(team.Nodes, func(n pipeline.TeamNode) bool {
			return n.Name == w.name && n.Kind == w.kind && (w.kind == pipeline.NodeLead || w.kind == pipeline.NodeSpecialist)
		})
		if i < 0 {
			return pipeline.TeamNode{}, "", false
		}
		node = team.Nodes[i]
		w.id = node.ID
	}
	if !node.Running {
		if !w.seen.Running {
			return node, "", true
		}
		w.stopped = true
		last := w.seen
		last.ID, last.Words, last.Since, last.Got = node.ID, node.Words, time.Time{}, pipeline.TeamLine{}
		return last, w.note, true
	}
	recap := m.pipelineUncut(&f, w.id)
	node, _ = pipeline.BuildTeam(f).Node(w.id)
	w.seen, w.note = node, ui.PipelineWholeNote(node.Said, recap)
	return node, w.note, true
}

func (m *Model) pipelineUncut(f *pipeline.TeamFacts, key string) (recap string) {
	_, agents := m.agents.PipelineFacts()
	asks := map[string]string{}
	for _, a := range agents {
		asks[a.Row.Key] = a.Asks
		if a.Row.Key != key {
			continue
		}
		for i := range f.Members {
			if tm := &f.Members[i]; tm.Agent.Key == key {
				tm.Task = a.Task
				if tm.Asked.Text == "" {
					tm.Asks = a.Asks
					if words, _ := m.pipelineAsk(a.Row); words != "" {
						tm.Asks = words
					}
				}
				recap = tm.Recap.Text
			}
		}
	}
	lines := map[string]string{}
	for _, it := range m.inboxNeeds() {
		lines["agent:"+it.RowKey] = it.Line
	}
	for key, a := range m.pipelineAsks() {
		lines["agent:"+key] = a.line
	}
	for i := range f.Needs {
		n := &f.Needs[i]
		line, ok := lines[n.Key]
		if !ok {
			continue
		}
		if n.Key != "agent:"+n.AgentKey && asks[n.AgentKey] != "" {
			line = asks[n.AgentKey]
		}
		if strings.TrimSpace(line) != "" {
			n.Line = line
		}
	}
	return recap
}

func (m *Model) pipelineWholeText(width, height int) string {
	w := &m.pipe.whole
	now := m.oneNow()
	n, note, ok := m.pipelineWholeNode()
	var head, body []string
	var places []ui.PipelineWholePlace
	if ok {
		head = ui.PipelineWholeHead(now, n, width)
		body, places = ui.PipelineWholeBody(now, n, note, w.stopped, width)
	} else {
		head, body = ui.PipelineWholeGoneHead(w.name, width), ui.PipelineWholeGone(w.name, width)
	}
	room := ui.PipelineWholeRoom(height)
	w.last = max(0, len(body)-room)
	if w.anchored && ok {
		if i := ui.PipelineWholeFind(places, w.anchor); i >= 0 {
			w.top, w.anchor.No = i-w.anchorAt, places[i].No
		} else {
			w.anchored = false
		}
	}
	w.top = max(0, min(w.last, w.top))
	for i := w.top; !w.anchored && w.top > 0 && i < len(places); i++ {
		if places[i].Line != "" {
			w.anchor, w.anchorAt, w.anchored = places[i], i-w.top, true
		}
	}
	return strings.Join(ui.RenderPipelineWhole(head, body, w.top, width, height), "\n")
}
