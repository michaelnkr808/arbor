package agentsview

import (
	"context"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type RemoteStartDone func(done bool, said string)

type remoteStartWait struct {
	done    RemoteStartDone
	project string
}

type remoteStartReadyMsg struct {
	p      *agentPicker
	name   string
	model  string
	effort string
	done   RemoteStartDone
	res    modellist.Result
	err    error
}

func (m *State) remoteTarget(key string) (startTarget, string) {
	pid, found := "", false
	if id, ok := strings.CutPrefix(key, "note:"); ok {
		pid, found = id, true
	} else {
		if at := strings.LastIndex(key, "#"); at > 0 && allDigits(key[at+1:]) {
			key = key[:at]
		}
		for _, list := range [][]Row{m.treeRows(), m.agentRowsWith(false)} {
			for _, r := range list {
				if r.Remote == nil && key != "" && r.Key == key {
					pid, found = r.ProjectID, true
					break
				}
			}
			if found {
				break
			}
		}
	}
	switch {
	case !found:
		return startTarget{}, "that row is not on the list there any more"
	case strings.HasPrefix(pid, MachinePrefix):
		return startTarget{}, "that row is not one of that computer's own"
	case pid == RecentKey:
		return startTarget{}, "that is a finished agent; c on one of its project's agents starts a new one"
	case pid == "":
		return startTarget{}, "those agents are not in a project there yet: add the folder as a project at that computer first"
	case pid == workspace.PersonalID:
		return startTarget{}, personalNoFolder
	}
	dir := m.projectFolder(pid)
	if dir == "" {
		return startTarget{}, "Arbor there doesn't know that project's folder yet; try again in a moment"
	}
	return startTarget{Id: pid, Name: m.projectNameOf(pid), Dir: dir}, ""
}

func allDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func startWhere(dir string) string {
	if isGitRepo(dir) {
		return "new worktree"
	}
	return "project folder"
}

func (m *State) remotePicker(target startTarget) *agentPicker {
	choices := m.BuildChoices()
	where := startWhere(target.Dir)
	for i := range choices {
		choices[i].Target, choices[i].Where = target, where
	}
	p := &agentPicker{Full: choices, Target: target, armInputs: -1}
	p.DefaultModel, p.DefaultEffort = m.host.AgentModelSetting(), m.agentEffortSetting()
	p.pickStarts(m.pickerMemory())
	p.Choices = []AgentChoice{choices[0]}
	return p
}

func (m *State) RemoteStartChoices(key string) (func(context.Context) machines.ActStartChoices, string) {
	target, why := m.remoteTarget(key)
	if why == "" {
		why = m.pickerRefusalFor(target)
	}
	if why != "" {
		return nil, why
	}
	p := m.remotePicker(target)
	out := machines.ActStartChoices{Project: target.Name, Where: startWhere(target.Dir), Skip: m.pickerSkip(), Opening: m.openingProgram(m.pickerMemory())}
	var kinds []programs.Kind
	for _, word := range pickerPrograms {
		k := pickerKind(word)
		s := p.starts[word]
		ap := machines.ActProgram{Word: word, Name: k.Name, Model: s.Model, Effort: s.Effort}
		if ok, refusal := k.May(programs.StartPicker); !ok {
			ap.Refusal = refusal
		} else if !m.installed(word) {
			ap.Refusal = thereWords(notInstalledReason(k))
		}
		ap.NoAsk, ap.Perms, ap.PermsDetail, ap.Warning = m.remotePerms(target, word)
		out.Programs = append(out.Programs, ap)
		kinds = append(kinds, k)
	}
	base := m.agents.Ctx
	if base == nil {
		base = context.Background()
	}
	return func(ctx context.Context) machines.ActStartChoices {
		if ctx == nil {
			ctx = base
		}
		for i := range out.Programs {
			ap := &out.Programs[i]
			if ap.Refusal != "" {
				continue
			}
			k := kinds[i]
			lists := staticLists(k)
			if _, listed := k.ModelCatalog(); listed {
				res, err := listModels(ctx, k)
				lists = ListsFor(k, res, err)
			}
			lists = withOpening(lists, ap.Model)
			ap.Models, ap.Other, ap.Efforts = actLines(lists.Models), actLines(lists.Other), map[string][]machines.ActLine{}
			for model, levels := range lists.Efforts {
				ap.Efforts[model] = actLines(levels)
			}
		}
		return out
	}, ""
}

func (m *State) remotePerms(target startTarget, word string) (noAsk bool, line, detail, warning string) {
	q := m.remotePicker(target)
	_ = m.cycleProgram(q, word)
	q.stopFetches()
	for _, c := range q.Full {
		if c.Kind == choicePerms {
			line, detail = c.Label(), c.Detail()
		}
	}
	k := programs.ByProgram(word)
	return k.Known() && !k.AsksByDefault, line, detail, q.warning()
}

func withOpening(lists ProgramLists, model string) ProgramLists {
	if model == "" || offered(lists.Models, model) {
		return lists
	}
	at := slices.IndexFunc(lists.Models, func(l PickerLine) bool { return l.Other })
	if at < 0 {
		at = len(lists.Models)
	}
	line := PickerLine{Name: cleanModelName(model), Value: model}
	lists.Models = slices.Insert(slices.Clone(lists.Models), at, line)
	efforts := map[string][]PickerLine{}
	for k, v := range lists.Efforts {
		efforts[k] = v
	}
	efforts[model] = lists.Other
	lists.Efforts = efforts
	return lists
}

func thereWords(s string) string {
	return strings.ReplaceAll(s, "not found on your PATH", "not found on that computer's PATH")
}

func staticLists(k programs.Kind) ProgramLists {
	out := ProgramLists{Efforts: map[string][]PickerLine{}}
	var levels []PickerLine
	for _, it := range effortItems(k) {
		levels = append(levels, pickerLine(it))
	}
	for _, it := range modelItems(k) {
		out.Models = append(out.Models, pickerLine(it))
		if !it.dim && !it.other {
			out.Efforts[it.value] = levels
		}
	}
	out.Other = levels
	return out
}

func actLines(lines []PickerLine) []machines.ActLine {
	out := make([]machines.ActLine, 0, len(lines))
	for _, l := range lines {
		out = append(out, machines.ActLine{Name: l.Name, Detail: l.Detail, Value: l.Value, Dim: l.Dim, Other: l.Other})
	}
	return out
}

func (m *State) RemoteStart(key, word, model, effort string, done RemoteStartDone) tea.Cmd {
	told := done
	done = func(ok bool, said string) { told(ok, thereWords(said)) }
	target, why := m.remoteTarget(key)
	if why == "" {
		why = m.pickerRefusalFor(target)
	}
	if why == "" && !slices.Contains(pickerPrograms, word) {
		why = "that is not a program Arbor starts there"
	}
	if why != "" {
		done(false, why)
		return nil
	}
	p := m.remotePicker(target)
	_ = m.cycleProgram(p, word)
	p.stopFetches()
	k := pickerKind(word)
	if _, listed := k.ModelCatalog(); listed && m.installed(word) {
		ctx := m.agents.Ctx
		if ctx == nil {
			ctx = context.Background()
		}
		return func() tea.Msg {
			res, err := listModels(ctx, k)
			return remoteStartReadyMsg{p: p, model: model, effort: effort, done: done, res: res, err: err}
		}
	}
	return m.remoteStartGo(p, staticLists(k), model, effort, done)
}

func (m *State) handleRemoteStartReady(msg remoteStartReadyMsg) tea.Cmd {
	p := msg.p
	k := pickerKind(p.pickedProgram)
	p.models, p.modelsFor = listedFrom(k, msg.res, msg.err), p.pickedProgram
	return m.remoteStartGo(p, ListsFor(k, msg.res, msg.err), msg.model, msg.effort, msg.done)
}

func offered(lines []PickerLine, value string) bool {
	return slices.ContainsFunc(lines, func(l PickerLine) bool { return !l.Dim && !l.Other && l.Value == value })
}

func (m *State) remoteStartGo(p *agentPicker, lists ProgramLists, model, effort string, done RemoteStartDone) tea.Cmd {
	kind := pickerKind(p.pickedProgram).Name
	lists = withOpening(lists, p.starts[p.pickedProgram].Model)
	if !offered(lists.Models, model) {
		done(false, "Not started: "+common.CleanLine(model, 60)+" is not a model "+kind+"'s Model line offers there")
		return nil
	}
	if effort != "" && !offered(lists.Efforts[model], effort) {
		done(false, "Not started: "+common.CleanLine(effort, 20)+" is not an effort level "+kind+"'s Effort line offers there for that model")
		return nil
	}
	p.Model, p.ModelSet, p.Effort, p.EffortSet = model, true, effort, true
	if p.onOpenCode() {
		p.OCModel = model
	}
	m.syncPicker(p)
	if p.Effort != effort {
		why := p.Note
		if why == "" {
			why = effort + " is not an effort level " + pickerKind(p.pickedProgram).Name + " takes there"
		}
		done(false, "Not started: "+why)
		return nil
	}
	if why := m.programProblem(p); why != "" {
		done(false, why)
		return nil
	}
	choice := p.Choices[0]
	choice.Model, choice.ModelSet, choice.Effort, choice.EffortSet = p.Model, p.ModelSet, p.Effort, p.EffortSet
	if choice.onOpenCode() {
		choice.Model = p.OCModel
	}
	choice.PickSkip, choice.TabSkip, choice.from = m.pickerSkip(), m.tabSkips(p), p
	if why := m.tmuxRefusalFor(choice.startProgram); why != "" {
		done(false, why)
		return nil
	}
	name := m.generatedAgentName()
	if m.agents.remoteStarts == nil {
		m.agents.remoteStarts = map[string]*remoteStartWait{}
	}
	m.agents.remoteStarts[name] = &remoteStartWait{done: done, project: p.Target.Name}
	if isGitRepo(p.Target.Dir) {
		return m.askWhere(choice, name)
	}
	return m.remoteStartBegin(name, func() tea.Cmd { return m.startAgent(choice, name) })
}

func (m *State) remoteStartBegin(name string, start func() tea.Cmd) tea.Cmd {
	w := m.agents.remoteStarts[name]
	if m.agents.StartingAgent {
		delete(m.agents.remoteStarts, name)
		w.done(false, agentStarting)
		return nil
	}
	picks, backs := keysOf(m.agents.picks), keysOf(m.agents.backs)
	cmd := start()
	for k := range m.agents.picks {
		if !picks[k] {
			delete(m.agents.picks, k)
		}
	}
	for k := range m.agents.backs {
		if !backs[k] {
			delete(m.agents.backs, k)
		}
	}
	if !m.agents.StartingAgent {
		delete(m.agents.remoteStarts, name)
		why := m.host.Notice()
		if why == "" {
			why = common.CleanLine(name, common.MaxTitleRunes) + " was not started"
		}
		w.done(false, why)
		return cmd
	}
	m.host.SetNotice("Another computer asked for a new agent: starting " + common.CleanLine(name, common.MaxTitleRunes) + " in " + common.CleanLine(w.project, 40) + "...")
	return cmd
}

func keysOf(in map[string]startPick) map[string]bool {
	out := map[string]bool{}
	for k := range in {
		out[k] = true
	}
	return out
}

func (m *State) remoteWhereReady(msg whereReadyMsg) (tea.Cmd, bool) {
	plan := msg.Plan
	if plan == nil || m.agents.remoteStarts[plan.Name] == nil {
		return nil, false
	}
	if msg.Err != nil {
		w := m.agents.remoteStarts[plan.Name]
		delete(m.agents.remoteStarts, plan.Name)
		w.done(false, "Not started: a new worktree needs the project folder on a branch there ("+common.CleanLine(msg.Err.Error(), 120)+")")
		return nil, true
	}
	return m.remoteStartBegin(plan.Name, func() tea.Cmd { return m.startAgentInWorktree(plan) }), true
}

func (m *State) remoteStarted(msg AgentStartedMsg) {
	w := m.agents.remoteStarts[msg.Requested]
	if w == nil {
		return
	}
	delete(m.agents.remoteStarts, msg.Requested)
	if msg.Err != nil {
		w.done(false, m.host.Notice())
		return
	}
	where := "the project folder"
	if msg.Wt != nil {
		where = "a new worktree"
	}
	w.done(true, "started "+common.CleanLine(msg.Name, common.MaxTitleRunes)+" in "+common.CleanLine(w.project, 40)+" ("+where+")")
}
