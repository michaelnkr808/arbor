package agentsview

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func EnableHelpers(ctx context.Context, ws *workspace.Workspace, userHome string) {
	tmuxdesk.HelpersFor = func(program string) ([]workspace.HelperWorker, []workspace.HelperLeft) {
		return ws.HelperWorkers(program, userHome)
	}
	home, err := filepath.Abs(ws.Home())
	if err != nil {
		return
	}
	folder := filepath.Join(home, "helpers")
	tmuxdesk.HelpersDir = folder
	tmuxdesk.HelperFits, tmuxdesk.LoadHelperModels = helperFits, loadHelperModels
	tmuxdesk.HelperModelOf, tmuxdesk.HelperListOld = helperModelOf, helperListOld
	go func() {
		if ctx.Err() != nil {
			return
		}
		if commands, err := processCommands(); err == nil {
			tmuxdesk.PruneHelpers(folder, commands, time.Now())
		}
	}()
}

const (
	helperModelsWait  = 8 * time.Second
	helperModelsAgain = 10 * time.Minute
)

type helperList struct {
	res modellist.Result
	bad bool
	at  time.Time
}

var lastRead = modellist.LastRead

var helperLists struct {
	sync.Mutex
	by map[string]helperList
}

func lastHelperList(k programs.Kind) (helperList, bool) {
	helperLists.Lock()
	defer helperLists.Unlock()
	l, ok := helperLists.by[k.ID]
	if good, read := lastRead(k); read && good.At.After(l.at) {
		return helperList{res: good, at: good.At}, true
	}
	return l, ok
}

func loadHelperModels(program string) {
	k := programs.ByID(program)
	res, known := knownModels(k)
	if !known || res.Builtin {
		if last, ok := lastHelperList(k); ok && (last.bad || last.res.Builtin) && time.Since(last.at) < helperModelsAgain {
			return
		}
	}
	var err error
	if !known {
		ctx, cancel := context.WithTimeout(context.Background(), helperModelsWait)
		defer cancel()
		res, err = listModels(ctx, k)
	}
	helperLists.Lock()
	defer helperLists.Unlock()
	if helperLists.by == nil {
		helperLists.by = map[string]helperList{}
	}
	helperLists.by[k.ID] = helperList{res, err != nil || len(res.Models) == 0, time.Now()}
}

func helperModels(k programs.Kind) (l helperList, read bool) {
	if res, known := knownModels(k); known {
		return helperList{res: res}, true
	}
	return lastHelperList(k)
}

func helperModel(l helperList, name string) (modellist.Model, bool) {
	return catalogModel(listedModels{state: fetchDone, models: slices.Concat(l.res.Models, l.res.Unlisted)}, name)
}

func helperModelOf(program, model string) tmuxdesk.HelperModel {
	l, _ := helperModels(programs.ByID(program))
	m, listed := helperModel(l, model)
	base := model
	if _, name, ok := strings.Cut(model, "/"); ok && !strings.Contains(name, "/") {
		base = name
	}
	return tmuxdesk.HelperModel{
		Listed: listed, Missing: !listed && !l.bad && !l.res.Builtin && len(l.res.Models) > 0, Usual: m.DefaultEffort,
		Checked: slices.ContainsFunc(slices.Concat(l.res.Models, l.res.Unlisted), func(m modellist.Model) bool {
			return strings.HasPrefix(model, m.Name) || strings.HasPrefix(base, m.Name)
		}),
	}
}

const asksAgain = " (it asks again in a few minutes)"

func helperListOld(program string) string {
	k := programs.ByID(program)
	if l, _ := helperModels(k); l.res.Builtin {
		return "Arbor could read only the model list built into " + k.Name + ", so it can't tell what the lead's model takes" + asksAgain
	}
	return ""
}

func helperFits(program, model, effort string) string {
	k := programs.ByID(program)
	l, read := helperModels(k)
	switch {
	case l.bad:
		return "Arbor could not read " + k.Name + "'s model list, so it can't tell whether it works" + asksAgain
	case !read || len(l.res.Models) == 0:
		return ""
	}
	level := common.CleanLine(effort, 20)
	if model == "" {
		if effort != "" && slices.ContainsFunc(l.res.Models, func(m modellist.Model) bool { return !slices.Contains(modellist.Efforts(k, m), effort) }) {
			return "not every model " + k.Name + " lists takes " + level + ", and it has no model set for " + k.Name
		}
		return ""
	}
	m, found := helperModel(l, model)
	switch {
	case !found && l.res.Builtin:
		return "the model list built into " + k.Name + ", the only one Arbor could read, doesn't have the model " + common.CleanLine(model, 60) + asksAgain
	case !found:
		return k.Name + " doesn't list the model " + common.CleanLine(model, 60)
	case effort != "" && !slices.Contains(modellist.Efforts(k, m), effort):
		return common.CleanLine(m.Shown(), 40) + " doesn't take " + level
	}
	return ""
}

func (m *State) checkHelpers(sent string) {
	notes, now := tmuxdesk.TakeHelperNotes(), time.Now()
	for _, note := range notes {
		_ = m.host.LogEvent(note)
	}
	if len(notes) > 0 {
		h := heldNote{text: common.CleanLine(notes[0], 300), more: len(notes) - 1, at: now}
		m.helperNotes = append(slices.DeleteFunc(m.helperNotes, func(o heldNote) bool { return o.text == h.text }), h)
	}
	kept := m.helperNotes[:0]
	for _, h := range m.helperNotes {
		over := now.Sub(h.at) >= helperReadTime
		if !over || sent != "" && h.agent == sent {
			m.host.SetNotice(withReasons(m.host.Notice(), h.text, h.more))
		}
		if !over || m.agents.typingFirst[h.agent] {
			kept = append(kept, h)
		}
	}
	m.helperNotes = kept
}

func (m *State) nameHelperNotes(agent string) {
	m.checkHelpers("")
	for i := range m.helperNotes {
		m.helperNotes[i].agent = firstText(m.helperNotes[i].agent, agent)
	}
}

const helperReadTime = 10 * time.Second

type heldNote struct {
	text  string
	more  int
	agent string
	at    time.Time
}

const moreInLog = " more in the daily log"

var reasonsMore = regexp.MustCompile("^; ([0-9]+)" + moreInLog)

func withReasons(notice, first string, more int) string {
	before, after, shown := strings.Cut(notice, first)
	if !shown {
		before, after = notice, ""
		if notice != "" {
			before += "; "
		}
	}
	if had := reasonsMore.FindStringSubmatch(after); had != nil {
		n, _ := strconv.Atoi(had[1])
		more, after = max(more, n), after[len(had[0]):]
	}
	if more > 0 {
		first += "; " + strconv.Itoa(more) + moreInLog
	}
	return before + first + after
}

const helperLookGap = 10 * time.Second

type workersLookedMsg struct {
	stamp   string
	list    string
	answers workspace.HelperAnswers
}

func (m *State) lookAtWorkers() tea.Cmd {
	t, ws := &m.team, m.host.Workspace()
	stamp := ws.RolesStamp()
	if m.desk == nil || t.workersLooking || stamp == t.workersStamp && (t.workers == "" || time.Since(t.workersAt) < helperLookGap) {
		return nil
	}
	roles, _, err := ws.LoadRoles()
	if err != nil {
		return nil
	}
	if len(workspace.WorkerRoles(roles)) == 0 {
		t.workersStamp, t.workers, t.helpers = stamp, "", workspace.HelperAnswers{}
		return nil
	}
	t.workersLooking = true
	desk, projects := m.desk, m.projectFolders()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		answers := workspace.NewHelperAnswers(roles, desk.HelperAnswers(ctx, projects...))
		return workersLookedMsg{stamp: stamp, answers: answers, list: workspace.WorkerList(roles, answers)}
	}
}

func (m *State) projectFolders() []string {
	var out []string
	for _, p := range m.agents.Projects {
		if filepath.IsAbs(p.Path) {
			out = append(out, p.Path)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (m *State) workerList() string {
	t, ws := &m.team, m.host.Workspace()
	if t.workers != "" || ws.RolesStamp() == t.workersStamp {
		return t.workers
	}
	roles, _, err := ws.LoadRoles()
	if err != nil {
		return ""
	}
	return workspace.WorkerList(roles, workspace.HelperAnswers{})
}

func (m *State) keepsWorkerList(projectID string) bool {
	return m.desk != nil && m.team.workers == "" && workspace.HasWorkerList(m.team.written[projectID]) && m.workerList() != ""
}

func (m *State) handleWorkersLooked(msg workersLookedMsg) {
	t := &m.team
	t.workersLooking, t.workersAt = false, time.Now()
	t.workersStamp, t.workers, t.helpers = msg.stamp, msg.list, msg.answers
}

func (m *State) HelperAnswers() workspace.HelperAnswers { return m.team.helpers }
