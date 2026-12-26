package agentsview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const BackgroundWords = "in the background"

type BackgroundRun struct {
	Job   string
	Conv  string
	State claudecode.State
	PID   int
}

type wentOnCache struct {
	mu   sync.Mutex
	seen map[string]claudecode.Went
}

var wentOn = new(wentOnCache)

func (c *wentOnCache) read(home, cwd, conv string) (next string, here bool) {
	dirs := claudeSessionDirs(home, cwd)
	if len(dirs) == 0 || !safeSessionID(conv) {
		return "", false
	}
	return c.file(filepath.Join(sessionDirHolding(dirs, conv), conv+".jsonl"))
}

func (c *wentOnCache) moved(home string, pane claudecode.Card, conv string) (next string, moved bool) {
	if pane.ParkedJob == "" || pane.Status == "busy" {
		return "", false
	}
	next, _ = c.read(home, pane.Cwd, pane.SessionID)
	return next, next != "" && (next == conv || strings.HasPrefix(next, pane.ParkedJob))
}

func (c *wentOnCache) file(path string) (next string, here bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil {
		c.seen = map[string]claudecode.Went{}
	}
	w := c.seen[path].Read(path)
	c.seen[path] = w
	return w.Next, w.Here
}

type recordedConv struct{ conv, dir string }

func (m *State) parkedSetup() (ours map[int]bool, convs []recordedConv) {
	ours = startedPIDs(m.agents.Started)
	for _, p := range m.host.ProjectTrees() {
		for _, n := range p.Tree.State().Nodes {
			if n.Type != tree.NodeAgent || !programs.ByRuntime(n.AgentRuntime).MovesToBackground() || n.Status == tree.StatusFolded || n.Status == tree.StatusKilled {
				continue
			}
			for _, pid := range []int{n.Process.TmuxPID, n.Process.AgentPID, n.Process.ClaudePID} {
				if pid > 1 && !n.Paused && !n.StoppedByRestart {
					ours[pid] = true
				}
			}
			dir := n.ClaudeCwd
			if dir == "" {
				dir = n.WorktreePath
			}
			if n.ResumeID != "" {
				convs = append(convs, recordedConv{n.ResumeID, dir})
			}
		}
	}
	return ours, convs
}

func backgroundCard(all map[int]claudecode.Card, job string) (claudecode.Card, bool) {
	for _, c := range all {
		if c.Runs(job) {
			return c, true
		}
	}
	return claudecode.Card{}, false
}

func backgroundRuns(background []claudecode.Session, all map[int]claudecode.Card, convs []recordedConv, home string, seen *wentOnCache) map[string]BackgroundRun {
	runs := map[string]BackgroundRun{}
	for _, b := range background {
		if b.PID > 1 && b.SessionID != "" {
			state, _ := backgroundState(&b, all[b.PID].Status)
			runs[b.SessionID] = BackgroundRun{Job: b.ID, Conv: b.SessionID, State: state, PID: b.PID}
		}
	}
	for pid, c := range all {
		if _, listed := runs[c.SessionID]; listed || !c.Background() {
			continue
		}
		state, _ := claudecode.CardState(c.Status)
		runs[c.SessionID] = BackgroundRun{Job: c.JobID, Conv: c.SessionID, State: state, PID: pid}
	}
	if len(runs) == 0 {
		return runs
	}
	for _, r := range convs {
		if _, ok := runs[r.conv]; ok {
			continue
		}
		if next, _ := seen.read(home, r.dir, r.conv); next != "" {
			if run, ok := runs[next]; ok {
				runs[r.conv] = run
			}
		}
	}
	return runs
}

func backgroundState(listed *claudecode.Session, card string) (state claudecode.State, reason string) {
	state = claudecode.StateIdle
	if listed != nil {
		state, reason = claudecode.AtRest(listed.State), listed.Reason
	}
	now, known := claudecode.CardState(card)
	if known && now != state && (listed == nil || now == claudecode.StateWorking || now == claudecode.StateNeedsYou) {
		return now, ""
	}
	return state, reason
}

func followParked(home string, sessions, background []claudecode.Session, all map[int]claudecode.Card, ours map[int]bool, seen *wentOnCache) []claudecode.Session {
	var pids []int
	for pid, c := range all {
		if c.Interactive() && c.ParkedJob != "" {
			pids = append(pids, pid)
		}
	}
	slices.Sort(pids)
	for _, pid := range pids {
		c := all[pid]
		at := slices.IndexFunc(sessions, func(s claudecode.Session) bool { return s.PID == pid })
		if at < 0 && !ours[pid] {
			continue
		}
		s := claudecode.Session{SessionID: c.SessionID, Kind: claudecode.KindInteractive, PID: pid, Started: c.Started, Cwd: c.Cwd, Name: c.Name}
		s.State, _ = backgroundState(nil, c.Status)
		if at >= 0 {
			s = sessions[at]
		}
		run, runs := backgroundCard(all, c.ParkedJob)
		var listed *claudecode.Session
		if i := slices.IndexFunc(background, func(b claudecode.Session) bool { return b.ID == c.ParkedJob }); i >= 0 {
			listed = &background[i]
		}
		conv, cwd := run.SessionID, run.Cwd
		if listed != nil {
			conv, cwd = firstText(listed.SessionID, conv), firstText(listed.Cwd, cwd)
		}
		next, moved := seen.moved(home, c, conv)
		if !moved {
			if runs || listed != nil && listed.PID > 1 {
				s.AlsoRuns = c.ParkedJob
			}
			if s.SessionID != c.SessionID {
				s.SessionID, s.ID = c.SessionID, ""
			}
			if at >= 0 {
				sessions[at] = s
			} else {
				sessions = append(sessions, s)
			}
			continue
		}
		s.Parked = claudecode.Parked{Job: c.ParkedJob}
		if runs {
			s.Parked.PID = run.PID
			s.Name = firstText(run.Name, s.Name)
			c.Status = run.Status
			delete(all, run.PID)
		}
		if listed != nil {
			s.Name = firstText(listed.Name, s.Name)
			if listed.PID > 1 {
				s.Parked.PID = listed.PID
			}
		}
		if runs || listed != nil {
			s.State, s.Reason = backgroundState(listed, run.Status)
		}
		if conv == "" && transcriptIn(home, c.Cwd, next) {
			conv = next
		}
		conv = firstText(conv, c.SessionID)
		if cwd != "" && !transcriptIn(home, c.Cwd, conv) && transcriptIn(home, cwd, conv) {
			s.Cwd = cwd
		} else {
			s.Cwd = firstText(c.Cwd, s.Cwd)
		}
		if s.SessionID != conv {
			s.SessionID, s.ID = conv, ""
		}
		c.SessionID, c.Cwd = conv, s.Cwd
		all[pid] = c
		if at >= 0 {
			sessions[at] = s
		} else {
			sessions = append(sessions, s)
		}
	}
	return sessions
}

func transcriptIn(home, cwd, conv string) bool {
	dirs := claudeSessionDirs(home, cwd)
	if len(dirs) == 0 || !safeSessionID(conv) {
		return false
	}
	_, err := os.Stat(filepath.Join(sessionDirHolding(dirs, conv), conv+".jsonl"))
	return err == nil
}

func notParked(sessions []claudecode.Session) []claudecode.Session {
	return slices.DeleteFunc(slices.Clone(sessions), func(s claudecode.Session) bool { return s.Parked.Job != "" })
}

func (m *State) backgroundRunOf(n *tree.Node) (BackgroundRun, bool) {
	if n == nil || n.ResumeID == "" || !programs.ByRuntime(n.AgentRuntime).MovesToBackground() {
		return BackgroundRun{}, false
	}
	run, ok := m.agents.Behind[n.ResumeID]
	return run, ok
}

func (m *State) BackgroundOnly(n *tree.Node) string {
	run, ok := m.backgroundRunOf(n)
	if !ok {
		return ""
	}
	return behindWhy(run.Job)
}

func behindWhy(job string) string {
	stop := "claude agents shows it"
	if job != "" {
		stop = "claude stop " + job + " in a shell ends it and keeps the conversation"
	}
	return "it still runs in the background of Claude Code, with no terminal here; " + stop + ", then w brings it back"
}

func (m *State) markBehind(p ProjectTree, rows []Row) {
	for i := range rows {
		if rows[i].State != "paused" && rows[i].State != StoppedByRestartWords {
			continue
		}
		if run, ok := m.backgroundRunOf(p.Tree.Get(rows[i].NodeID)); ok {
			rows[i].Behind = run
			rows[i].State = BackgroundWords
			if words := common.ClaudeStateWords(string(run.State)); run.State != claudecode.StateUnknown && words != "" {
				rows[i].State += ", " + words
			}
		}
	}
}

func (r Row) InBackground() bool { return r.Behind.Conv != "" }

func (m *State) runsBehind(pid int) string {
	dir, _ := m.cardOps()
	if c, err := claudecode.ReadCard(dir, pid); err == nil && c.Background() {
		return behindWhy(c.JobID)
	}
	return ""
}

func lookElsewhere(ctx context.Context, desk *tmuxdesk.Desk, sessions []claudecode.Session, panes map[string]string, outside map[string]OutsideSession) {
	if desk == nil {
		return
	}
	for i := range sessions {
		s := &sessions[i]
		if s.Parked.Job == "" && s.AlsoRuns == "" {
			continue
		}
		pane := firstText(panes[s.ID], outside[s.ID].Pane)
		if pane == "" {
			continue
		}
		if err := desk.ShowsConversation(ctx, tmuxdesk.Target{PaneID: pane, PID: s.PID}); parkedRefusal(err) != "" {
			s.Parked.Elsewhere = err
		}
	}
}

type LookedElsewhere map[string]error

func (m *State) LookElsewhereAgain(of func(RestartRow) bool) func() LookedElsewhere {
	panes := map[string]tmuxdesk.Target{}
	for _, r := range m.RestartRows() {
		if r.Elsewhere != nil && of(r) {
			panes[r.ListID] = tmuxdesk.Target{PaneID: r.Pane, PID: r.PID}
		}
	}
	desk, ctx := m.desk, m.agents.Ctx
	if len(panes) == 0 || desk == nil || !desk.Available() || ctx == nil {
		return nil
	}
	return func() LookedElsewhere {
		looked := LookedElsewhere{}
		for id, t := range panes {
			if err := desk.ShowsConversation(ctx, t); err == nil || parkedRefusal(err) != "" {
				looked[id] = err
			}
		}
		return looked
	}
}

func (m *State) SetElsewhere(looked LookedElsewhere) {
	for i := range m.agents.Sessions {
		if err, ok := looked[m.agents.Sessions[i].ID]; ok {
			m.agents.Sessions[i].Parked.Elsewhere = err
		}
	}
}

const (
	elsewhereList  = "its pane shows Claude Code's list of agents, not its conversation"
	elsewhereOther = "Claude Code moved its conversation to the background, and its pane may show another one"
)

func ElsewhereWhy(err error) string {
	switch {
	case errors.Is(err, tmuxdesk.ErrAgentView):
		return elsewhereList + "; press Enter on it, open the conversation there, then :close again"
	case errors.Is(err, tmuxdesk.ErrOtherOnPane):
		return elsewhereOther + "; press Enter on it and open its conversation there, then :close again"
	}
	return ""
}

func questionElsewhere(row Row) string {
	if row.Session == nil || treeState(row) != string(claudecode.StateNeedsYou) {
		return ""
	}
	switch err := row.Session.Parked.Elsewhere; {
	case errors.Is(err, tmuxdesk.ErrAgentView):
		return "Its question is in its conversation, and its pane shows Claude Code's list of agents; press Enter here, open the conversation there, then answer it"
	case errors.Is(err, tmuxdesk.ErrOtherOnPane):
		return "Its question is in its conversation, which Claude Code moved to the background; press Enter here, open the conversation there, then answer it"
	}
	return ""
}

func parkedRefusal(err error) string {
	switch {
	case errors.Is(err, tmuxdesk.ErrAgentView):
		return "Nothing was typed: the agent's pane shows Claude Code's list of agents; press Enter here, open the conversation there, then try again"
	case errors.Is(err, tmuxdesk.ErrOtherOnPane):
		return "Nothing was typed: Claude Code moved this conversation to the background, and its pane may show another one; press Enter here and look"
	}
	return ""
}

type parking struct{ m *State }

func (m *State) GuardParked(d *tmuxdesk.Desk) {
	if d != nil {
		d.Parking = parking{m}
	}
}

func (p parking) card(pid int) (claudecode.Card, string, claudecode.ProcStartFunc, bool) {
	dir, ps := p.m.cardOps()
	if ps == nil {
		ps = claudecode.PSStart
	}
	if dir == "" {
		return claudecode.Card{}, dir, ps, false
	}
	c, err := claudecode.ReadCard(dir, pid)
	if err != nil || c.ParkedJob == "" || !c.IsLive(ps) {
		return claudecode.Card{}, dir, ps, false
	}
	return c, dir, ps, true
}

func parkedProcess(dir, job string, ps claudecode.ProcStartFunc) (claudecode.Card, bool) {
	for _, c := range claudecode.ReadCards(dir) {
		if c.Runs(job) && c.IsLive(ps) {
			return c, true
		}
	}
	return claudecode.Card{}, false
}

func (p parking) Parked(pid int) (name string, parked bool) {
	c, dir, ps, ok := p.card(pid)
	if !ok {
		return "", false
	}
	run, runs := parkedProcess(dir, c.ParkedJob, ps)
	moved := p.moved(c, run)
	name = c.Name
	if moved && run.Name != "" {
		name = run.Name
	}
	return name, moved || runs
}

func (p parking) conversation(c claudecode.Card) string {
	if c.ParkedJob == "" {
		return c.SessionID
	}
	dir, ps := p.m.cardOps()
	if ps == nil {
		ps = claudecode.PSStart
	}
	run, _ := parkedProcess(dir, c.ParkedJob, ps)
	next, moved := wentOn.moved(p.m.host.UserHome(), c, run.SessionID)
	if !moved {
		return c.SessionID
	}
	return firstText(run.SessionID, next)
}

func (m *State) followHeld(e workspace.HeldMessage, row Row) workspace.HeldMessage {
	if row.Session != nil && m.fromAgent(e) {
		e.Conversation = row.Session.SessionID
	}
	if row.Session == nil || row.Session.Parked.Job == "" || e.Conversation == row.Session.SessionID {
		return e
	}
	if next, _ := wentOn.read(m.host.UserHome(), row.Session.Cwd, e.Conversation); next == row.Session.SessionID {
		e.Conversation = next
	}
	return e
}

func (p parking) othersIn(pid int) error {
	dir, ps := p.m.cardOps()
	if ps == nil {
		ps = claudecode.PSStart
	}
	if dir == "" {
		return nil
	}
	own, _ := claudecode.ReadCard(dir, pid)
	names, pids := map[int]string{}, []int(nil)
	for _, c := range claudecode.ReadCards(dir) {
		if c.Background() && !c.Runs(own.ParkedJob) && c.IsLive(ps) {
			names[c.PID] = firstText(common.CleanLine(c.Name, 30), c.JobID)
			pids = append(pids, c.PID)
		}
	}
	if len(pids) == 0 {
		return nil
	}
	ending, err := claudecode.EndWith(pid, pids, tmuxdesk.IsClaudeDaemon)
	if err != nil {
		return errors.New("Arbor could not read which background conversations of Claude Code would end with it; try again")
	}
	if len(ending) == 0 {
		return nil
	}
	shown := names[ending[0]]
	if len(ending) > 1 {
		shown += " and " + strconv.Itoa(len(ending)-1) + " more"
	}
	return errors.New("Claude Code runs the background conversation of " + shown + " inside this agent's terminal, so it would end too; end or move that one first")
}

func (p parking) moved(c, run claudecode.Card) bool {
	_, moved := wentOn.moved(p.m.host.UserHome(), c, run.SessionID)
	return moved
}

func (p parking) End(ctx context.Context, pid int) error {
	if err := p.othersIn(pid); err != nil {
		return err
	}
	c, dir, ps, ok := p.card(pid)
	if !ok {
		return nil
	}
	run, runs := parkedProcess(dir, c.ParkedJob, ps)
	if !p.moved(c, run) {
		if !runs && p.m.claude != nil && p.m.claude.Available() {
			runs, _ = p.m.claude.BackgroundRuns(ctx, c.ParkedJob)
		}
		if !runs {
			return nil
		}
		return errors.New("its conversation went on in its pane and also runs in the background; claude stop " + c.ParkedJob + " in a shell ends that one and keeps it, then try again")
	}
	var err error
	if p.m.claude == nil || !p.m.claude.Available() {
		err = claudecode.ErrNotInstalled
	} else {
		err = p.m.claude.StopBackground(ctx, c.ParkedJob, ps)
	}
	if _, still := parkedProcess(dir, c.ParkedJob, ps); err == nil && still {
		err = errors.New("it still runs")
	} else if !runs && (errors.Is(err, claudecode.ErrBackgroundUnread) || errors.Is(err, claudecode.ErrNotInstalled)) {
		err = nil
	}
	if err == nil {
		return nil
	}
	return errors.New("claude stop " + c.ParkedJob + " did not end its conversation in the background (" +
		strings.TrimSuffix(common.CleanLine(err.Error(), 60), ".") + "); run that in a shell, then try again")
}

func (m *State) parkedReader(pid int) (func() ([]string, error), bool) {
	c, dir, ps, ok := parking{m}.card(pid)
	if !ok {
		return nil, false
	}
	return func() ([]string, error) {
		names, err := backgroundCommandsOf(pid)
		if err != nil {
			return nil, err
		}
		run, ok := parkedProcess(dir, c.ParkedJob, ps)
		switch {
		case ok && !parking{m}.moved(c, run):
			names = append(names, "its copy in the background: claude stop "+c.ParkedJob+" ends it")
		case ok:
			under, err := backgroundCommandsOf(run.PID)
			if err != nil {
				return nil, err
			}
			names = append(names, under...)
		}
		return names, nil
	}, true
}

func (m *State) IsParked(pid int) bool {
	_, _, _, ok := parking{m}.card(pid)
	return ok
}
