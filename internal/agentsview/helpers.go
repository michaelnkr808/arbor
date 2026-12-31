package agentsview

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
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
	go func() {
		if ctx.Err() != nil {
			return
		}
		if commands, err := processCommands(); err == nil {
			tmuxdesk.PruneHelpers(folder, commands, time.Now())
		}
	}()
}

const helperModelsWait = 5 * time.Second

func loadHelperModels(program string) {
	ctx, cancel := context.WithTimeout(context.Background(), helperModelsWait)
	defer cancel()
	_, _ = listModels(ctx, programs.ByID(program))
}

func helperFits(program, model, effort string) string {
	k := programs.ByID(program)
	res, known := knownModels(k)
	if !known {
		return ""
	}
	ms := listedFrom(k, res, nil)
	if len(ms.models) == 0 {
		return ""
	}
	if _, listed := catalogModel(ms, model); model != "" && !listed {
		if ms.builtin {
			return ""
		}
		return k.Name + " doesn't list the model " + common.CleanLine(model, 60)
	}
	levels, _, shown, _, ok := catalogLevels(k, ms, model)
	if effort == "" || !ok {
		return ""
	}
	level := common.CleanLine(effort, 20)
	switch {
	case shown != "" && !slices.Contains(levels, effort):
		return common.CleanLine(shown, 40) + " doesn't take " + level
	case shown == "" && slices.ContainsFunc(ms.models, func(lm modellist.Model) bool { return !slices.Contains(modellist.Efforts(k, lm), effort) }):
		return "not every model " + k.Name + " lists takes " + level + ", and it has no model set for " + k.Name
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
