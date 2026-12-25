package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const RequestWorker RequestKind = "worker"

const MaxWorkerTask = 4000

type WorkerLink struct {
	Name   string    `json:"name"`
	Parent string    `json:"parent"`
	At     time.Time `json:"at,omitempty"`
}

func (r Request) StartsAgent() bool { return r.StartsSpecialist() || r.Kind == RequestWorker }

func (p Project) WorkerParent(name string) (string, bool) {
	for _, l := range p.Workers {
		if SameAgentName(l.Name, name) {
			return l.Parent, true
		}
	}
	return "", false
}

func (p Project) workerParentFor(agent string, pos Positions) string {
	if pos.WorkerOf != "" {
		return pos.WorkerOf
	}
	parent, _ := p.WorkerParent(agent)
	return parent
}

func (p Project) CanHaveWorkers(agent string) bool {
	return p.Lead != "" && !p.IsPersonal() && (SameAgentName(agent, p.Lead) || p.IsSpecialist(agent))
}

func (w *Workspace) AddWorker(projectID, name, parent string) error {
	name, parent = strings.TrimSpace(name), strings.TrimSpace(parent)
	if name == "" || parent == "" {
		return errors.New("a worker needs a name and a parent")
	}
	return w.updateProject(projectID, func(p *Project) {
		var kept []WorkerLink
		for _, l := range p.Workers {
			if !SameAgentName(l.Name, name) {
				kept = append(kept, l)
			}
		}
		p.Workers = append(kept, WorkerLink{Name: name, Parent: parent, At: time.Now().UTC()})
	})
}

func (w *Workspace) ForgetWorkerLinks(drop func(p Project, l WorkerLink) bool) error {
	projects, err := w.ListProjects()
	if err != nil {
		return err
	}
	for _, p := range projects {
		if !slices.ContainsFunc(p.Workers, func(l WorkerLink) bool { return drop(p, l) }) {
			continue
		}
		if err := w.updateProject(p.ID, func(q *Project) {
			q.Workers = slices.DeleteFunc(slices.Clone(q.Workers), func(l WorkerLink) bool { return drop(*q, l) })
		}); err != nil {
			return err
		}
	}
	return nil
}

func workersRenamed(links []WorkerLink, from, to string) []WorkerLink {
	if !slices.ContainsFunc(links, func(l WorkerLink) bool { return SameAgentName(l.Name, from) || SameAgentName(l.Parent, from) }) {
		return links
	}
	moves := slices.ContainsFunc(links, func(l WorkerLink) bool { return SameAgentName(l.Name, from) })
	var out []WorkerLink
	for _, l := range links {
		if moves && SameAgentName(l.Name, to) {
			continue
		}
		if SameAgentName(l.Name, from) {
			l.Name = to
		}
		if SameAgentName(l.Parent, from) {
			l.Parent = to
		}
		out = append(out, l)
	}
	return out
}

func (w *Workspace) WorkerAskers(agent string) ([]Project, error) {
	projects, err := w.ListProjects()
	if err != nil {
		return nil, err
	}
	var out []Project
	for _, p := range projects {
		if p.CanHaveWorkers(agent) {
			out = append(out, p)
		}
	}
	return out, nil
}

var ErrNotWorkerParent = errors.New("only a project's lead or one of its specialists can ask for a worker")

type WorkerAsk struct {
	ProjectID string
	Asker     string
	Craft     string
	Name      string
	Program   string
	Model     string
	Effort    string
	Task      string
	Proven    bool
}

func WorkersStartAlone(settingOn bool, program string) bool {
	return settingOn && !programs.ByID(program).IsOpenCode()
}

func WorkerAutoStarts(settingOn bool, r Request) bool {
	return r.Kind == RequestWorker && r.Proven && slices.Contains(RoleBackends(), r.Program) && WorkersStartAlone(settingOn, r.Program)
}

func CheckWorkerOn(role Role, hasRole bool, program, model, effort string) (string, error) {
	if program != "" && !slices.Contains(RoleBackends(), program) {
		return "", fmt.Errorf("no program is called %q; the programs are %s", cleanOneLine(program, 30), strings.Join(RoleBackends(), ", "))
	}
	on := program
	if on == "" && hasRole {
		on = role.ProgramOr("")
	}
	if on == "" {
		return "", fmt.Errorf("say which program the worker runs on (--program): one of %s", strings.Join(RoleBackends(), ", "))
	}
	k := programs.ByID(on)
	action := programs.StartPicker
	if hasRole {
		action = programs.StartIdentity
	}
	if ok, why := k.May(action); !ok {
		return "", fmt.Errorf("%s can't start a worker: %s", k.Name, why)
	}
	if model != "" {
		if why := CheckProgramModel(on, model); why != "" {
			return "", fmt.Errorf("model %s on %s: %s", cleanOneLine(model, 60), k.Name, why)
		}
	}
	if effort != "" {
		if err := checkWorkerEffort(k, effort); err != nil {
			return "", err
		}
		if k.Launch().ListedEfforts && model == "" && (!hasRole || role.WorkerOn(on).Model == "") {
			return "", fmt.Errorf("%s takes an effort only as part of a listed model's name, so --effort needs --model too", k.Name)
		}
	}
	return on, nil
}

func checkWorkerEffort(k programs.Kind, effort string) error {
	levels := EffortLevels(k.ID)
	switch {
	case k.Launch().EffortFlag == "":
		return fmt.Errorf("%s takes no effort level, so leave --effort out", k.Name)
	case len(levels) == 0:
		return fmt.Errorf("%s has an effort flag, but its docs list no levels, so leave --effort out", k.Name)
	case !slices.Contains(levels, effort):
		return fmt.Errorf("%s has no effort %q; its efforts are %s", k.Name, cleanOneLine(effort, 20), strings.Join(levels, ", "))
	}
	return nil
}

func cleanTask(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == '\r':
			return '\n'
		case unicode.IsControl(r), r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
			return -1
		case unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s))
}

func (w *Workspace) AskWorker(a WorkerAsk, now time.Time) (Request, error) {
	task := cleanTask(a.Task)
	switch {
	case task == "":
		return Request{}, errors.New("give the worker its task (--task)")
	case utf8.RuneCountInString(task) > MaxWorkerTask:
		return Request{}, fmt.Errorf("the task is longer than %d characters; put the details in a file in the project and name that file in the task", MaxWorkerTask)
	case !ValidAgentName(a.Name):
		return Request{}, fmt.Errorf("%q is not a name Arbor can start an agent under: letters, digits, - and _, starting with a letter or digit, up to 41 characters", cleanOneLine(a.Name, 60))
	}
	var role Role
	hasRole := strings.TrimSpace(a.Craft) != ""
	if hasRole {
		var err error
		if role, err = w.RequestWorkerRole(a.Craft); err != nil {
			return Request{}, err
		}
	}
	on, err := CheckWorkerOn(role, hasRole, a.Program, a.Model, a.Effort)
	if err != nil {
		return Request{}, err
	}
	home, _ := os.UserHomeDir()
	if err := promptFileProblem(role, home); err != nil {
		return Request{}, fmt.Errorf("%s can't be started now, %w: tell the owner, who can fix it on Arbor's Identities page", cleanOneLine(role.Name, 40), err)
	}
	lock, err := w.lockRequests()
	if err != nil {
		return Request{}, err
	}
	defer lock.Release()
	p, err := w.checkWorkerAsker(a, now)
	if err != nil {
		return Request{}, err
	}
	r := Request{
		ID: newRequestID(now), Kind: RequestWorker, ProjectID: p.ID, Project: p.Name,
		Lead: strings.TrimSpace(a.Asker), Craft: role.Name, Name: a.Name, Created: now, State: RequestWaiting,
		Program: on, Model: a.Model, Effort: a.Effort, Task: task, Proven: a.Proven,
	}
	if err := w.writeRequest(r); err != nil {
		return Request{}, err
	}
	w.pruneRequests(now)
	return r, nil
}

func (w *Workspace) checkWorkerAsker(a WorkerAsk, now time.Time) (Project, error) {
	p, ok, err := w.ProjectByID(a.ProjectID)
	switch {
	case err != nil:
		return Project{}, err
	case !ok || !p.CanHaveWorkers(a.Asker):
		return Project{}, ErrNotWorkerParent
	}
	reqs, _, err := w.ListRequests()
	if err != nil {
		return Project{}, err
	}
	if openBy(reqs, p.ID, a.Asker, now) >= MaxOpenRequests {
		return Project{}, fmt.Errorf("%s already has %d requests waiting on the owner; wait for an answer (or for one to expire) before asking again", cleanOneLine(a.Asker, 40), MaxOpenRequests)
	}
	if SameAgentName(a.Name, a.Asker) {
		return Project{}, fmt.Errorf("%s is your own name, so no worker can be started under it", a.Name)
	}
	if taken, err := w.AgentNameTaken(a.Name, now); err != nil {
		return Project{}, err
	} else if taken {
		return Project{}, fmt.Errorf("the name %s is taken", a.Name)
	}
	return p, nil
}

func workerFacts(r Request, role Role, hasRole bool) string {
	on, unused := Role{Model: r.Model, Effort: r.Effort}, ""
	if hasRole {
		on = role.WorkerOn(r.Program)
		if unused = role.NotUsedLine(r.Program); unused != "" {
			unused = " · the identity's " + unused
		}
		if r.Model != "" {
			on.Model = r.Model
		}
		if r.Effort != "" {
			on.Effort = r.Effort
		}
	}
	on.Model, on.Backend = OneLevelModel(r.Program, on.Model, on.Effort), BackendClaudeCode
	return "on " + programs.ByID(r.Program).Name + " · " + RoleFacts(on) + unused + " · in a worktree of its own"
}

func WorkerLines(project, parent, briefPath, teamPath, exe string) string {
	send := "arbor send"
	if exe != "" {
		send = shellWord(exe) + " send"
	}
	return "You are a worker in " + CleanTeamName(project) + ", started by " + CleanTeamName(parent) + " for one task, in a worktree of your own. " +
		"Do that task and nothing else. When it is done, or when you are stuck, report to " + CleanTeamName(parent) + " by running " + send + " " + shellWord(sessionName(parent)) + " \"your report\" in your own shell, " +
		"in a short fixed shape: " + ReportShape + ". If the message does not reach it, find its name in the team file at " + teamPath + " (names change when an agent restarts). " +
		"Anything you need from the owner goes to " + CleanTeamName(parent) + ", not to the owner. " +
		"The project's brief at " + briefPath + " is the lead's: read it before you start, never edit it."
}

func (w *Workspace) WorkerPromptPath(projectID, name string) string {
	composed := w.BriefPromptPath(projectID, name)
	return filepath.Join(filepath.Dir(composed), "worker-"+filepath.Base(composed))
}

const WorkerTaskHead = "Your task, from "

func WorkerTaskText(parent, task string) string {
	return WorkerTaskHead + CleanTeamName(parent) + ":\n\n" + strings.TrimSpace(task)
}

func (w *Workspace) WriteWorkerPrompt(projectID, name, identity, parent, task string) (string, error) {
	path := w.WorkerPromptPath(projectID, name)
	if err := w.ensureDirInsideHome(filepath.Dir(path)); err != nil {
		return "", err
	}
	text := WorkerTaskText(parent, task)
	if strings.TrimSpace(identity) != "" {
		text = strings.TrimRight(identity, "\n") + "\n\n" + text
	}
	if err := writeFileAtomic(path, []byte(text+"\n")); err != nil {
		return "", err
	}
	return path, nil
}

func WorkerAskLines(exe string) string {
	if exe == "" {
		return ""
	}
	arbor := shellWord(exe)
	return "To hand one task to a worker on any agent program, run in your own pane: " + arbor +
		" worker request --program PROGRAM --name NAME --task \"what to do\", with PROGRAM one of " + strings.Join(RoleBackends(), ", ") +
		" (add --model, --effort or --identity NAME when you need them; with --identity, --program may be left out). " +
		"Where you have Arbor's own tools, arbor_request_worker does the same. " +
		"The worker starts in a worktree of its own with the task as its first message and reports back to you with arbor send. " +
		"The command says whether it waits for the owner's approval; an OpenCode worker always does. " +
		arbor + " worker status ID says how a request stands."
}
